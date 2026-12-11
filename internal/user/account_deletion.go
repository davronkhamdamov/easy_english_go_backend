package user

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type FirebaseAccountDeleter interface {
	DeleteFirebaseAccount(context.Context, string, string, string, func(string) bool) error
}

func (s *UserServiceImpl) ConfigureAccountDeletion(djangoURL, secret string, firebase FirebaseAccountDeleter) {
	s.deleteRelatedAccount = func(ctx context.Context, account *User) error {
		if djangoURL == "" || secret == "" {
			return errors.New("account cleanup is unavailable")
		}
		// Legacy social IDs used an abbreviated subject hash without storing the subject.
		if account.FirebaseSubject != "" || (account.PasswordHash == "" && len(account.ID) == 16) {
			project := os.Getenv("FIREBASE_PROJECT_ID")
			if firebase == nil || project == "" {
				return errors.New("social account cleanup is unavailable")
			}
			err := firebase.DeleteFirebaseAccount(ctx, project, account.FirebaseSubject, account.Email, func(subject string) bool {
				legacyID := fmt.Sprintf("usr_%x", sha256.Sum256([]byte("google:"+subject)))[:16]
				firebaseID := socialAccountID("https://securetoken.google.com/"+project, project, subject)
				return account.ID == firebaseID || account.ID == legacyID
			})
			if err != nil {
				return fmt.Errorf("Firebase cleanup: %w", err)
			}
		}

		endpoint := strings.TrimRight(djangoURL, "/") + "/internal/accounts/" + url.PathEscape(account.ID) + "/"
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
		if err != nil {
			return err
		}
		req.Header.Set("X-Gateway-Secret", secret)
		client := &http.Client{
			Timeout:       8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			return fmt.Errorf("Django account cleanup failed (HTTP %d)", resp.StatusCode)
		}
		return nil
	}
}

func (s *UserServiceImpl) AdminDeleteUser(ctx context.Context, id string) error {
	account, err := s.repo.GetByID(ctx, id)
	if errors.Is(err, ErrUserNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if s.deleteRelatedAccount != nil {
		// Pause authentication before cross-service cleanup. The same deletion
		// can be retried with the original access token or from the admin portal.
		account.IsActive = false
		account.Status = "suspended"
		if err := s.repo.Update(ctx, account); err != nil {
			return err
		}
		if err := s.repo.RevokeAllUserSessions(ctx, id); err != nil {
			return err
		}
		if s.notifService != nil {
			if err := s.notifService.DeleteAccountNotifications(ctx, id); err != nil {
				return err
			}
		}
		if err := s.deleteRelatedAccount(ctx, account); err != nil {
			return err
		}
	}
	err = s.repo.Delete(ctx, id)
	if errors.Is(err, ErrUserNotFound) {
		return nil
	}
	return err
}
