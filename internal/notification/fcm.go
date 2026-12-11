package notification

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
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

// FCMConfig contains credentials for Firebase Cloud Messaging v1 API.
type FCMConfig struct {
	// ServiceAccountKeyPath is the path to the Google service account JSON key file.
	ServiceAccountKeyPath string `json:"service_account_key_path"`
	// ProjectID is the Firebase/GCP project ID (e.g. "easy-english-12345").
	ProjectID string `json:"project_id"`
}

// serviceAccountKey represents the relevant fields from a Google service account JSON key file.
type serviceAccountKey struct {
	Type                string `json:"type"`
	ProjectID           string `json:"project_id"`
	PrivateKeyID        string `json:"private_key_id"`
	PrivateKey          string `json:"private_key"`
	ClientEmail         string `json:"client_email"`
	ClientID            string `json:"client_id"`
	AuthURI             string `json:"auth_uri"`
	TokenURI            string `json:"token_uri"`
	AuthProviderCertURL string `json:"auth_provider_x509_cert_url"`
	ClientCertURL       string `json:"client_x509_cert_url"`
}

// FCMProvider implements PushProvider for Firebase Cloud Messaging v1 HTTP API.
type FCMProvider struct {
	config     FCMConfig
	saKey      serviceAccountKey
	privateKey *rsa.PrivateKey
	httpClient *http.Client

	// Cached OAuth2 access token
	accessToken    string
	accessTokenExp time.Time
	mu             sync.Mutex
}

// DefaultFCMConfig loads settings from environment variables.
func DefaultFCMConfig() FCMConfig {
	keyPath := os.Getenv("FCM_SERVICE_ACCOUNT_KEY_PATH")
	if keyPath == "" {
		keyPath = "firebase-service-account.json"
	}
	projectID := os.Getenv("FCM_PROJECT_ID")
	return FCMConfig{
		ServiceAccountKeyPath: keyPath,
		ProjectID:             projectID,
	}
}

// NewFCMProvider parses the service account key file and creates an FCMProvider.
func NewFCMProvider(cfg FCMConfig) (*FCMProvider, error) {
	keyPath := cfg.ServiceAccountKeyPath
	if keyPath == "" {
		keyPath = "firebase-service-account.json"
	}
	keyBytes, err := os.ReadFile(keyPath)
	if err != nil {
		// Fallback check root directory or /app/ path
		if fallbackBytes, fallbackErr := os.ReadFile("../firebase-service-account.json"); fallbackErr == nil {
			keyBytes = fallbackBytes
		} else if fallbackBytes, fallbackErr := os.ReadFile("/app/firebase-service-account.json"); fallbackErr == nil {
			keyBytes = fallbackBytes
		} else {
			return nil, fmt.Errorf("failed to read FCM service account key at %s: %w", keyPath, err)
		}
	}

	var saKey serviceAccountKey
	if err := json.Unmarshal(keyBytes, &saKey); err != nil {
		return nil, fmt.Errorf("failed to parse FCM service account JSON: %w", err)
	}

	if saKey.Type != "service_account" {
		return nil, fmt.Errorf("expected service_account key type, got: %s", saKey.Type)
	}

	// Parse the RSA private key from PEM
	block, _ := pem.Decode([]byte(saKey.PrivateKey))
	if block == nil {
		return nil, errors.New("failed to decode PEM block from service account private key")
	}

	privKey, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse service account private key: %w", err)
	}

	rsaKey, ok := privKey.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("service account private key is not RSA")
	}

	// Use ProjectID from config, fallback to the one in the JSON key
	projectID := cfg.ProjectID
	if projectID == "" {
		projectID = saKey.ProjectID
	}

	return &FCMProvider{
		config: FCMConfig{
			ServiceAccountKeyPath: cfg.ServiceAccountKeyPath,
			ProjectID:             projectID,
		},
		saKey:      saKey,
		privateKey: rsaKey,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}, nil
}

// generateSignedJWT creates a self-signed JWT for exchanging with Google's OAuth2 token endpoint.
func (f *FCMProvider) generateSignedJWT(scope string) (string, error) {
	now := time.Now()

	header := map[string]string{
		"alg": "RS256",
		"typ": "JWT",
		"kid": f.saKey.PrivateKeyID,
	}
	headerJSON, _ := json.Marshal(header)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)

	claims := map[string]interface{}{
		"iss":   f.saKey.ClientEmail,
		"scope": scope,
		"aud":   f.saKey.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}
	claimsJSON, _ := json.Marshal(claims)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)

	signingInput := headerB64 + "." + claimsB64

	hash := crypto.SHA256.New()
	hash.Write([]byte(signingInput))
	hashed := hash.Sum(nil)

	sig, err := rsa.SignPKCS1v15(nil, f.privateKey, crypto.SHA256, hashed)
	if err != nil {
		return "", fmt.Errorf("failed to sign FCM JWT: %w", err)
	}

	sigB64 := base64.RawURLEncoding.EncodeToString(sig)
	return signingInput + "." + sigB64, nil
}

// getAccessToken exchanges a self-signed JWT for an OAuth2 access token, caching it.
func (f *FCMProvider) getAccessToken(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.accessToken != "" && time.Now().Before(f.accessTokenExp) {
		return f.accessToken, nil
	}

	token, expiresIn, err := f.exchangeAccessToken(ctx, "https://www.googleapis.com/auth/firebase.messaging")
	if err != nil {
		return "", err
	}
	f.accessToken = token
	f.accessTokenExp = time.Now().Add(time.Duration(expiresIn-300) * time.Second)
	return token, nil
}

func (f *FCMProvider) exchangeAccessToken(ctx context.Context, scope string) (string, int, error) {
	signedJWT, err := f.generateSignedJWT(scope)
	if err != nil {
		return "", 0, err
	}

	tokenURI := f.saKey.TokenURI
	if tokenURI == "" {
		tokenURI = "https://oauth2.googleapis.com/token"
	}

	formData := fmt.Sprintf("grant_type=urn%%3Aietf%%3Aparams%%3Aoauth%%3Agrant-type%%3Ajwt-bearer&assertion=%s", signedJWT)
	req, err := http.NewRequestWithContext(ctx, "POST", tokenURI, bytes.NewBufferString(formData))
	if err != nil {
		return "", 0, fmt.Errorf("failed to create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("token exchange request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("token exchange failed (HTTP %d): %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		TokenType   string `json:"token_type"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return "", 0, fmt.Errorf("failed to parse token response: %w", err)
	}

	if tokenResp.AccessToken == "" {
		return "", 0, errors.New("OAuth provider returned no access token")
	}
	return tokenResp.AccessToken, tokenResp.ExpiresIn, nil
}

// SendPush sends a push notification to an Android device via FCM v1 HTTP API.
func (f *FCMProvider) SendPush(ctx context.Context, push *PushPayload) error {
	if err := push.Validate(); err != nil {
		return fmt.Errorf("invalid push payload: %w", err)
	}

	accessToken, err := f.getAccessToken(ctx)
	if err != nil {
		return fmt.Errorf("failed to obtain FCM access token: %w", err)
	}

	// Build the notification object
	notif := map[string]string{
		"title": push.Title,
		"body":  push.Body,
	}
	if push.ImageURL != "" {
		notif["image"] = push.ImageURL
	}

	// Build FCM v1 message payload
	msg := map[string]interface{}{
		"token":        push.DeviceToken,
		"notification": notif,
	}

	if len(push.Data) > 0 {
		msg["data"] = push.Data
	}

	// Android-specific configuration
	androidConfig := map[string]interface{}{}
	if push.Priority == "high" {
		androidConfig["priority"] = "HIGH"
	} else {
		androidConfig["priority"] = "NORMAL"
	}
	if push.TTL > 0 {
		androidConfig["ttl"] = fmt.Sprintf("%ds", push.TTL)
	}
	// Always set channel_id so Android 8+ knows where to post the notification.
	androidNotif := map[string]string{
		"channel_id": "high_importance_channel",
	}
	if push.Sound != "" {
		androidNotif["sound"] = push.Sound
	}
	androidConfig["notification"] = androidNotif
	msg["android"] = androidConfig

	fcmMessage := map[string]interface{}{
		"message": msg,
	}

	bodyBytes, err := json.Marshal(fcmMessage)
	if err != nil {
		return fmt.Errorf("failed to marshal FCM payload: %w", err)
	}

	url := fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", f.config.ProjectID)

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(bodyBytes))
	if err != nil {
		return fmt.Errorf("failed to create FCM request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("FCM HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("FCM error (HTTP %d): %s", resp.StatusCode, string(respBody))
	}

	return nil
}
