package notification

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"
)

// APNsConfig contains credentials for Apple Push Notification Service.
type APNsConfig struct {
	KeyID      string `json:"key_id"`
	TeamID     string `json:"team_id"`
	Topic      string `json:"topic"`
	KeyPath    string `json:"key_path"`
	Production bool   `json:"production"`
}

// DefaultAPNsConfig loads settings from environment variables or defaults for AuthKey_893SL4893B.p8.
func DefaultAPNsConfig() APNsConfig {
	keyID := os.Getenv("APNS_KEY_ID")
	if keyID == "" {
		keyID = "893SL4893B"
	}
	teamID := os.Getenv("APNS_TEAM_ID")
	if teamID == "" {
		teamID = "TEAM_EASY_ENGLISH"
	}
	topic := os.Getenv("APNS_TOPIC")
	if topic == "" {
		topic = "uz.cordialsoft.easyenglish"
	}
	keyPath := os.Getenv("APNS_KEY_PATH")
	if keyPath == "" {
		keyPath = "AuthKey_893SL4893B.p8"
	}
	prod := os.Getenv("ENV") == "production"

	return APNsConfig{
		KeyID:      keyID,
		TeamID:     teamID,
		Topic:      topic,
		KeyPath:    keyPath,
		Production: prod,
	}
}

// APNsProvider implements PushProvider for direct APNs HTTP/2 delivery.
type APNsProvider struct {
	config     APNsConfig
	privateKey *ecdsa.PrivateKey
	httpClient *http.Client
	token      string
	tokenExp   time.Time
	mu         sync.Mutex
}

// NewAPNsProvider parses the .p8 private key and instantiates an APNsProvider.
func NewAPNsProvider(cfg APNsConfig) (*APNsProvider, error) {
	keyBytes, err := os.ReadFile(cfg.KeyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read APNs key file at %s: %w", cfg.KeyPath, err)
	}

	block, _ := pem.Decode(keyBytes)
	if block == nil {
		return nil, errors.New("failed to decode PEM block containing APNs key")
	}

	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		ecKey, errEC := x509.ParseECPrivateKey(block.Bytes)
		if errEC != nil {
			return nil, fmt.Errorf("failed to parse APNs EC private key: %w", err)
		}
		key = ecKey
	}

	ecKey, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("APNs private key is not an ECDSA key")
	}

	return &APNsProvider{
		config:     cfg,
		privateKey: ecKey,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}, nil
}

// generateJWT constructs and signs an ES256 JWT token required by Apple APNs.
func (a *APNsProvider) generateJWT() (string, error) {
	header := map[string]string{
		"alg": "ES256",
		"kid": a.config.KeyID,
	}
	headerJSON, _ := json.Marshal(header)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)

	claims := map[string]interface{}{
		"iss": a.config.TeamID,
		"iat": time.Now().Unix(),
	}
	claimsJSON, _ := json.Marshal(claims)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)

	signingInput := headerB64 + "." + claimsB64
	hash := sha256.Sum256([]byte(signingInput))

	r, s, err := ecdsa.Sign(rand.Reader, a.privateKey, hash[:])
	if err != nil {
		return "", fmt.Errorf("failed to sign APNs JWT token: %w", err)
	}

	// Format IEEE P1363 64-byte signature (R + S)
	rBytes := r.Bytes()
	sBytes := s.Bytes()
	sigBytes := make([]byte, 64)
	copy(sigBytes[32-len(rBytes):32], rBytes)
	copy(sigBytes[64-len(sBytes):64], sBytes)

	sigB64 := base64.RawURLEncoding.EncodeToString(sigBytes)
	return signingInput + "." + sigB64, nil
}

// getBearerToken manages cached JWT tokens valid for 50 minutes.
func (a *APNsProvider) getBearerToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.token != "" && time.Now().Before(a.tokenExp) {
		return a.token, nil
	}

	signedToken, err := a.generateJWT()
	if err != nil {
		return "", err
	}

	a.token = signedToken
	a.tokenExp = time.Now().Add(50 * time.Minute)
	return signedToken, nil
}

// SendPush sends an APNs HTTP/2 notification payload directly to Apple servers.
func (a *APNsProvider) SendPush(ctx context.Context, push *PushPayload) error {
	bearerToken, err := a.getBearerToken()
	if err != nil {
		return err
	}

	baseURL := "https://api.sandbox.push.apple.com:443"
	if a.config.Production {
		baseURL = "https://api.push.apple.com:443"
	}

	reqURL := fmt.Sprintf("%s/3/device/%s", baseURL, push.DeviceToken)

	apnsPayload := map[string]interface{}{
		"aps": map[string]interface{}{
			"alert": map[string]string{
				"title": push.Title,
				"body":  push.Body,
			},
			"sound": "default",
			"badge": 1,
		},
	}

	bodyBytes, err := json.Marshal(apnsPayload)
	if err != nil {
		return fmt.Errorf("failed to marshal APNs payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", reqURL, bytes.NewBuffer(bodyBytes))
	if err != nil {
		return err
	}

	req.Header.Set("authorization", "bearer "+bearerToken)
	req.Header.Set("apns-topic", a.config.Topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("content-type", "application/json")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("APNs HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("APNs error %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}
