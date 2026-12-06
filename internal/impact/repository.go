package impact

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errNotFound = errors.New("not found")

// Repository is impact persistence.
type Repository struct {
	db *gorm.DB
}

// NewRepository builds the impact repository.
func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// DB returns the underlying handle.
func (r *Repository) DB() *gorm.DB { return r.db }

type receiptRow struct {
	ID         string `gorm:"type:uuid;primaryKey"`
	UserID     string
	SourceType string
	SourceID   string
	Reference  string
	Currency   string
	TotalMinor int64
	IssuedAt   time.Time
	Status     string
	VoidReason string
	TaxNote    string
	CreatedAt  time.Time
}

func (receiptRow) TableName() string { return "receipts" }

type receiptLineRow struct {
	ID            string `gorm:"type:uuid;primaryKey"`
	ReceiptID     string
	RecipientType string
	RecipientRef  string
	Label         string
	Category      string
	AmountMinor   int64
	Currency      string
	SortOrder     int
}

func (receiptLineRow) TableName() string { return "receipt_lines" }

type projectRow struct {
	ID          string `gorm:"type:uuid;primaryKey"`
	Name        string
	Description string
	PartnerOrg  string
	Region      string
	Status      string
	ImageURL    string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (projectRow) TableName() string { return "impact_projects" }

type projectUpdateRow struct {
	ID          string `gorm:"type:uuid;primaryKey"`
	ProjectID   string
	Title       string
	Body        string
	ImageURL    string
	PublishedAt time.Time
	CreatedAt   time.Time
}

func (projectUpdateRow) TableName() string { return "impact_project_updates" }

type donationRow struct {
	ID             string `gorm:"type:uuid;primaryKey"`
	UserID         string
	ProjectID      string
	AmountMinor    int64
	Currency       string
	IsRoundup      bool
	Status         string
	PayoutStatus   string
	IdempotencyKey string
	LedgerGroupID  string
	CreatedAt      time.Time
}

func (donationRow) TableName() string { return "donations" }

type shareRow struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	UserID    string
	Token     string
	Scope     string
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

func (shareRow) TableName() string { return "impact_share_links" }

type outboxRow struct {
	ID            string `gorm:"type:uuid;primaryKey"`
	EventType     string
	AggregateType string
	AggregateID   string
	Payload       json.RawMessage `gorm:"type:jsonb"`
	CreatedAt     time.Time
	ProcessedAt   *time.Time
}

func (outboxRow) TableName() string { return "impact_outbox" }

func (r *Repository) InsertOutbox(ctx context.Context, tx *gorm.DB, row outboxRow) error {
	db := r.use(tx)
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event_type"}, {Name: "aggregate_id"}},
		DoNothing: true,
	}).Create(&row).Error
}

func (r *Repository) MarkOutboxProcessed(ctx context.Context, tx *gorm.DB, id string, at time.Time) error {
	return r.use(tx).WithContext(ctx).Model(&outboxRow{}).Where("id = ? AND processed_at IS NULL", id).
		Update("processed_at", at).Error
}

func (r *Repository) PendingOutbox(ctx context.Context, tx *gorm.DB, eventType, aggregateID string) (outboxRow, error) {
	var row outboxRow
	err := r.use(tx).WithContext(ctx).
		Where("event_type = ? AND aggregate_id = ?", eventType, aggregateID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return outboxRow{}, errNotFound
	}
	return row, err
}

func (r *Repository) InsertReceipt(ctx context.Context, tx *gorm.DB, receipt Receipt, lines []ReceiptLine) error {
	db := r.use(tx)
	row := receiptRow{
		ID: receipt.ID, UserID: receipt.UserID, SourceType: receipt.SourceType, SourceID: receipt.SourceID,
		Reference: receipt.Reference, Currency: receipt.Currency, TotalMinor: receipt.TotalMinor,
		IssuedAt: receipt.IssuedAt, Status: receipt.Status, VoidReason: receipt.VoidReason,
		TaxNote: receipt.TaxNote, CreatedAt: receipt.CreatedAt,
	}
	if err := db.WithContext(ctx).Create(&row).Error; err != nil {
		return err
	}
	for i, line := range lines {
		lr := receiptLineRow{
			ID: line.ID, ReceiptID: receipt.ID, RecipientType: line.RecipientType,
			RecipientRef: line.RecipientRef, Label: line.Label, Category: line.Category,
			AmountMinor: line.AmountMinor, Currency: line.Currency, SortOrder: line.SortOrder,
		}
		if lr.SortOrder == 0 && i > 0 {
			lr.SortOrder = i
		}
		if err := db.WithContext(ctx).Create(&lr).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) ReceiptBySource(ctx context.Context, tx *gorm.DB, sourceType, sourceID string) (Receipt, error) {
	var row receiptRow
	err := r.use(tx).WithContext(ctx).
		Where("source_type = ? AND source_id = ?", sourceType, sourceID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Receipt{}, errNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	return r.hydrateReceipt(ctx, tx, row)
}

func (r *Repository) ReceiptByID(ctx context.Context, tx *gorm.DB, id string) (Receipt, error) {
	var row receiptRow
	err := r.use(tx).WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Receipt{}, errNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	return r.hydrateReceipt(ctx, tx, row)
}

func (r *Repository) ReceiptByReference(ctx context.Context, tx *gorm.DB, reference string) (Receipt, error) {
	var row receiptRow
	err := r.use(tx).WithContext(ctx).Where("reference = ?", reference).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Receipt{}, errNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	return r.hydrateReceipt(ctx, tx, row)
}

func (r *Repository) hydrateReceipt(ctx context.Context, tx *gorm.DB, row receiptRow) (Receipt, error) {
	var lines []receiptLineRow
	if err := r.use(tx).WithContext(ctx).Where("receipt_id = ?", row.ID).
		Order("sort_order ASC, id ASC").Find(&lines).Error; err != nil {
		return Receipt{}, err
	}
	out := Receipt{
		ID: row.ID, UserID: row.UserID, SourceType: row.SourceType, SourceID: row.SourceID,
		Reference: row.Reference, Currency: row.Currency, TotalMinor: row.TotalMinor,
		IssuedAt: row.IssuedAt, Status: row.Status, VoidReason: row.VoidReason,
		TaxNote: row.TaxNote, CreatedAt: row.CreatedAt,
	}
	out.Lines = make([]ReceiptLine, 0, len(lines))
	for _, l := range lines {
		out.Lines = append(out.Lines, ReceiptLine{
			ID: l.ID, ReceiptID: l.ReceiptID, RecipientType: l.RecipientType,
			RecipientRef: l.RecipientRef, Label: l.Label, Category: l.Category,
			AmountMinor: l.AmountMinor, Currency: l.Currency, SortOrder: l.SortOrder,
		})
	}
	return out, nil
}

func (r *Repository) ListReceipts(ctx context.Context, userID string, limit int, cursorTime time.Time, cursorID string) ([]Receipt, error) {
	q := r.db.WithContext(ctx).Model(&receiptRow{}).Where("user_id = ?", userID)
	if !cursorTime.IsZero() {
		q = q.Where("(issued_at, id) < (?, ?)", cursorTime, cursorID)
	}
	var rows []receiptRow
	if err := q.Order("issued_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Receipt, 0, len(rows))
	for _, row := range rows {
		receipt, err := r.hydrateReceipt(ctx, nil, row)
		if err != nil {
			return nil, err
		}
		out = append(out, receipt)
	}
	return out, nil
}

func (r *Repository) VoidReceipt(ctx context.Context, tx *gorm.DB, id, reason string, at time.Time) error {
	res := r.use(tx).WithContext(ctx).Model(&receiptRow{}).
		Where("id = ? AND status = ?", id, StatusIssued).
		Updates(map[string]any{"status": StatusVoid, "void_reason": reason})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	_ = at
	return nil
}

func (r *Repository) ProjectByID(ctx context.Context, tx *gorm.DB, id string) (Project, error) {
	var row projectRow
	err := r.use(tx).WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Project{}, errNotFound
	}
	if err != nil {
		return Project{}, err
	}
	return projectFromRow(row), nil
}

func (r *Repository) ListProjects(ctx context.Context, activeOnly bool) ([]Project, error) {
	q := r.db.WithContext(ctx).Model(&projectRow{}).Order("created_at DESC")
	if activeOnly {
		q = q.Where("status = ?", ProjectActive)
	}
	var rows []projectRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(rows))
	for _, row := range rows {
		p := projectFromRow(row)
		updates, err := r.ListProjectUpdates(ctx, p.ID, 5)
		if err != nil {
			return nil, err
		}
		p.Updates = updates
		out = append(out, p)
	}
	return out, nil
}

func (r *Repository) InsertProject(ctx context.Context, tx *gorm.DB, p Project) error {
	row := projectRow{
		ID: p.ID, Name: p.Name, Description: p.Description, PartnerOrg: p.PartnerOrg,
		Region: p.Region, Status: p.Status, ImageURL: p.ImageURL, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	return r.use(tx).WithContext(ctx).Create(&row).Error
}

func (r *Repository) UpdateProject(ctx context.Context, tx *gorm.DB, p Project) error {
	res := r.use(tx).WithContext(ctx).Model(&projectRow{}).Where("id = ?", p.ID).Updates(map[string]any{
		"name": p.Name, "description": p.Description, "partner_org": p.PartnerOrg,
		"region": p.Region, "status": p.Status, "image_url": p.ImageURL, "updated_at": p.UpdatedAt,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) DeleteProject(ctx context.Context, tx *gorm.DB, id string) error {
	res := r.use(tx).WithContext(ctx).Where("id = ?", id).Delete(&projectRow{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) InsertProjectUpdate(ctx context.Context, tx *gorm.DB, u ProjectUpdate) error {
	row := projectUpdateRow{
		ID: u.ID, ProjectID: u.ProjectID, Title: u.Title, Body: u.Body, ImageURL: u.ImageURL,
		PublishedAt: u.PublishedAt, CreatedAt: u.CreatedAt,
	}
	return r.use(tx).WithContext(ctx).Create(&row).Error
}

func (r *Repository) ListProjectUpdates(ctx context.Context, projectID string, limit int) ([]ProjectUpdate, error) {
	if limit <= 0 {
		limit = 20
	}
	var rows []projectUpdateRow
	if err := r.db.WithContext(ctx).Where("project_id = ?", projectID).
		Order("published_at DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ProjectUpdate, 0, len(rows))
	for _, row := range rows {
		out = append(out, ProjectUpdate{
			ID: row.ID, ProjectID: row.ProjectID, Title: row.Title, Body: row.Body, ImageURL: row.ImageURL,
			PublishedAt: row.PublishedAt, CreatedAt: row.CreatedAt,
		})
	}
	return out, nil
}

func (r *Repository) DonationByIdempotency(ctx context.Context, key string) (Donation, error) {
	var row donationRow
	err := r.db.WithContext(ctx).Where("idempotency_key = ?", key).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Donation{}, errNotFound
	}
	if err != nil {
		return Donation{}, err
	}
	return donationFromRow(row), nil
}

func (r *Repository) InsertDonation(ctx context.Context, tx *gorm.DB, d Donation) error {
	payout := d.PayoutStatus
	if payout == "" {
		payout = PayoutPending
	}
	row := donationRow{
		ID: d.ID, UserID: d.UserID, ProjectID: d.ProjectID, AmountMinor: d.AmountMinor,
		Currency: d.Currency, IsRoundup: d.IsRoundup, Status: d.Status, PayoutStatus: payout,
		IdempotencyKey: d.IdempotencyKey, LedgerGroupID: d.LedgerGroupID, CreatedAt: d.CreatedAt,
	}
	return r.use(tx).WithContext(ctx).Create(&row).Error
}

func (r *Repository) SetDonationPayoutStatus(ctx context.Context, tx *gorm.DB, id, status string) error {
	res := r.use(tx).WithContext(ctx).Model(&donationRow{}).Where("id = ?", id).Update("payout_status", status)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) DonationByID(ctx context.Context, tx *gorm.DB, id string) (Donation, error) {
	var row donationRow
	err := r.use(tx).WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Donation{}, errNotFound
	}
	if err != nil {
		return Donation{}, err
	}
	return donationFromRow(row), nil
}

func (r *Repository) ListDonationsReport(ctx context.Context, projectID string, from, to time.Time) ([]Donation, error) {
	q := r.db.WithContext(ctx).Model(&donationRow{}).Where("status = ?", DonationCompleted)
	if projectID != "" {
		q = q.Where("project_id = ?", projectID)
	}
	if !from.IsZero() {
		q = q.Where("created_at >= ?", from)
	}
	if !to.IsZero() {
		q = q.Where("created_at < ?", to)
	}
	var rows []donationRow
	if err := q.Order("created_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Donation, 0, len(rows))
	for _, row := range rows {
		out = append(out, donationFromRow(row))
	}
	return out, nil
}

func (r *Repository) InsertShare(ctx context.Context, tx *gorm.DB, s ShareLink) error {
	row := shareRow{
		ID: s.ID, UserID: s.UserID, Token: s.Token, Scope: s.Scope,
		ExpiresAt: s.ExpiresAt, RevokedAt: s.RevokedAt, CreatedAt: s.CreatedAt,
	}
	return r.use(tx).WithContext(ctx).Create(&row).Error
}

func (r *Repository) ShareByID(ctx context.Context, id string) (ShareLink, error) {
	var row shareRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ShareLink{}, errNotFound
	}
	if err != nil {
		return ShareLink{}, err
	}
	return shareFromRow(row), nil
}

func (r *Repository) ShareByToken(ctx context.Context, token string) (ShareLink, error) {
	var row shareRow
	err := r.db.WithContext(ctx).Where("token = ?", token).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ShareLink{}, errNotFound
	}
	if err != nil {
		return ShareLink{}, err
	}
	return shareFromRow(row), nil
}

func (r *Repository) RevokeShare(ctx context.Context, tx *gorm.DB, id, userID string, at time.Time) error {
	res := r.use(tx).WithContext(ctx).Model(&shareRow{}).
		Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, userID).
		Update("revoked_at", at)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

type summaryAgg struct {
	Category      string
	RecipientType string
	AmountMinor   int64
	Currency      string
}

func (r *Repository) SummaryLines(ctx context.Context, userID string, from, to time.Time) ([]summaryAgg, error) {
	q := r.db.WithContext(ctx).Table("receipt_lines").
		Select("receipt_lines.category, receipt_lines.recipient_type, receipt_lines.amount_minor, receipt_lines.currency").
		Joins("JOIN receipts ON receipts.id = receipt_lines.receipt_id").
		Where("receipts.user_id = ? AND receipts.status = ?", userID, StatusIssued)
	if !from.IsZero() {
		q = q.Where("receipts.issued_at >= ?", from)
	}
	if !to.IsZero() {
		q = q.Where("receipts.issued_at < ?", to)
	}
	var rows []summaryAgg
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *Repository) DistinctIndividuals(ctx context.Context, userID string, from, to time.Time) (int, error) {
	q := r.db.WithContext(ctx).Table("receipt_lines").
		Select("COUNT(DISTINCT receipt_lines.recipient_ref)").
		Joins("JOIN receipts ON receipts.id = receipt_lines.receipt_id").
		Where("receipts.user_id = ? AND receipts.status = ? AND receipt_lines.recipient_type = ? AND receipt_lines.recipient_ref <> ''",
			userID, StatusIssued, RecipientIndividual)
	if !from.IsZero() {
		q = q.Where("receipts.issued_at >= ?", from)
	}
	if !to.IsZero() {
		q = q.Where("receipts.issued_at < ?", to)
	}
	var n int64
	if err := q.Scan(&n).Error; err != nil {
		return 0, err
	}
	return int(n), nil
}

func (r *Repository) DonatedProjectNames(ctx context.Context, userID string, from, to time.Time) ([]string, error) {
	q := r.db.WithContext(ctx).Table("donations").
		Select("DISTINCT impact_projects.name").
		Joins("JOIN impact_projects ON impact_projects.id = donations.project_id").
		Joins("JOIN receipts ON receipts.source_type = ? AND receipts.source_id = donations.id AND receipts.status = ?", SourceDonation, StatusIssued).
		Where("donations.user_id = ? AND donations.status = ?", userID, DonationCompleted)
	if !from.IsZero() {
		q = q.Where("donations.created_at >= ?", from)
	}
	if !to.IsZero() {
		q = q.Where("donations.created_at < ?", to)
	}
	var names []string
	if err := q.Order("impact_projects.name ASC").Pluck("impact_projects.name", &names).Error; err != nil {
		return nil, err
	}
	return names, nil
}

func (r *Repository) use(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return r.db
}

func projectFromRow(row projectRow) Project {
	return Project{
		ID: row.ID, Name: row.Name, Description: row.Description, PartnerOrg: row.PartnerOrg,
		Region: row.Region, Status: row.Status, ImageURL: row.ImageURL,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func donationFromRow(row donationRow) Donation {
	payout := row.PayoutStatus
	if payout == "" {
		payout = PayoutPending
	}
	return Donation{
		ID: row.ID, UserID: row.UserID, ProjectID: row.ProjectID, AmountMinor: row.AmountMinor,
		Currency: row.Currency, IsRoundup: row.IsRoundup, Status: row.Status, PayoutStatus: payout,
		IdempotencyKey: row.IdempotencyKey, LedgerGroupID: row.LedgerGroupID, CreatedAt: row.CreatedAt,
	}
}

func shareFromRow(row shareRow) ShareLink {
	return ShareLink{
		ID: row.ID, UserID: row.UserID, Token: row.Token, Scope: row.Scope,
		ExpiresAt: row.ExpiresAt, RevokedAt: row.RevokedAt, CreatedAt: row.CreatedAt,
	}
}
