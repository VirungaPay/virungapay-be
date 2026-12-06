package company

import (
	"context"
	"math/big"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"virungapay-be/internal/middleware"
)

// BookingLedger is the wallet edge used by curated experience bookings.
type BookingLedger interface {
	EnsureTouristWallet(ctx context.Context, userID string) error
	TouristAvailableMinor(ctx context.Context, userID, currency string) (int64, error)
	HoldBooking(ctx context.Context, tx *gorm.DB, userID string, amountMinor int64, currency, experienceTitle string) (ledgerGroupID string, err error)
	CaptureBooking(ctx context.Context, tx *gorm.DB, commissionMinor int64, currency, experienceTitle string) (ledgerGroupID string, err error)
	RefundBooking(ctx context.Context, tx *gorm.DB, userID string, amountMinor int64, currency, experienceTitle string) (ledgerGroupID string, err error)
}

// HoldBooking reserves funds: tourist wallet → ova (kind booking_hold).
func (s *Service) HoldBooking(ctx context.Context, tx *gorm.DB, userID string, amountMinor int64, currency, experienceTitle string) (string, error) {
	if amountMinor <= 0 {
		return "", middleware.Invalid("invalid_request", "enter a booking amount")
	}
	gross, err := ratFromMinor(amountMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}
	zero := new(big.Rat)
	from, err := s.touristWallet(ctx, tx, userID, currency)
	if err != nil {
		return "", err
	}
	ova, err := s.store.PlatformWallet(ctx, tx, "ova", currency)
	if err != nil {
		return "", err
	}
	at := s.now()
	groupID := uuid.NewString()
	rows := []posting{
		{wallet: from.ID, delta: new(big.Rat).Neg(gross), direction: "out"},
		{wallet: ova.ID, delta: new(big.Rat).Set(gross), direction: "in"},
	}
	if err := s.applyWithGroup(ctx, tx, groupID, "booking_hold", currency, at, gross, zero, gross, txnDetail{
		FromName: "Tourist", ToName: experienceTitle, InvoiceNumber: "experience-hold",
	}, rows); err != nil {
		return "", err
	}
	return groupID, nil
}

// CaptureBooking moves the platform commission from ova into fee_transaction.
// Net supplier share stays in ova until a later payout run.
func (s *Service) CaptureBooking(ctx context.Context, tx *gorm.DB, commissionMinor int64, currency, experienceTitle string) (string, error) {
	if commissionMinor < 0 {
		return "", middleware.Invalid("invalid_request", "commission cannot be negative")
	}
	zero := new(big.Rat)
	at := s.now()
	groupID := uuid.NewString()
	if commissionMinor == 0 {
		// Still record a zero-fee capture marker via a no-op fee of 0 — insert txn only.
		if err := s.applyWithGroup(ctx, tx, groupID, "booking_capture", currency, at, zero, zero, zero, txnDetail{
			FromName: experienceTitle, ToName: "Platform", InvoiceNumber: "experience-capture",
		}, nil); err != nil {
			return "", err
		}
		return groupID, nil
	}
	fee, err := ratFromMinor(commissionMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}
	ova, err := s.store.PlatformWallet(ctx, tx, "ova", currency)
	if err != nil {
		return "", err
	}
	fees, err := s.store.PlatformWallet(ctx, tx, "fee_transaction", currency)
	if err != nil {
		return "", err
	}
	rows := []posting{
		{wallet: ova.ID, delta: new(big.Rat).Neg(fee), direction: "out"},
		{wallet: fees.ID, delta: new(big.Rat).Set(fee), direction: "in"},
	}
	if err := s.applyWithGroup(ctx, tx, groupID, "booking_capture", currency, at, fee, fee, zero, txnDetail{
		FromName: experienceTitle, ToName: "Platform", InvoiceNumber: "experience-capture",
	}, rows); err != nil {
		return "", err
	}
	return groupID, nil
}

// RefundBooking returns held funds from ova to the tourist (kind booking_refund).
func (s *Service) RefundBooking(ctx context.Context, tx *gorm.DB, userID string, amountMinor int64, currency, experienceTitle string) (string, error) {
	if amountMinor <= 0 {
		return "", middleware.Invalid("invalid_request", "enter a refund amount")
	}
	gross, err := ratFromMinor(amountMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}
	zero := new(big.Rat)
	to, err := s.touristWallet(ctx, tx, userID, currency)
	if err != nil {
		return "", err
	}
	ova, err := s.store.PlatformWallet(ctx, tx, "ova", currency)
	if err != nil {
		return "", err
	}
	at := s.now()
	groupID := uuid.NewString()
	rows := []posting{
		{wallet: to.ID, delta: new(big.Rat).Set(gross), direction: "in"},
		{wallet: ova.ID, delta: new(big.Rat).Neg(gross), direction: "out"},
	}
	if err := s.applyWithGroup(ctx, tx, groupID, "booking_refund", currency, at, gross, zero, gross, txnDetail{
		FromName: experienceTitle, ToName: "Tourist", InvoiceNumber: "experience-refund",
	}, rows); err != nil {
		return "", err
	}
	return groupID, nil
}
