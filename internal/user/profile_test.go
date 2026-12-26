package user

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestEditProfileWithAvatar(t *testing.T) {
	testEditProfileWithAvatar(t, NewMemoryRepository())
}

func testEditProfileWithAvatar(t *testing.T, repo UserRepository) {
	t.Helper()
	svc := NewUserService(repo, ServiceConfig{JWTSecret: []byte("profile-test-secret"), AccessTokenDuration: time.Hour})
	mux := http.NewServeMux()
	NewUserHandler(svc).RegisterRoutes(mux)

	account := &User{
		ID: "profile-editor", Email: "editor@example.test", FullName: "Original Name",
		Bio: "Existing bio", AvatarURL: "https://example.net/current.png", IsActive: true,
	}
	if err := repo.Create(t.Context(), account); err != nil {
		t.Fatal(err)
	}
	token, err := svc.GenerateJWT(account)
	if err != nil {
		t.Fatal(err)
	}

	const path = "/api/v1/user/profile"
	serveUserRequest(t, mux, http.MethodPatch, path, "", `{"full_name":"Other"}`, http.StatusUnauthorized)
	serveUserRequest(t, mux, http.MethodPatch, path, token, `{"full_name":"Other","avatar_image":"YQ=="}`, http.StatusBadRequest)
	if current, err := repo.GetByID(t.Context(), account.ID); err != nil || current.FullName != "Original Name" {
		t.Fatalf("invalid avatar changed account: %+v, %v", current, err)
	}

	var photo bytes.Buffer
	avatar := image.NewNRGBA(image.Rect(0, 0, 24, 16))
	avatar.Set(0, 0, color.NRGBA{R: 60, G: 80, B: 100, A: 255})
	if err := png.Encode(&photo, avatar); err != nil {
		t.Fatal(err)
	}
	name := "  Updated Name  "
	profile := patchProfile(t, mux, token, EditProfileRequest{FullName: &name, AvatarImage: photo.Bytes()})
	if profile.FullName != "Updated Name" || profile.Bio != "Existing bio" || profile.ID != account.ID {
		t.Fatalf("unexpected profile after edit: %+v", profile)
	}
	avatarURL, err := url.Parse(profile.AvatarURL)
	if err != nil || !avatarURL.IsAbs() {
		t.Fatalf("expected absolute avatar URL: %q", profile.AvatarURL)
	}
	served := serveUserRequest(t, mux, http.MethodGet, avatarURL.Path, "", "", http.StatusOK)
	if served.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("unexpected image type: %s", served.Header().Get("Content-Type"))
	}
	decoded, err := png.Decode(served.Body)
	if err != nil || decoded.At(0, 0) != avatar.At(0, 0) {
		t.Fatalf("avatar returned incorrect image: %v", err)
	}

	name = "Name Only"
	nameOnly := patchProfile(t, mux, token, EditProfileRequest{FullName: &name})
	if nameOnly.AvatarURL != profile.AvatarURL || nameOnly.FullName != name {
		t.Fatalf("name-only update did not preserve avatar: %+v", nameOnly)
	}
	photoOnly := patchProfile(t, mux, token, EditProfileRequest{AvatarImage: photo.Bytes()})
	if photoOnly.AvatarURL == profile.AvatarURL || photoOnly.FullName != name {
		t.Fatalf("avatar-only update did not preserve name: %+v", photoOnly)
	}
	serveUserRequest(t, mux, http.MethodGet, avatarURL.Path, "", "", http.StatusNotFound)

	if err := repo.Delete(t.Context(), account.ID); err != nil {
		t.Fatal(err)
	}
	newURL, err := url.Parse(photoOnly.AvatarURL)
	if err != nil {
		t.Fatal(err)
	}
	serveUserRequest(t, mux, http.MethodGet, newURL.Path, "", "", http.StatusNotFound)
}

func patchProfile(t *testing.T, mux http.Handler, token string, request EditProfileRequest) UserResponse {
	t.Helper()
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	result := serveUserRequest(t, mux, http.MethodPatch, "/api/v1/user/profile", token, string(body), http.StatusOK)
	var profile UserResponse
	if err := json.NewDecoder(result.Body).Decode(&profile); err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestProfileRoutesShareLegacyAccount(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewUserService(repo, ServiceConfig{JWTSecret: []byte("profile-test-secret"), AccessTokenDuration: time.Hour})
	mux := http.NewServeMux()
	NewUserHandler(svc).RegisterRoutes(mux)

	account := &User{ID: "legacy-user", Email: "legacy@example.com", FullName: "Legacy User", IsActive: true}
	if err := repo.Create(t.Context(), account); err != nil {
		t.Fatal(err)
	}
	token, err := svc.GenerateJWT(account)
	if err != nil {
		t.Fatal(err)
	}

	serveUserRequest(t, mux, http.MethodGet, "/api/v1/user/profile", "", "", http.StatusUnauthorized)
	serveUserRequest(t, mux, http.MethodPost, "/api/v1/users/profile", token,
		`{"full_name":"  Current Name  ","bio":"original bio","avatar_url":"https://example.com/avatar"}`, http.StatusCreated)
	serveUserRequest(t, mux, http.MethodPut, "/api/v1/user/profile", token, `{"bio":"revised bio"}`, http.StatusOK)
	for _, path := range []string{"/api/v1/user/profile", "/api/v1/users/me"} {
		result := serveUserRequest(t, mux, http.MethodGet, path, token, "", http.StatusOK)
		var profile UserResponse
		if err := json.NewDecoder(result.Body).Decode(&profile); err != nil {
			t.Fatal(err)
		}
		if profile.ID != account.ID || profile.FullName != "Current Name" || profile.Status != "active" ||
			profile.Bio != "revised bio" || profile.AvatarURL != "" {
			t.Errorf("%s returned unexpected legacy profile: %+v", path, profile)
		}
	}
	serveUserRequest(t, mux, http.MethodDelete, "/api/v1/user/account", token, "", http.StatusOK)
	serveUserRequest(t, mux, http.MethodGet, "/api/v1/users/me", token, "", http.StatusUnauthorized)
}
