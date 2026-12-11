package user

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGoogleAuthRouteUsesProviderIdentity(t *testing.T) {
	t.Setenv("GOOGLE_OAUTH_CLIENT_ID", "test-client")
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = googleTokenInfoTransport{t: t}

	repo := NewMockUserRepository()
	svc := NewUserService(repo, ServiceConfig{
		JWTSecret: []byte("social-test-secret"), AccessTokenDuration: time.Hour, RefreshTokenDuration: time.Hour,
	})
	mux := http.NewServeMux()
	handler := NewUserHandler(svc)
	var membershipUserID string
	handler.telegramMembership = func(_ context.Context, userID, _ string) *TelegramMembership {
		membershipUserID = userID
		return &TelegramMembership{Allowed: true, Linked: true}
	}
	handler.RegisterRoutes(mux)
	account := &User{ID: socialAccountID("https://accounts.google.com", "test-client", "google-learner"), Role: "student", AvatarURL: "https://example.com/avatar", Email: "learner@example.com", FullName: "Existing Name", IsActive: true}
	if err := repo.Create(t.Context(), account); err != nil {
		t.Fatal(err)
	}

	for _, token := range []string{"test_token", "mock_token", "unsigned"} {
		serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/google", "",
			fmt.Sprintf(`{"id_token":%q}`, token), http.StatusUnauthorized)
	}
	serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/apple", "",
		`{"identity_token":"header.e30.signature"}`, http.StatusUnauthorized)
	if membershipUserID != "" {
		t.Fatal("membership was checked for an unauthenticated request")
	}
	response := serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/google", "",
		`{"id_token":"header.e30.signature","fcm_token":"legacy-device"}`, http.StatusOK)
	if strings.Contains(response.Body.String(), "legacy-device") {
		t.Fatal("Google login returned the supplied device token")
	}
	var result AuthResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.User == nil || result.User.ID != account.ID || result.User.FullName != "Existing Name" ||
		result.User.AvatarURL != "https://example.com/avatar" {
		t.Fatal("Google login did not preserve the existing account or populate its avatar")
	}
	if membershipUserID != account.ID || result.TelegramMembership == nil || !result.TelegramMembership.Allowed || !result.TelegramMembership.Linked {
		t.Fatalf("missing or incorrect membership for verified account: %+v", result.TelegramMembership)
	}
	if session, err := repo.GetSessionByRefreshToken(t.Context(), result.RefreshToken); err != nil || session.UserID != account.ID {
		t.Fatalf("Google login did not persist the linked account session: %v", err)
	}
}

type googleTokenInfoTransport struct{ t *testing.T }

func (transport googleTokenInfoTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.URL.Host != "oauth2.googleapis.com" || req.URL.Path != "/tokeninfo" ||
		req.URL.Query().Get("id_token") != "header.e30.signature" {
		transport.t.Errorf("unexpected Google token info request: %s %s", req.Method, req.URL)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body: io.NopCloser(strings.NewReader(
			fmt.Sprintf(`{"sub":"google-learner","email":"Learner@Example.com","email_verified":true,"aud":"test-client","iss":"https://accounts.google.com","exp":"%d"}`, time.Now().Add(time.Hour).Unix()),
		)),
	}, nil
}

func TestFirebaseTokenSignatureAndProject(t *testing.T) {
	t.Setenv("FIREBASE_PROJECT_ID", "test-project")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now, NotAfter: now.Add(time.Hour)}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certs, err := json.Marshal(map[string]string{
		"test-key": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})),
	})
	if err != nil {
		t.Fatal(err)
	}
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = firebaseTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "www.googleapis.com" {
			t.Fatalf("unexpected verification service %s", req.URL.Host)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(certs))}, nil
	})
	for _, tc := range []struct {
		name, audience string
		expires        time.Time
		tampered       bool
	}{
		{"valid", "test-project", now.Add(time.Hour), false},
		{"wrong project", "other-project", now.Add(time.Hour), false},
		{"expired", "test-project", now.Add(-time.Second), false},
		{"tampered", "test-project", now.Add(time.Hour), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"test-key"}`))
			claims := fmt.Sprintf(`{"iss":"https://securetoken.google.com/test-project","aud":%q,"auth_time":%d,"iat":%d,"exp":%d,"sub":"firebase-user","email":"user@example.test","email_verified":true}`,
				tc.audience, now.Unix(), now.Unix(), tc.expires.Unix())
			unsigned := header + "." + base64.RawURLEncoding.EncodeToString([]byte(claims))
			digest := sha256.Sum256([]byte(unsigned))
			signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
			if err != nil {
				t.Fatal(err)
			}
			if tc.tampered {
				signature[0] ^= 1
			}
			verified, err := VerifyFirebaseOrGoogleToken(t.Context(), unsigned+"."+base64.RawURLEncoding.EncodeToString(signature))
			if tc.name == "valid" {
				if err != nil || verified.Sub != "firebase-user" {
					t.Fatalf("expected verified Firebase identity, got %v (%v)", verified, err)
				}
			} else if err == nil {
				t.Fatal("invalid Firebase token was accepted")
			}
		})
	}
}

type firebaseTestTransport func(*http.Request) (*http.Response, error)

func (transport firebaseTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}
