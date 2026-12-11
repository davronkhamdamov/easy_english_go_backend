package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// JWTClaims defines payload fields for JWT authentication tokens.
type JWTClaims struct {
	Sub  string `json:"sub"`
	Role string `json:"role"`
	Exp  int64  `json:"exp"`
	Iat  int64  `json:"iat"`
}

// OptionalJWTAuthMiddleware attempts to decode JWT claims if Bearer token is supplied, populating request context for proxy headers without enforcing authentication.
func (r *Router) OptionalJWTAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		authHeader := req.Header.Get("Authorization")
		if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
			claims, err := r.authenticateJWT(req.Context(), tokenStr)
			if err != nil {
				r.Logger.Warn("optional jwt auth failed with invalid/expired token", slog.String("error", err.Error()))
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"error": fmt.Sprintf("Unauthorized: %v", err),
				})
				return
			}
			if claims != nil {
				ctx := req.Context()
				ctx = context.WithValue(ctx, UserIDKey, claims.Sub)
				ctx = context.WithValue(ctx, UserRoleKey, claims.Role)
				ctx = context.WithValue(ctx, ClaimsKey, claims)
				req = req.WithContext(ctx)
			}
		}
		next.ServeHTTP(w, req)
	})
}

// JWTAuthMiddleware verifies HMAC-SHA256 JWT tokens in Authorization headers.
func (r *Router) JWTAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		authHeader := req.Header.Get("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "Missing or invalid Authorization header format. Expected 'Bearer <token>'",
			})
			return
		}

		tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
		claims, err := r.authenticateJWT(req.Context(), tokenStr)
		if err != nil {
			r.Logger.Warn("jwt authentication failed", slog.String("error", err.Error()))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{
				"error": fmt.Sprintf("Unauthorized: %v", err),
			})
			return
		}

		// Inject decoded claims into request context
		ctx := req.Context()
		ctx = context.WithValue(ctx, UserIDKey, claims.Sub)
		ctx = context.WithValue(ctx, UserRoleKey, claims.Role)
		ctx = context.WithValue(ctx, ClaimsKey, claims)

		next.ServeHTTP(w, req.WithContext(ctx))
	})
}

// verifyJWT validates token signature and expiration.
func (r *Router) verifyJWT(tokenStr string) (*JWTClaims, error) {
	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("invalid token formatting")
	}

	headerB64, payloadB64, sigB64 := parts[0], parts[1], parts[2]

	mac := hmac.New(sha256.New, []byte(r.Config.JWTSecret))
	mac.Write([]byte(headerB64 + "." + payloadB64))
	expectedSig := mac.Sum(nil)

	actualSig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return nil, fmt.Errorf("invalid signature encoding")
	}

	if !hmac.Equal(expectedSig, actualSig) {
		return nil, fmt.Errorf("invalid token signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(payloadB64)
	if err != nil {
		return nil, fmt.Errorf("invalid payload encoding")
	}

	var claims JWTClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, fmt.Errorf("invalid payload json")
	}

	if claims.Sub == "" || time.Now().Unix() >= claims.Exp {
		return nil, fmt.Errorf("token has expired")
	}

	return &claims, nil
}

// GenerateJWT creates a valid signed JWT for testing or login flows.
func GenerateJWT(userID, role, secret string, duration time.Duration) (string, error) {
	header := map[string]string{"alg": "HS256", "typ": "JWT"}
	headerJSON, _ := json.Marshal(header)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)

	now := time.Now()
	claims := JWTClaims{
		Sub:  userID,
		Role: role,
		Iat:  now.Unix(),
		Exp:  now.Add(duration).Unix(),
	}
	payloadJSON, _ := json.Marshal(claims)
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	unsignedToken := headerB64 + "." + payloadB64

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(unsignedToken))
	sig := mac.Sum(nil)
	sigB64 := base64.RawURLEncoding.EncodeToString(sig)

	return unsignedToken + "." + sigB64, nil
}

func (r *Router) authenticateJWT(ctx context.Context, token string) (*JWTClaims, error) {
	claims, err := r.verifyJWT(token)
	if err != nil || r.userRepo == nil {
		return claims, err
	}
	account, err := r.userRepo.GetByID(ctx, claims.Sub)
	if err != nil || !account.IsActive || claims.Iat < account.CreatedAt.Unix() {
		return nil, fmt.Errorf("account is unavailable")
	}
	claims.Role = account.Role
	return claims, nil
}

func (r *Router) adminOnly(next http.Handler) http.Handler {
	return r.JWTAuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Context().Value(UserRoleKey) != "admin" {
			http.Error(w, "Admin access required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, req)
	}))
}

func (r *Router) ownerOnly(next http.Handler) http.Handler {
	return r.JWTAuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if id := req.PathValue("id"); id != "" && id != req.Context().Value(UserIDKey) {
			http.Error(w, "Account access required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, req)
	}))
}
