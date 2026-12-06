// Package kyc issues Sumsub SDK tokens and keeps users.kyc_status in sync.
package kyc

import (
	"context"
	"strings"
	"time"

	"virungapay-be/internal/auth"
	"virungapay-be/internal/middleware"
	"virungapay-be/internal/sumsub"
)

// Users is the slice of auth persistence KYC needs.
type Users interface {
	ByID(ctx context.Context, id string) (auth.User, error)
	SetKYCStatus(ctx context.Context, id, status string, at time.Time) error
}

// Service mints SDK tokens and updates KYC status from Sumsub.
type Service struct {
	users  Users
	client *sumsub.Client
	cfg    sumsub.Config
}

// NewService builds the KYC service.
func NewService(users Users, client *sumsub.Client, cfg sumsub.Config) *Service {
	return &Service{users: users, client: client, cfg: cfg}
}

// AccessTokenResponse is returned to the mobile SDK.
type AccessTokenResponse struct {
	Token     string `json:"token"`
	UserID    string `json:"user_id"`
	LevelName string `json:"level_name"`
}

// AccessToken creates a Sumsub SDK access token for the signed-in user.
func (s *Service) AccessToken(ctx context.Context, userID string) (AccessTokenResponse, error) {
	if !s.cfg.Enabled() {
		return AccessTokenResponse{}, middleware.Unavailable("kyc_not_configured", "identity verification is not configured")
	}
	user, err := s.users.ByID(ctx, userID)
	if err != nil {
		return AccessTokenResponse{}, middleware.Unauthorized("invalid_credentials", "sign in again")
	}
	if user.Role != auth.RoleTourist && user.Role != auth.RoleGuide {
		return AccessTokenResponse{}, middleware.Forbidden("forbidden", "only a tourist or guide can verify identity here")
	}
	token, err := s.client.CreateAccessToken(ctx, user.ID, user.Email, user.Phone)
	if err != nil {
		return AccessTokenResponse{}, middleware.Internal("sumsub_error", "could not start identity verification: "+err.Error())
	}
	if user.KYCStatus == "none" || user.KYCStatus == "" {
		_ = s.users.SetKYCStatus(ctx, user.ID, "pending", time.Now().UTC())
	}
	return AccessTokenResponse{
		Token:     token.Token,
		UserID:    user.ID,
		LevelName: s.cfg.LevelName,
	}, nil
}

// SyncResponse is the refreshed KYC status after checking Sumsub.
type SyncResponse struct {
	KYCStatus string `json:"kyc_status"`
}

// Sync pulls the applicant review from Sumsub and updates our user row.
func (s *Service) Sync(ctx context.Context, userID string) (SyncResponse, error) {
	if !s.cfg.Enabled() {
		return SyncResponse{}, middleware.Unavailable("kyc_not_configured", "identity verification is not configured")
	}
	user, err := s.users.ByID(ctx, userID)
	if err != nil {
		return SyncResponse{}, middleware.Unauthorized("invalid_credentials", "sign in again")
	}
	applicant, err := s.client.ApplicantByExternalUserID(ctx, user.ID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "404") {
			status := user.KYCStatus
			if status == "" {
				status = "none"
			}
			return SyncResponse{KYCStatus: status}, nil
		}
		return SyncResponse{}, middleware.Internal("sumsub_error", "could not refresh identity status")
	}
	status := sumsub.MapKYCStatus(applicant)
	if err := s.users.SetKYCStatus(ctx, user.ID, status, time.Now().UTC()); err != nil {
		return SyncResponse{}, middleware.Internal("internal_error", "internal server error")
	}
	return SyncResponse{KYCStatus: status}, nil
}

// ApplyWebhook updates KYC from a Sumsub applicant webhook payload.
func (s *Service) ApplyWebhook(ctx context.Context, externalUserID, reviewAnswer, reviewStatus string) error {
	externalUserID = strings.TrimSpace(externalUserID)
	if externalUserID == "" {
		return nil
	}
	if _, err := s.users.ByID(ctx, externalUserID); err != nil {
		return nil
	}
	status := sumsub.MapReview(reviewAnswer, reviewStatus)
	return s.users.SetKYCStatus(ctx, externalUserID, status, time.Now().UTC())
}
