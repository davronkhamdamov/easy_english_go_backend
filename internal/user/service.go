package user

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"easy/internal/notification"
)

// Config holds service configurations such as JWT secret and token expiration durations.
type ServiceConfig struct {
	JWTSecret            []byte
	AccessTokenDuration  time.Duration
	RefreshTokenDuration time.Duration
}

// DefaultServiceConfig returns sane production defaults with 30-day access token lifetime.
func DefaultServiceConfig(jwtSecret string) ServiceConfig {
	if jwtSecret == "" {
		jwtSecret = "super-secret-mvp-jwt-key-change-in-production"
	}

	accessDuration := 30 * 24 * time.Hour
	if durStr := os.Getenv("JWT_ACCESS_TOKEN_DURATION"); durStr != "" {
		if dur, err := time.ParseDuration(durStr); err == nil {
			accessDuration = dur
		} else if strings.HasSuffix(durStr, "d") {
			if days, err := strconv.Atoi(strings.TrimSuffix(durStr, "d")); err == nil {
				accessDuration = time.Duration(days) * 24 * time.Hour
			}
		}
	}

	refreshDuration := 90 * 24 * time.Hour
	if durStr := os.Getenv("JWT_REFRESH_TOKEN_DURATION"); durStr != "" {
		if dur, err := time.ParseDuration(durStr); err == nil {
			refreshDuration = dur
		} else if strings.HasSuffix(durStr, "d") {
			if days, err := strconv.Atoi(strings.TrimSuffix(durStr, "d")); err == nil {
				refreshDuration = time.Duration(days) * 24 * time.Hour
			}
		}
	}

	return ServiceConfig{
		JWTSecret:            []byte(jwtSecret),
		AccessTokenDuration:  accessDuration,
		RefreshTokenDuration: refreshDuration,
	}
}

// UserServiceImpl implements the UserService interface.
type UserServiceImpl struct {
	repo                 UserRepository
	config               ServiceConfig
	notifService         notification.Service
	deleteRelatedAccount func(context.Context, *User) error
}

// NewUserService creates a new instance of UserService.
func NewUserService(repo UserRepository, cfg ServiceConfig, notifService ...notification.Service) *UserServiceImpl {
	svc := &UserServiceImpl{
		repo:   repo,
		config: cfg,
	}
	if len(notifService) > 0 {
		svc.notifService = notifService[0]
	}
	return svc
}

// SetNotificationService sets the notification service instance.
func (s *UserServiceImpl) SetNotificationService(notif notification.Service) {
	s.notifService = notif
}
