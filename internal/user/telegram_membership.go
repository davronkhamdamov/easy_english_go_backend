package user

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type TelegramMembership struct {
	Allowed bool `json:"allowed"`
	Linked  bool `json:"linked"`
}

func (h *UserHandler) ConfigureTelegramMembership(djangoURL, gatewaySecret string) {
	if djangoURL == "" || gatewaySecret == "" {
		return
	}
	endpoint := strings.TrimRight(djangoURL, "/") + "/api/v1/telegram-membership/"
	client := &http.Client{
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	h.telegramMembership = func(ctx context.Context, userID, role string) *TelegramMembership {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil
		}
		req.Header.Set("X-Gateway-Secret", gatewaySecret)
		req.Header.Set("X-User-ID", userID)
		req.Header.Set("X-User-Role", role)
		req.Header.Set("X-User-Roles", role)
		resp, err := client.Do(req)
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil
		}

		var status struct {
			Allowed *bool `json:"allowed"`
			Linked  bool  `json:"linked"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&status); err != nil || status.Allowed == nil {
			return nil
		}
		return &TelegramMembership{Allowed: *status.Allowed, Linked: status.Linked}
	}
}
