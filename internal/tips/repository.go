package tips

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errNotFound = errors.New("not found")

// Repository is tip persistence.
type Repository struct {
	db *gorm.DB
}

// NewRepository builds the tips repository.
func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// DB returns the underlying handle.
func (r *Repository) DB() *gorm.DB { return r.db }

type payeeRow struct {
	ID               string `gorm:"type:uuid;primaryKey"`
	DisplayName      string
	Role             string
	SupplierID       *string
	Region           string
	Network          string
	MSISDNCiphertext []byte `gorm:"column:msisdn_ciphertext"`
	MSISDNNonce      []byte `gorm:"column:msisdn_nonce"`
	MSISDNLast4      string `gorm:"column:msisdn_last4"`
	PhotoURL         string
	Status           string
	QRToken          string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (payeeRow) TableName() string { return "payees" }

type guideRow struct {
	ID             string `gorm:"type:uuid;primaryKey"`
	Kind           string
	Code           string
	Label          string
	Region         string
	Currency       string
	MinMinor       int64
	SuggestedMinor int64
	MaxMinor       int64
	Unit           string
	Notes          string
	Source         string
	ReviewedAt     *time.Time
	Version        int
	IsCurrent      bool
	CreatedAt      time.Time
}

func (guideRow) TableName() string { return "price_guide_entries" }

type tipGroupRow struct {
	ID          string `gorm:"type:uuid;primaryKey"`
	PayerUserID string
	Message     string
	CreatedAt   time.Time
}

func (tipGroupRow) TableName() string { return "tip_groups" }

type tipRow struct {
	ID             string `gorm:"type:uuid;primaryKey"`
	GroupID        *string
	PayerUserID    string
	PayeeID        string
	AmountMinor    int64
	Currency       string
	FeeMinor       int64
	Message        string
	Status         string
	ProviderRef    string
	IdempotencyKey string
	LedgerGroupID  string
	RefundGroupID  string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (tipRow) TableName() string { return "tips" }

type limitsRow struct {
	ID                int16 `gorm:"primaryKey"`
	MaxTipMinor       int64
	MaxDailyTipsMinor int64
	FeeFlatMinor      int64
	FeeBps            int
	Currency          string
	UpdatedAt         time.Time
}

func (limitsRow) TableName() string { return "tip_limits" }

func (r *Repository) InsertPayee(ctx context.Context, db *gorm.DB, p Payee, ciphertext, nonce []byte) error {
	if db == nil {
		db = r.db
	}
	var supplier *string
	if p.SupplierID != "" {
		supplier = &p.SupplierID
	}
	return db.WithContext(ctx).Create(&payeeRow{
		ID: p.ID, DisplayName: p.DisplayName, Role: p.Role, SupplierID: supplier,
		Region: p.Region, Network: p.Network, MSISDNCiphertext: ciphertext, MSISDNNonce: nonce,
		MSISDNLast4: p.MSISDNLast4, PhotoURL: p.PhotoURL, Status: p.Status, QRToken: p.QRToken,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}).Error
}

func (r *Repository) UpdatePayee(ctx context.Context, db *gorm.DB, p Payee, ciphertext, nonce []byte) error {
	if db == nil {
		db = r.db
	}
	var supplier *string
	if p.SupplierID != "" {
		supplier = &p.SupplierID
	}
	res := db.WithContext(ctx).Model(&payeeRow{}).Where("id = ?", p.ID).Updates(map[string]any{
		"display_name": p.DisplayName, "role": p.Role, "supplier_id": supplier,
		"region": p.Region, "network": p.Network, "msisdn_ciphertext": ciphertext,
		"msisdn_nonce": nonce, "msisdn_last4": p.MSISDNLast4, "photo_url": p.PhotoURL,
		"status": p.Status, "updated_at": p.UpdatedAt,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) SetPayeeStatus(ctx context.Context, db *gorm.DB, id, status string, at time.Time) error {
	if db == nil {
		db = r.db
	}
	res := db.WithContext(ctx).Model(&payeeRow{}).Where("id = ?", id).Updates(map[string]any{
		"status": status, "updated_at": at,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) PayeeByID(ctx context.Context, id string) (Payee, []byte, []byte, error) {
	var row payeeRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Payee{}, nil, nil, errNotFound
	}
	if err != nil {
		return Payee{}, nil, nil, err
	}
	return mapPayee(row), row.MSISDNCiphertext, row.MSISDNNonce, nil
}

func (r *Repository) PayeeByToken(ctx context.Context, token string) (Payee, error) {
	var row payeeRow
	err := r.db.WithContext(ctx).Where("qr_token = ?", token).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Payee{}, errNotFound
	}
	if err != nil {
		return Payee{}, err
	}
	return mapPayee(row), nil
}

func (r *Repository) ListPayees(ctx context.Context) ([]Payee, error) {
	var rows []payeeRow
	if err := r.db.WithContext(ctx).Order("created_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Payee, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapPayee(row))
	}
	return out, nil
}

func mapPayee(row payeeRow) Payee {
	p := Payee{
		ID: row.ID, DisplayName: row.DisplayName, Role: row.Role, Region: row.Region,
		Network: row.Network, MSISDNLast4: row.MSISDNLast4, PhotoURL: row.PhotoURL,
		Status: row.Status, QRToken: row.QRToken, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.SupplierID != nil {
		p.SupplierID = *row.SupplierID
	}
	return p
}

func (r *Repository) CurrentGuide(ctx context.Context, region, kind string) ([]GuideEntry, error) {
	q := r.db.WithContext(ctx).Where("is_current = TRUE")
	if region != "" {
		q = q.Where("region = ?", region)
	}
	if kind != "" {
		q = q.Where("kind = ?", kind)
	}
	var rows []guideRow
	if err := q.Order("region, code").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]GuideEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, GuideEntry{
			ID: row.ID, Kind: row.Kind, Code: row.Code, Label: row.Label, Region: row.Region,
			Currency: row.Currency, MinMinor: row.MinMinor, SuggestedMinor: row.SuggestedMinor,
			MaxMinor: row.MaxMinor, Unit: row.Unit, Notes: row.Notes, Source: row.Source,
			ReviewedAt: row.ReviewedAt, Version: row.Version, IsCurrent: row.IsCurrent,
		})
	}
	return out, nil
}

func (r *Repository) InsertGuideVersion(ctx context.Context, db *gorm.DB, entry GuideEntry) error {
	if db == nil {
		db = r.db
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&guideRow{}).
			Where("code = ? AND region = ? AND kind = ? AND is_current = TRUE", entry.Code, entry.Region, entry.Kind).
			Update("is_current", false).Error; err != nil {
			return err
		}
		return tx.Create(&guideRow{
			ID: entry.ID, Kind: entry.Kind, Code: entry.Code, Label: entry.Label, Region: entry.Region,
			Currency: entry.Currency, MinMinor: entry.MinMinor, SuggestedMinor: entry.SuggestedMinor,
			MaxMinor: entry.MaxMinor, Unit: entry.Unit, Notes: entry.Notes, Source: entry.Source,
			ReviewedAt: entry.ReviewedAt, Version: entry.Version, IsCurrent: true, CreatedAt: time.Now().UTC(),
		}).Error
	})
}

func (r *Repository) NextGuideVersion(ctx context.Context, code, region, kind string) (int, error) {
	var version int
	err := r.db.WithContext(ctx).Raw(`
SELECT COALESCE(MAX(version), 0) FROM price_guide_entries
WHERE code = ? AND region = ? AND kind = ?
`, code, region, kind).Scan(&version).Error
	return version + 1, err
}

func (r *Repository) Limits(ctx context.Context) (Limits, error) {
	var row limitsRow
	err := r.db.WithContext(ctx).First(&row, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Limits{}, errNotFound
	}
	if err != nil {
		return Limits{}, err
	}
	return Limits{
		MaxTipMinor: row.MaxTipMinor, MaxDailyTipsMinor: row.MaxDailyTipsMinor,
		FeeFlatMinor: row.FeeFlatMinor, FeeBps: row.FeeBps, Currency: row.Currency, UpdatedAt: row.UpdatedAt,
	}, nil
}

func (r *Repository) SaveLimits(ctx context.Context, limits Limits, at time.Time) error {
	return r.db.WithContext(ctx).Model(&limitsRow{}).Where("id = 1").Updates(map[string]any{
		"max_tip_minor": limits.MaxTipMinor, "max_daily_tips_minor": limits.MaxDailyTipsMinor,
		"fee_flat_minor": limits.FeeFlatMinor, "fee_bps": limits.FeeBps,
		"currency": limits.Currency, "updated_at": at,
	}).Error
}

func (r *Repository) TipByIdempotency(ctx context.Context, key string) (Tip, error) {
	var row tipRow
	err := r.db.WithContext(ctx).Where("idempotency_key = ?", key).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Tip{}, errNotFound
	}
	if err != nil {
		return Tip{}, err
	}
	return mapTip(row), nil
}

func (r *Repository) TipByID(ctx context.Context, db *gorm.DB, id string) (Tip, error) {
	return r.loadTip(ctx, db, "id = ?", id, false)
}

func (r *Repository) TipByIDForUpdate(ctx context.Context, db *gorm.DB, id string) (Tip, error) {
	return r.loadTip(ctx, db, "id = ?", id, true)
}

func (r *Repository) TipByProviderRef(ctx context.Context, db *gorm.DB, ref string) (Tip, error) {
	return r.loadTip(ctx, db, "provider_ref = ?", ref, true)
}

func (r *Repository) loadTip(ctx context.Context, db *gorm.DB, where string, arg any, forUpdate bool) (Tip, error) {
	if db == nil {
		db = r.db
	}
	q := db.WithContext(ctx).Where(where, arg)
	if forUpdate {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row tipRow
	err := q.First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Tip{}, errNotFound
	}
	if err != nil {
		return Tip{}, err
	}
	return mapTip(row), nil
}

func (r *Repository) InsertTipGroup(ctx context.Context, db *gorm.DB, id, payerID, message string, at time.Time) error {
	return db.WithContext(ctx).Create(&tipGroupRow{
		ID: id, PayerUserID: payerID, Message: message, CreatedAt: at,
	}).Error
}

func (r *Repository) InsertTip(ctx context.Context, db *gorm.DB, tip Tip) error {
	var groupID *string
	if tip.GroupID != "" {
		groupID = &tip.GroupID
	}
	return db.WithContext(ctx).Create(&tipRow{
		ID: tip.ID, GroupID: groupID, PayerUserID: tip.PayerUserID, PayeeID: tip.PayeeID,
		AmountMinor: tip.AmountMinor, Currency: tip.Currency, FeeMinor: tip.FeeMinor,
		Message: tip.Message, Status: tip.Status, ProviderRef: tip.ProviderRef,
		IdempotencyKey: tip.IdempotencyKey, LedgerGroupID: tip.LedgerGroupID,
		RefundGroupID: tip.RefundGroupID, CreatedAt: tip.CreatedAt, UpdatedAt: tip.UpdatedAt,
	}).Error
}

func (r *Repository) UpdateTipPayout(ctx context.Context, db *gorm.DB, id, ref, status string, at time.Time) error {
	return db.WithContext(ctx).Model(&tipRow{}).Where("id = ?", id).Updates(map[string]any{
		"provider_ref": ref, "status": status, "updated_at": at,
	}).Error
}

func (r *Repository) MarkTipRefunded(ctx context.Context, db *gorm.DB, id, refundGroupID string, at time.Time) (bool, error) {
	res := db.WithContext(ctx).Model(&tipRow{}).
		Where("id = ? AND refund_group_id = ''", id).
		Updates(map[string]any{
			"status": StatusRefunded, "refund_group_id": refundGroupID, "updated_at": at,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *Repository) MarkTipSent(ctx context.Context, db *gorm.DB, id string, at time.Time) error {
	return db.WithContext(ctx).Model(&tipRow{}).
		Where("id = ? AND status = ?", id, StatusPending).
		Updates(map[string]any{"status": StatusSent, "updated_at": at}).Error
}

func (r *Repository) MarkTipFailed(ctx context.Context, db *gorm.DB, id string, at time.Time) error {
	return db.WithContext(ctx).Model(&tipRow{}).
		Where("id = ? AND status IN ?", id, []string{StatusPending, StatusSent}).
		Updates(map[string]any{"status": StatusFailed, "updated_at": at}).Error
}

func (r *Repository) DailyTipTotal(ctx context.Context, db *gorm.DB, userID, currency string, dayStart time.Time) (int64, error) {
	var total int64
	err := db.WithContext(ctx).Raw(`
SELECT COALESCE(SUM(amount_minor + fee_minor), 0)
FROM tips
WHERE payer_user_id = ? AND currency = ? AND created_at >= ?
  AND status IN ('pending', 'sent')
`, userID, currency, dayStart).Scan(&total).Error
	return total, err
}

func (r *Repository) ListTips(ctx context.Context, userID string, limit int, cursor time.Time, cursorID string) ([]Tip, error) {
	q := r.db.WithContext(ctx).Where("payer_user_id = ?", userID)
	if !cursor.IsZero() {
		q = q.Where("(created_at, id) < (?, ?)", cursor, cursorID)
	}
	var rows []tipRow
	if err := q.Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Tip, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapTip(row))
	}
	return out, nil
}

func (r *Repository) FailedTips(ctx context.Context) ([]Tip, error) {
	var rows []tipRow
	if err := r.db.WithContext(ctx).Where("status = ?", StatusFailed).Order("created_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Tip, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapTip(row))
	}
	return out, nil
}

func mapTip(row tipRow) Tip {
	t := Tip{
		ID: row.ID, PayerUserID: row.PayerUserID, PayeeID: row.PayeeID,
		AmountMinor: row.AmountMinor, Currency: row.Currency, FeeMinor: row.FeeMinor,
		Message: row.Message, Status: row.Status, ProviderRef: row.ProviderRef,
		IdempotencyKey: row.IdempotencyKey, LedgerGroupID: row.LedgerGroupID,
		RefundGroupID: row.RefundGroupID, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.GroupID != nil {
		t.GroupID = *row.GroupID
	}
	return t
}
