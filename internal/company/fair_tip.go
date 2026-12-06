package company

import (
	"context"
	"math/big"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"virungapay-be/internal/middleware"
	vpMoney "virungapay-be/internal/money"
)

// TipLedger is the wallet edge used by fair-price tips.
type TipLedger interface {
	EnsureTouristWallet(ctx context.Context, userID string) error
	TouristAvailableMinor(ctx context.Context, userID, currency string) (int64, error)
	DebitFairTip(ctx context.Context, tx *gorm.DB, userID string, amountMinor, feeMinor int64, currency, payeeName string) (ledgerGroupID string, err error)
	RefundFairTip(ctx context.Context, tx *gorm.DB, userID string, amountMinor, feeMinor int64, currency, payeeName string) (ledgerGroupID string, err error)
}

// EnsureTouristWallet opens the VirungaPass wallet when missing.
func (s *Service) EnsureTouristWallet(ctx context.Context, userID string) error {
	return s.ensureTouristWallet(ctx, userID)
}

// TouristAvailableMinor returns the spendable VirungaPass balance in minor units.
func (s *Service) TouristAvailableMinor(ctx context.Context, userID, currency string) (int64, error) {
	if err := s.ensureTouristWallet(ctx, userID); err != nil {
		return 0, err
	}
	wallet, err := s.touristWallet(ctx, s.store.DB(), userID, currency)
	if err != nil {
		return 0, err
	}
	return vpMoney.ParseDecimalToMinor(wallet.Balance, currency)
}

// DebitFairTip moves amount+fee from the tourist wallet into ova + fee_transaction.
func (s *Service) DebitFairTip(ctx context.Context, tx *gorm.DB, userID string, amountMinor, feeMinor int64, currency, payeeName string) (string, error) {
	if amountMinor <= 0 {
		return "", middleware.Invalid("invalid_request", "enter a tip amount")
	}
	if feeMinor < 0 {
		return "", middleware.Invalid("invalid_request", "fee cannot be negative")
	}
	gross, err := ratFromMinor(amountMinor+feeMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}
	fee, err := ratFromMinor(feeMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}
	net, err := ratFromMinor(amountMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}

	from, err := s.touristWallet(ctx, tx, userID, currency)
	if err != nil {
		return "", err
	}
	ova, err := s.store.PlatformWallet(ctx, tx, "ova", currency)
	if err != nil {
		return "", err
	}
	fees, err := s.store.PlatformWallet(ctx, tx, "fee_transaction", currency)
	if err != nil {
		return "", err
	}
	at := s.now()
	groupID := uuid.NewString()
	rows := []posting{
		{wallet: from.ID, delta: new(big.Rat).Neg(gross), direction: "out"},
		{wallet: ova.ID, delta: new(big.Rat).Set(net), direction: "in"},
	}
	if fee.Sign() > 0 {
		rows = append(rows, posting{wallet: fees.ID, delta: new(big.Rat).Set(fee), direction: "in"})
	}
	if err := s.applyWithGroup(ctx, tx, groupID, "tip", currency, at, gross, fee, net, txnDetail{
		FromName: "Tourist", ToName: payeeName, InvoiceNumber: "fair-tip",
	}, rows); err != nil {
		return "", err
	}
	return groupID, nil
}

// RefundFairTip credits amount+fee back to the tourist and drains ova + fee wallets.
func (s *Service) RefundFairTip(ctx context.Context, tx *gorm.DB, userID string, amountMinor, feeMinor int64, currency, payeeName string) (string, error) {
	if amountMinor <= 0 {
		return "", middleware.Invalid("invalid_request", "enter a tip amount")
	}
	gross, err := ratFromMinor(amountMinor+feeMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}
	fee, err := ratFromMinor(feeMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}
	net, err := ratFromMinor(amountMinor, currency)
	if err != nil {
		return "", middleware.Invalid("invalid_request", "unsupported currency")
	}

	to, err := s.touristWallet(ctx, tx, userID, currency)
	if err != nil {
		return "", err
	}
	ova, err := s.store.PlatformWallet(ctx, tx, "ova", currency)
	if err != nil {
		return "", err
	}
	fees, err := s.store.PlatformWallet(ctx, tx, "fee_transaction", currency)
	if err != nil {
		return "", err
	}
	at := s.now()
	groupID := uuid.NewString()
	rows := []posting{
		{wallet: to.ID, delta: new(big.Rat).Set(gross), direction: "in"},
		{wallet: ova.ID, delta: new(big.Rat).Neg(net), direction: "out"},
	}
	if fee.Sign() > 0 {
		rows = append(rows, posting{wallet: fees.ID, delta: new(big.Rat).Neg(fee), direction: "out"})
	}
	if err := s.applyWithGroup(ctx, tx, groupID, "tip_refund", currency, at, gross, fee, net, txnDetail{
		FromName: payeeName, ToName: "Tourist", InvoiceNumber: "fair-tip-refund",
	}, rows); err != nil {
		return "", err
	}
	return groupID, nil
}

func ratFromMinor(minor int64, currency string) (*big.Rat, error) {
	text, err := vpMoney.FormatMinor(minor, currency)
	if err != nil {
		return nil, err
	}
	rat, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return rat, nil
}
