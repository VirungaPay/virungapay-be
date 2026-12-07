package experiences

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errNotFound = errors.New("not found")

// Repository is Postgres access for curated experiences.
type Repository struct {
	db *gorm.DB
}

// NewRepository builds the store.
func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// DB exposes the underlying handle (tests / locking helpers).
func (r *Repository) DB() *gorm.DB { return r.db }

type supplierRow struct {
	ID             string
	Name           string
	LicenceNumber  string `gorm:"column:licence_number"`
	ContactName    string
	ContactEmail   string
	PayoutCurrency string
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (supplierRow) TableName() string { return "experience_suppliers" }

type experienceRow struct {
	ID                 string
	SupplierID         sql.NullString
	GuideUserID        sql.NullString `gorm:"column:guide_user_id"`
	OrganisationID     sql.NullString `gorm:"column:organisation_id"`
	Kind               string
	ScheduleType       string         `gorm:"column:schedule_type"`
	AnnualMonth        sql.NullInt64  `gorm:"column:annual_month"`
	AnnualDay          sql.NullInt64  `gorm:"column:annual_day"`
	Title              string
	Slug               string
	Summary            string
	Description        string
	Region             string
	Category           string
	DurationMinutes    int
	PriceMinor         int64
	PriceCurrency      string
	MaxPartySize       int
	Includes           []byte
	CancellationPolicy string
	Status             string
	CommissionBps      int
	Media              []byte
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (experienceRow) TableName() string { return "experiences" }

type slotRow struct {
	ID           string
	ExperienceID string
	StartsAt     time.Time
	Capacity     int
	BookedCount  int
	CreatedAt    time.Time
}

func (slotRow) TableName() string { return "experience_slots" }

type bookingRow struct {
	ID                   string
	UserID               string
	ExperienceID         string
	SlotID               string
	PartySize            int
	Status               string
	Reference            string
	PriceTotalMinor      int64
	PriceCurrency        string
	ChargedMinor         int64
	ChargedCurrency      string
	FXRate               string `gorm:"column:fx_rate"`
	FXRateSource         string `gorm:"column:fx_rate_source"`
	FXLockedAt           sql.NullTime
	CommissionMinor      int64
	SupplierPayableMinor int64
	HoldGroupID          string
	CaptureGroupID       string
	RefundGroupID        string
	RefundedMinor        int64
	IdempotencyKey       string
	FXRiskBearer         string `gorm:"column:fx_risk_bearer"`
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

func (bookingRow) TableName() string { return "experience_bookings" }

type payableRow struct {
	ID          string
	BookingID   string
	SupplierID  sql.NullString
	PayeeUserID sql.NullString `gorm:"column:payee_user_id"`
	AmountMinor int64
	Currency    string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (payableRow) TableName() string { return "supplier_payables" }

func supplierFromRow(row supplierRow) Supplier {
	return Supplier{
		ID: row.ID, Name: row.Name, LicenceNumber: row.LicenceNumber,
		ContactName: row.ContactName, ContactEmail: row.ContactEmail,
		PayoutCurrency: row.PayoutCurrency, Status: row.Status,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func decodeJSONArray(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func encodeJSONArray(items []string) []byte {
	if items == nil {
		items = []string{}
	}
	b, _ := json.Marshal(items)
	return b
}

func experienceFromRow(row experienceRow) Experience {
	kind := row.Kind
	if kind == "" {
		kind = KindTour
	}
	schedule := row.ScheduleType
	if schedule == "" {
		schedule = ScheduleSlotBased
	}
	e := Experience{
		ID: row.ID, Title: row.Title, Slug: row.Slug,
		Kind: kind, ScheduleType: schedule,
		Summary: row.Summary, Description: row.Description, Region: row.Region,
		Category: row.Category, DurationMinutes: row.DurationMinutes,
		PriceMinor: row.PriceMinor, PriceCurrency: row.PriceCurrency,
		MaxPartySize: row.MaxPartySize, Includes: decodeJSONArray(row.Includes),
		CancellationPolicy: row.CancellationPolicy, Status: row.Status,
		CommissionBps: row.CommissionBps, Media: decodeJSONArray(row.Media),
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.SupplierID.Valid {
		e.SupplierID = row.SupplierID.String
	}
	if row.GuideUserID.Valid {
		e.GuideUserID = row.GuideUserID.String
	}
	if row.OrganisationID.Valid {
		e.OrganisationID = row.OrganisationID.String
	}
	if row.AnnualMonth.Valid {
		m := int(row.AnnualMonth.Int64)
		e.AnnualMonth = &m
	}
	if row.AnnualDay.Valid {
		d := int(row.AnnualDay.Int64)
		e.AnnualDay = &d
	}
	return e
}

func nullInt(v *int) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*v), Valid: true}
}

func nullUUID(id string) sql.NullString {
	id = strings.TrimSpace(id)
	if id == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: id, Valid: true}
}

func slotFromRow(row slotRow) Slot {
	remaining := row.Capacity - row.BookedCount
	if remaining < 0 {
		remaining = 0
	}
	return Slot{
		ID: row.ID, ExperienceID: row.ExperienceID, StartsAt: row.StartsAt,
		Capacity: row.Capacity, BookedCount: row.BookedCount, Remaining: remaining,
		CreatedAt: row.CreatedAt,
	}
}

func bookingFromRow(row bookingRow) Booking {
	b := Booking{
		ID: row.ID, UserID: row.UserID, ExperienceID: row.ExperienceID, SlotID: row.SlotID,
		PartySize: row.PartySize, Status: row.Status, Reference: row.Reference,
		PriceTotalMinor: row.PriceTotalMinor, PriceCurrency: row.PriceCurrency,
		ChargedMinor: row.ChargedMinor, ChargedCurrency: row.ChargedCurrency,
		FXRate: row.FXRate, FXRateSource: row.FXRateSource,
		CommissionMinor: row.CommissionMinor, SupplierPayableMinor: row.SupplierPayableMinor,
		HoldGroupID: row.HoldGroupID, CaptureGroupID: row.CaptureGroupID, RefundGroupID: row.RefundGroupID,
		RefundedMinor: row.RefundedMinor, IdempotencyKey: row.IdempotencyKey,
		FXRiskBearer: row.FXRiskBearer, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.FXLockedAt.Valid {
		t := row.FXLockedAt.Time.UTC()
		b.FXLockedAt = &t
	}
	return b
}

func payableFromRow(row payableRow) Payable {
	p := Payable{
		ID: row.ID, BookingID: row.BookingID,
		AmountMinor: row.AmountMinor, Currency: row.Currency, Status: row.Status,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.SupplierID.Valid {
		p.SupplierID = row.SupplierID.String
	}
	if row.PayeeUserID.Valid {
		p.PayeeUserID = row.PayeeUserID.String
	}
	return p
}

func (r *Repository) InsertSupplier(ctx context.Context, s Supplier) error {
	row := supplierRow{
		ID: s.ID, Name: s.Name, LicenceNumber: s.LicenceNumber, ContactName: s.ContactName,
		ContactEmail: s.ContactEmail, PayoutCurrency: s.PayoutCurrency, Status: s.Status,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
	return r.db.WithContext(ctx).Create(&row).Error
}

func (r *Repository) UpdateSupplier(ctx context.Context, s Supplier) error {
	res := r.db.WithContext(ctx).Model(&supplierRow{}).Where("id = ?", s.ID).Updates(map[string]any{
		"name": s.Name, "licence_number": s.LicenceNumber, "contact_name": s.ContactName,
		"contact_email": s.ContactEmail, "payout_currency": s.PayoutCurrency,
		"status": s.Status, "updated_at": s.UpdatedAt,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) SupplierByID(ctx context.Context, id string) (Supplier, error) {
	var row supplierRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Supplier{}, errNotFound
	}
	if err != nil {
		return Supplier{}, err
	}
	return supplierFromRow(row), nil
}

func (r *Repository) ListSuppliers(ctx context.Context, status string) ([]Supplier, error) {
	q := r.db.WithContext(ctx).Model(&supplierRow{}).Order("created_at DESC")
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var rows []supplierRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Supplier, 0, len(rows))
	for _, row := range rows {
		out = append(out, supplierFromRow(row))
	}
	return out, nil
}

func (r *Repository) InsertExperience(ctx context.Context, e Experience) error {
	kind := e.Kind
	if kind == "" {
		kind = KindTour
	}
	schedule := e.ScheduleType
	if schedule == "" {
		schedule = ScheduleSlotBased
	}
	row := experienceRow{
		ID: e.ID, SupplierID: nullUUID(e.SupplierID), GuideUserID: nullUUID(e.GuideUserID),
		OrganisationID: nullUUID(e.OrganisationID), Kind: kind, ScheduleType: schedule,
		AnnualMonth: nullInt(e.AnnualMonth), AnnualDay: nullInt(e.AnnualDay),
		Title: e.Title, Slug: e.Slug, Summary: e.Summary,
		Description: e.Description, Region: e.Region, Category: e.Category,
		DurationMinutes: e.DurationMinutes, PriceMinor: e.PriceMinor, PriceCurrency: e.PriceCurrency,
		MaxPartySize: e.MaxPartySize, Includes: encodeJSONArray(e.Includes),
		CancellationPolicy: e.CancellationPolicy, Status: e.Status, CommissionBps: e.CommissionBps,
		Media: encodeJSONArray(e.Media), CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
	return r.db.WithContext(ctx).Create(&row).Error
}

func (r *Repository) UpdateExperience(ctx context.Context, e Experience) error {
	kind := e.Kind
	if kind == "" {
		kind = KindTour
	}
	schedule := e.ScheduleType
	if schedule == "" {
		schedule = ScheduleSlotBased
	}
	res := r.db.WithContext(ctx).Model(&experienceRow{}).Where("id = ?", e.ID).Updates(map[string]any{
		"supplier_id": nullUUID(e.SupplierID), "guide_user_id": nullUUID(e.GuideUserID),
		"organisation_id": nullUUID(e.OrganisationID), "kind": kind, "schedule_type": schedule,
		"annual_month": nullInt(e.AnnualMonth), "annual_day": nullInt(e.AnnualDay),
		"title": e.Title, "slug": e.Slug, "summary": e.Summary,
		"description": e.Description, "region": e.Region, "category": e.Category,
		"duration_minutes": e.DurationMinutes, "price_minor": e.PriceMinor,
		"price_currency": e.PriceCurrency, "max_party_size": e.MaxPartySize,
		"includes": encodeJSONArray(e.Includes), "cancellation_policy": e.CancellationPolicy,
		"status": e.Status, "commission_bps": e.CommissionBps, "media": encodeJSONArray(e.Media),
		"updated_at": e.UpdatedAt,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) ExperienceByID(ctx context.Context, id string) (Experience, error) {
	var row experienceRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Experience{}, errNotFound
	}
	if err != nil {
		return Experience{}, err
	}
	return experienceFromRow(row), nil
}

func (r *Repository) ExperienceBySlug(ctx context.Context, slug string) (Experience, error) {
	var row experienceRow
	err := r.db.WithContext(ctx).Where("slug = ?", slug).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Experience{}, errNotFound
	}
	if err != nil {
		return Experience{}, err
	}
	return experienceFromRow(row), nil
}

// ListExperiences filters the catalogue. publishedOnly restricts to published.
func (r *Repository) ListExperiences(ctx context.Context, f ListFilter) ([]Experience, int64, error) {
	q := r.db.WithContext(ctx).Model(&experienceRow{})
	if f.PublishedOnly {
		q = q.Where("status = ?", StatusPublished)
	} else if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Region != "" {
		q = q.Where("LOWER(region) = ?", strings.ToLower(f.Region))
	}
	if f.Category != "" {
		q = q.Where("LOWER(category) = ?", strings.ToLower(f.Category))
	}
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.MinPrice > 0 {
		q = q.Where("price_minor >= ?", f.MinPrice)
	}
	if f.MaxPrice > 0 {
		q = q.Where("price_minor <= ?", f.MaxPrice)
	}
	if f.PartySize > 0 {
		q = q.Where("max_party_size >= ?", f.PartySize)
	}
	if f.Date != nil {
		dayStart := time.Date(f.Date.Year(), f.Date.Month(), f.Date.Day(), 0, 0, 0, 0, time.UTC)
		dayEnd := dayStart.Add(24 * time.Hour)
		q = q.Where(`EXISTS (
			SELECT 1 FROM experience_slots s
			WHERE s.experience_id = experiences.id
			  AND s.starts_at >= ? AND s.starts_at < ?
			  AND s.booked_count < s.capacity
		)`, dayStart, dayEnd)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	var rows []experienceRow
	if err := q.Order("created_at DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]Experience, 0, len(rows))
	for _, row := range rows {
		out = append(out, experienceFromRow(row))
	}
	return out, total, nil
}

// ListFilter is catalogue / admin list options.
type ListFilter struct {
	Region        string
	Category      string
	Kind          string
	Date          *time.Time
	MinPrice      int64
	MaxPrice      int64
	PartySize     int
	Status        string
	PublishedOnly bool
	Page          int
	PageSize      int
}

func (r *Repository) InsertSlot(ctx context.Context, tx *gorm.DB, s Slot) error {
	if tx == nil {
		tx = r.db
	}
	row := slotRow{
		ID: s.ID, ExperienceID: s.ExperienceID, StartsAt: s.StartsAt,
		Capacity: s.Capacity, BookedCount: s.BookedCount, CreatedAt: s.CreatedAt,
	}
	return tx.WithContext(ctx).Create(&row).Error
}

func (r *Repository) SlotByID(ctx context.Context, id string) (Slot, error) {
	var row slotRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Slot{}, errNotFound
	}
	if err != nil {
		return Slot{}, err
	}
	return slotFromRow(row), nil
}

// LockSlot loads a slot row FOR UPDATE inside tx.
func (r *Repository) LockSlot(ctx context.Context, tx *gorm.DB, id string) (Slot, error) {
	var row slotRow
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Slot{}, errNotFound
	}
	if err != nil {
		return Slot{}, err
	}
	return slotFromRow(row), nil
}

func (r *Repository) IncrementBooked(ctx context.Context, tx *gorm.DB, slotID string, party int) error {
	res := tx.WithContext(ctx).Exec(`
UPDATE experience_slots
SET booked_count = booked_count + ?
WHERE id = ? AND booked_count + ? <= capacity
`, party, slotID, party)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errInsufficientCapacity
	}
	return nil
}

func (r *Repository) DecrementBooked(ctx context.Context, tx *gorm.DB, slotID string, party int) error {
	res := tx.WithContext(ctx).Exec(`
UPDATE experience_slots
SET booked_count = booked_count - ?
WHERE id = ? AND booked_count >= ?
`, party, slotID, party)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

var errInsufficientCapacity = errors.New("insufficient capacity")

func (r *Repository) NextSlots(ctx context.Context, experienceID string, after time.Time, limit int) ([]Slot, error) {
	if limit <= 0 {
		limit = 10
	}
	var rows []slotRow
	err := r.db.WithContext(ctx).
		Where("experience_id = ? AND starts_at >= ? AND booked_count < capacity", experienceID, after).
		Order("starts_at ASC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Slot, 0, len(rows))
	for _, row := range rows {
		out = append(out, slotFromRow(row))
	}
	return out, nil
}

func (r *Repository) ListSlots(ctx context.Context, experienceID string) ([]Slot, error) {
	var rows []slotRow
	err := r.db.WithContext(ctx).Where("experience_id = ?", experienceID).Order("starts_at ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Slot, 0, len(rows))
	for _, row := range rows {
		out = append(out, slotFromRow(row))
	}
	return out, nil
}

func (r *Repository) DeleteSlot(ctx context.Context, id string) error {
	res := r.db.WithContext(ctx).Where("id = ? AND booked_count = 0", id).Delete(&slotRow{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) InsertBooking(ctx context.Context, tx *gorm.DB, b Booking) error {
	row := bookingRow{
		ID: b.ID, UserID: b.UserID, ExperienceID: b.ExperienceID, SlotID: b.SlotID,
		PartySize: b.PartySize, Status: b.Status, Reference: b.Reference,
		PriceTotalMinor: b.PriceTotalMinor, PriceCurrency: b.PriceCurrency,
		ChargedMinor: b.ChargedMinor, ChargedCurrency: b.ChargedCurrency,
		FXRate: b.FXRate, FXRateSource: b.FXRateSource,
		CommissionMinor: b.CommissionMinor, SupplierPayableMinor: b.SupplierPayableMinor,
		HoldGroupID: b.HoldGroupID, CaptureGroupID: b.CaptureGroupID, RefundGroupID: b.RefundGroupID,
		RefundedMinor: b.RefundedMinor, IdempotencyKey: b.IdempotencyKey,
		FXRiskBearer: b.FXRiskBearer, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
	}
	if b.FXLockedAt != nil {
		row.FXLockedAt = sql.NullTime{Time: *b.FXLockedAt, Valid: true}
	}
	return tx.WithContext(ctx).Create(&row).Error
}

func (r *Repository) UpdateBooking(ctx context.Context, tx *gorm.DB, b Booking) error {
	if tx == nil {
		tx = r.db
	}
	res := tx.WithContext(ctx).Model(&bookingRow{}).Where("id = ?", b.ID).Updates(map[string]any{
		"status": b.Status, "commission_minor": b.CommissionMinor,
		"supplier_payable_minor": b.SupplierPayableMinor,
		"capture_group_id": b.CaptureGroupID, "refund_group_id": b.RefundGroupID,
		"refunded_minor": b.RefundedMinor, "updated_at": b.UpdatedAt,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errNotFound
	}
	return nil
}

func (r *Repository) BookingByID(ctx context.Context, id string) (Booking, error) {
	var row bookingRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Booking{}, errNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	return bookingFromRow(row), nil
}

func (r *Repository) BookingByIdempotency(ctx context.Context, key string) (Booking, error) {
	var row bookingRow
	err := r.db.WithContext(ctx).Where("idempotency_key = ?", key).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Booking{}, errNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	return bookingFromRow(row), nil
}

func (r *Repository) ListBookingsByUser(ctx context.Context, userID string) ([]Booking, error) {
	var rows []bookingRow
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("created_at DESC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Booking, 0, len(rows))
	for _, row := range rows {
		out = append(out, bookingFromRow(row))
	}
	return out, nil
}

func (r *Repository) ListBookingsAdmin(ctx context.Context, status, experienceID string) ([]Booking, error) {
	q := r.db.WithContext(ctx).Model(&bookingRow{}).Order("created_at DESC")
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if experienceID != "" {
		q = q.Where("experience_id = ?", experienceID)
	}
	var rows []bookingRow
	if err := q.Limit(500).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Booking, 0, len(rows))
	for _, row := range rows {
		b := bookingFromRow(row)
		if exp, err := r.ExperienceByID(ctx, b.ExperienceID); err == nil {
			b.Experience = &exp
		}
		if slot, err := r.SlotByID(ctx, b.SlotID); err == nil {
			b.Slot = &slot
		}
		out = append(out, b)
	}
	return out, nil
}

func (r *Repository) LockBooking(ctx context.Context, tx *gorm.DB, id string) (Booking, error) {
	var row bookingRow
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Booking{}, errNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	return bookingFromRow(row), nil
}

func (r *Repository) InsertPayable(ctx context.Context, tx *gorm.DB, p Payable) error {
	row := payableRow{
		ID: p.ID, BookingID: p.BookingID, SupplierID: nullUUID(p.SupplierID),
		PayeeUserID: nullUUID(p.PayeeUserID),
		AmountMinor: p.AmountMinor, Currency: p.Currency, Status: p.Status,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	return tx.WithContext(ctx).Create(&row).Error
}

func (r *Repository) ListExperiencesByGuide(ctx context.Context, guideUserID string) ([]Experience, error) {
	var rows []experienceRow
	err := r.db.WithContext(ctx).Where("guide_user_id = ?", guideUserID).Order("updated_at DESC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Experience, 0, len(rows))
	for _, row := range rows {
		out = append(out, experienceFromRow(row))
	}
	return out, nil
}

func (r *Repository) ListExperiencesByOrganisation(ctx context.Context, organisationID string) ([]Experience, error) {
	var rows []experienceRow
	err := r.db.WithContext(ctx).Where("organisation_id = ?", organisationID).Order("updated_at DESC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Experience, 0, len(rows))
	for _, row := range rows {
		out = append(out, experienceFromRow(row))
	}
	return out, nil
}

func (r *Repository) ListBookingsByGuide(ctx context.Context, guideUserID string) ([]Booking, error) {
	var rows []bookingRow
	err := r.db.WithContext(ctx).
		Where("experience_id IN (SELECT id FROM experiences WHERE guide_user_id = ?)", guideUserID).
		Order("created_at DESC").Limit(500).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Booking, 0, len(rows))
	for _, row := range rows {
		b := bookingFromRow(row)
		if exp, err := r.ExperienceByID(ctx, b.ExperienceID); err == nil {
			b.Experience = &exp
		}
		if slot, err := r.SlotByID(ctx, b.SlotID); err == nil {
			b.Slot = &slot
		}
		out = append(out, b)
	}
	return out, nil
}

func (r *Repository) ListPayables(ctx context.Context, supplierID, status, from, to string) ([]Payable, error) {
	args := []any{}
	sql := `
SELECT p.id, p.booking_id, COALESCE(p.supplier_id::text, '') AS supplier_id,
       COALESCE(p.payee_user_id::text, '') AS payee_user_id,
       p.amount_minor, p.currency, p.status, p.created_at, p.updated_at, b.reference
FROM supplier_payables p
JOIN experience_bookings b ON b.id = p.booking_id
WHERE 1=1`
	if supplierID != "" {
		sql += ` AND p.supplier_id = ?`
		args = append(args, supplierID)
	}
	if status != "" {
		sql += ` AND p.status = ?`
		args = append(args, status)
	}
	if from != "" {
		sql += ` AND p.created_at >= ?::timestamptz`
		args = append(args, from)
	}
	if to != "" {
		sql += ` AND p.created_at < ?::timestamptz`
		args = append(args, to)
	}
	sql += ` ORDER BY p.created_at DESC`
	type joined struct {
		ID          string
		BookingID   string
		SupplierID  string
		PayeeUserID string
		AmountMinor int64
		Currency    string
		Status      string
		CreatedAt   time.Time
		UpdatedAt   time.Time
		Reference   string
	}
	var rows []joined
	if err := r.db.WithContext(ctx).Raw(sql, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Payable, 0, len(rows))
	for _, row := range rows {
		out = append(out, Payable{
			ID: row.ID, BookingID: row.BookingID, SupplierID: row.SupplierID,
			PayeeUserID: row.PayeeUserID, AmountMinor: row.AmountMinor, Currency: row.Currency, Status: row.Status,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Reference: row.Reference,
		})
	}
	return out, nil
}

func (r *Repository) UserName(ctx context.Context, userID string) (string, error) {
	var name string
	err := r.db.WithContext(ctx).Raw(`SELECT COALESCE(name, '') FROM users WHERE id = ?`, userID).Scan(&name).Error
	return name, err
}
