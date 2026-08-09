package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"easy/internal/notification"
)

func main() {
	// Automatically load .env if present
	loadEnvFile(".env")

	deviceToken := flag.String("token", "", "Target Android FCM Device Token")
	title := flag.String("title", "Hello world", "Notification Title")
	body := flag.String("body", "Hello from your local Go backend!", "Notification Body text")
	keyPath := flag.String("key-path", getEnvOrDefault("FCM_SERVICE_ACCOUNT_KEY_PATH", "firebase-service-account.json"), "Path to Firebase service account JSON key file")
	projectID := flag.String("project-id", getEnvOrDefault("FCM_PROJECT_ID", ""), "Firebase/GCP Project ID (auto-detected from key file if omitted)")
	priority := flag.String("priority", "high", "Message priority: 'high' or 'normal'")
	imageURL := flag.String("image", "", "Optional image URL to include in notification")

	flag.Parse()

	if *deviceToken == "" {
		fmt.Println("Usage: go run ./cmd/send_push_fcm -token=\"<YOUR_ANDROID_FCM_TOKEN>\" [-title=\"...\"] [-body=\"...\"]")
		fmt.Println("\nError: -token flag is required.")
		fmt.Println("\nRequired:")
		fmt.Println("  -token       Android FCM device token")
		fmt.Println("\nOptional:")
		fmt.Println("  -key-path    Path to Firebase service account JSON (default: firebase-service-account.json)")
		fmt.Println("  -project-id  GCP project ID (auto-detected from key file)")
		fmt.Println("  -title       Notification title")
		fmt.Println("  -body        Notification body")
		fmt.Println("  -priority    'high' or 'normal' (default: high)")
		fmt.Println("  -image       Optional image URL")
		os.Exit(1)
	}

	cfg := notification.FCMConfig{
		ServiceAccountKeyPath: *keyPath,
		ProjectID:             *projectID,
	}

	fmt.Printf("🚀 Initializing FCM Provider...\n")
	fmt.Printf("   Key File   : %s\n", cfg.ServiceAccountKeyPath)
	fmt.Printf("   Project ID : %s\n", func() string {
		if cfg.ProjectID != "" {
			return cfg.ProjectID
		}
		return "(auto-detect from key file)"
	}())
	fmt.Printf("   Priority   : %s\n", *priority)

	provider, err := notification.NewFCMProvider(cfg)
	if err != nil {
		log.Fatalf("❌ Failed to initialize FCM provider: %v\n", err)
	}

	payload := &notification.PushPayload{
		DeviceToken: *deviceToken,
		Title:       *title,
		Body:        *body,
		Sound:       "default",
		Priority:    *priority,
		ImageURL:    *imageURL,
	}

	fmt.Printf("\n📡 Sending one-time push notification to Android device: %s...\n", *deviceToken)
	ctx := context.Background()
	if err := provider.SendPush(ctx, payload); err != nil {
		log.Fatalf("❌ Failed to send FCM push notification: %v\n", err)
	}

	fmt.Println("✅ Notification successfully sent via Firebase Cloud Messaging!")
}

func getEnvOrDefault(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func loadEnvFile(filename string) {
	file, err := os.Open(filename)
	if err != nil {
		return
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		val = strings.Trim(val, `"'`)

		if os.Getenv(key) == "" {
			_ = os.Setenv(key, val)
		}
	}
}
