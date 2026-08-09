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

	deviceToken := flag.String("token", "", "Target iOS APNs Device Token (hexadecimal)")
	title := flag.String("title", "Easy English Test 🎯", "Notification Title")
	body := flag.String("body", "Hello from your local Go backend!", "Notification Body text")
	topic := flag.String("topic", getEnvOrDefault("APNS_TOPIC", "uz.cordialsoft.easyenglish"), "iOS App Bundle ID")
	keyID := flag.String("key-id", getEnvOrDefault("APNS_KEY_ID", "893SL4893B"), "Apple Developer 10-char Key ID")
	teamID := flag.String("team-id", getEnvOrDefault("APNS_TEAM_ID", "TEAM_EASY_ENGLISH"), "Apple Developer 10-char Team ID")
	keyPath := flag.String("key-path", getEnvOrDefault("APNS_KEY_PATH", "AuthKey_893SL4893B.p8"), "Path to .p8 key file")
	isProd := flag.Bool("prod", false, "Use Production APNs environment (default false: Sandbox)")

	flag.Parse()

	if *deviceToken == "" {
		fmt.Println("Usage: go run ./cmd/send_push -token=\"<YOUR_IOS_DEVICE_TOKEN>\" [-title=\"...\"] [-body=\"...\"]")
		fmt.Println("\nError: -token flag is required.")
		os.Exit(1)
	}

	cfg := notification.APNsConfig{
		KeyID:      *keyID,
		TeamID:     *teamID,
		Topic:      *topic,
		KeyPath:    *keyPath,
		Production: *isProd,
	}

	fmt.Printf("🚀 Initializing APNs Provider...\n")
	fmt.Printf("   Key File : %s\n", cfg.KeyPath)
	fmt.Printf("   Key ID   : %s\n", cfg.KeyID)
	fmt.Printf("   Team ID  : %s\n", cfg.TeamID)
	fmt.Printf("   Topic    : %s\n", cfg.Topic)
	fmt.Printf("   Env      : %s\n", map[bool]string{true: "Production", false: "Sandbox (Development)"}[cfg.Production])

	provider, err := notification.NewAPNsProvider(cfg)
	if err != nil {
		log.Fatalf("❌ Failed to initialize APNs provider: %v\n", err)
	}

	payload := &notification.PushPayload{
		DeviceToken: *deviceToken,
		Title:       *title,
		Body:        *body,
		Badge:       1,
		Sound:       "default",
	}

	fmt.Printf("\n📡 Sending one-time push notification to device token: %s...\n", *deviceToken)
	ctx := context.Background()
	if err := provider.SendPush(ctx, payload); err != nil {
		log.Fatalf("❌ Failed to send APNs push notification: %v\n", err)
	}

	fmt.Println("✅ Notification successfully sent to Apple APNs servers!")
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
