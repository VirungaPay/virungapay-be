package company

import (
	"context"
	"math/big"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"virungapay-be/internal/middleware"
)

// DonationLedger is the wallet edge used by impact donations.
type DonationLedger interface {
	EnsureTouristWallet(ctx context.Context, userID string) error
	TouristAvailableMinor(ctx context.Context, userID, currency string) (int64, error)
	DebitDonation(ctx context.Context, tx *gorm.DB, userID string, amountMinor int64, currency, projectName string) (ledgerGroupID string, err error)
}

// DebitDonation moves the donation amount from the tourist wallet into ova.
// No platform fee in MVP; fee line on the receipt is zero.
func (s *Service) DebitDonation(ctx context.Context, tx *gorm.DB, userID string, amountMinor int64, currency, projectName string) (string, error) {
	if amountMinor <= 0 {
		return "", middleware.Invalid("invalid_request", "enter a donation amount")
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
	if err := s.applyWithGroup(ctx, tx, groupID, "donation", currency, at, gross, zero, gross, txnDetail{
		FromName: "Tourist", ToName: projectName, InvoiceNumber: "impact-donation",
	}, rows); err != nil {
		return "", err
	}
	return groupID, nil
}
