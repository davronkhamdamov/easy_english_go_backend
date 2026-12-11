package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// DeleteFirebaseAccount locates the account by email and independently checks
// its provider ID before deleting it.
func (f *FCMProvider) DeleteFirebaseAccount(ctx context.Context, project, subject, email string, matchesID func(string) bool) error {
	token, _, err := f.exchangeAccessToken(ctx, "https://www.googleapis.com/auth/identitytoolkit")
	if err != nil {
		return err
	}
	call := func(action string, data any, result any) error {
		body, err := json.Marshal(data)
		if err != nil {
			return err
		}
		endpoint := "https://identitytoolkit.googleapis.com/v1/projects/" + url.PathEscape(project) + "/accounts:" + action
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := f.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("Firebase account %s failed (HTTP %d)", action, resp.StatusCode)
		}
		if result != nil {
			return json.NewDecoder(resp.Body).Decode(result)
		}
		return nil
	}

	if subject != "" && !matchesID(subject) {
		return fmt.Errorf("stored Firebase identity does not match account")
	}

	var lookup struct {
		Users []struct {
			LocalID string `json:"localId"`
		} `json:"users"`
	}
	filter := map[string][]string{"email": {email}}
	if subject != "" {
		filter = map[string][]string{"localId": {subject}}
	}
	if err := call("lookup", filter, &lookup); err != nil {
		return err
	}
	for _, account := range lookup.Users {
		if matchesID(account.LocalID) {
			return call("delete", map[string]string{"localId": account.LocalID}, nil)
		}
	}
	return nil
}
