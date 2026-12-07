// Package seed loads local demo accounts, trips, tours, and events.
package seed

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"virungapay-be/internal/auth"
)

const demoPassword = "password1"

// Result summarizes what was ensured.
type Result struct {
	Guides       []Account
	TouristEmail string
	OperatorEmail string
	Trips        int
	Experiences  int
	Slots        int
}

// Account is a seeded login the CLI can print.
type Account struct {
	Email string
	Name  string
	Role  string
}

// Demo ensures local demo operators, guides (password login), a tourist,
// paid itineraries ("trips"), published guide tours, and sample events with slots.
// Safe to re-run: existing emails are left in place.
func Demo(ctx context.Context, db *gorm.DB) (Result, error) {
	out := Result{}
	hash, err := bcrypt.GenerateFromPassword([]byte(demoPassword), bcrypt.DefaultCost)
	if err != nil {
		return out, err
	}
	passHash := string(hash)
	now := time.Now().UTC()

	ownerID, err := ensureUser(ctx, db, userSpec{
		Email: "operator@virungapay.demo", First: "Ada", Last: "Operator",
		Role: auth.RoleOperatorOwner, Hash: passHash, KYC: "none", At: now,
	})
	if err != nil {
		return out, err
	}
	out.OperatorEmail = "operator@virungapay.demo"

	orgID, err := ensureOrganisation(ctx, db, ownerID, "Virunga Trails Ltd", "UG", now)
	if err != nil {
		return out, err
	}

	guideSpecs := []struct {
		Email, First, Last, Phone string
	}{
		{"guide@virungapay.demo", "Peter", "Guide", "+256700000001"},
		{"guide2@virungapay.demo", "Grace", "Namukasa", "+256700000002"},
	}
	guideIDs := make([]string, 0, len(guideSpecs))
	for _, g := range guideSpecs {
		id, err := ensureUser(ctx, db, userSpec{
			Email: g.Email, First: g.First, Last: g.Last, Phone: g.Phone,
			Role: auth.RoleGuide, Hash: passHash, KYC: "none", At: now,
		})
		if err != nil {
			return out, err
		}
		if err := ensureMember(ctx, db, orgID, id, auth.RoleGuide, now); err != nil {
			return out, err
		}
		if err := ensurePersonalWallet(ctx, db, id, g.First+" "+g.Last, now); err != nil {
			return out, err
		}
		guideIDs = append(guideIDs, id)
		out.Guides = append(out.Guides, Account{Email: g.Email, Name: g.First + " " + g.Last, Role: "guide"})
	}

	touristID, err := ensureUser(ctx, db, userSpec{
		Email: "tourist@virungapay.demo", First: "Amina", Last: "Nalwoga",
		Role: auth.RoleTourist, Hash: passHash, KYC: "verified", At: now,
	})
	if err != nil {
		return out, err
	}
	out.TouristEmail = "tourist@virungapay.demo"
	if err := ensureVirungaPass(ctx, db, touristID, "500000.00", now); err != nil {
		return out, err
	}

	trips, err := ensureTrips(ctx, db, orgID, touristID, now)
	if err != nil {
		return out, err
	}
	out.Trips = trips

	exps, slots, err := ensureGuideExperiences(ctx, db, guideIDs, now)
	if err != nil {
		return out, err
	}
	out.Experiences = exps
	out.Slots = slots

	evExps, evSlots, err := ensureSampleEvents(ctx, db, orgID, guideIDs, now)
	if err != nil {
		return out, err
	}
	out.Experiences += evExps
	out.Slots += evSlots
	return out, nil
}

type userSpec struct {
	Email, First, Last, Phone, Role, Hash, KYC string
	At                                        time.Time
}

func ensureUser(ctx context.Context, db *gorm.DB, spec userSpec) (string, error) {
	var id string
	err := db.WithContext(ctx).Raw(`SELECT id::text FROM users WHERE lower(email) = lower(?)`, spec.Email).Scan(&id).Error
	if err != nil {
		return "", err
	}
	phone := strings.TrimSpace(spec.Phone)
	if id == "" && phone != "" {
		// Demo phones are fixed; reuse the account if the email was changed locally.
		_ = db.WithContext(ctx).Raw(`SELECT id::text FROM users WHERE phone = ?`, phone).Scan(&id).Error
	}
	if id != "" {
		// Keep password in sync for demo accounts so "password1" always works.
		_ = db.WithContext(ctx).Exec(`
UPDATE users SET password_hash = ?, status = 'active', email = lower(?), role = ?,
  first_name = ?, last_name = ?,
  phone = COALESCE(NULLIF(?, ''), phone),
  email_verified_at = COALESCE(email_verified_at, ?),
  kyc_status = CASE WHEN ? = 'tourist' THEN 'verified'::kyc_status ELSE kyc_status END,
  updated_at = ?
WHERE id = ?`,
			spec.Hash, spec.Email, spec.Role, spec.First, spec.Last, phone, spec.At, spec.Role, spec.At, id,
		).Error
		return id, nil
	}
	id = uuid.NewString()
	var phoneArg interface{}
	if phone != "" {
		phoneArg = phone
	}
	err = db.WithContext(ctx).Exec(`
INSERT INTO users (id, role, first_name, last_name, email, phone, password_hash, status, kyc_status, email_verified_at, created_at, updated_at)
VALUES (?, ?, ?, ?, lower(?), ?, ?, 'active', ?::kyc_status, ?, ?, ?)`,
		id, spec.Role, spec.First, spec.Last, spec.Email, phoneArg, spec.Hash, spec.KYC, spec.At, spec.At, spec.At,
	).Error
	return id, err
}

func ensureOrganisation(ctx context.Context, db *gorm.DB, ownerID, name, country string, at time.Time) (string, error) {
	var orgID string
	err := db.WithContext(ctx).Raw(`
SELECT organisation_id::text FROM organisation_members WHERE user_id = ? AND member_role = 'operator_owner'`, ownerID).Scan(&orgID).Error
	if err != nil {
		return "", err
	}
	if orgID != "" {
		_ = db.WithContext(ctx).Exec(`UPDATE organisations SET status = 'approved', updated_at = ? WHERE id = ?`, at, orgID).Error
		return orgID, nil
	}
	orgID = uuid.NewString()
	err = db.WithContext(ctx).Exec(`
INSERT INTO organisations (id, type, name, country, status, created_at, updated_at)
VALUES (?, 'operator', ?, ?, 'approved', ?, ?)`, orgID, name, country, at, at).Error
	if err != nil {
		return "", err
	}
	err = db.WithContext(ctx).Exec(`
INSERT INTO organisation_members (organisation_id, user_id, member_role, created_at)
VALUES (?, ?, 'operator_owner', ?)`, orgID, ownerID, at).Error
	return orgID, err
}

func ensureMember(ctx context.Context, db *gorm.DB, orgID, userID, role string, at time.Time) error {
	var existing string
	_ = db.WithContext(ctx).Raw(`SELECT user_id::text FROM organisation_members WHERE user_id = ?`, userID).Scan(&existing).Error
	if existing != "" {
		return nil
	}
	return db.WithContext(ctx).Exec(`
INSERT INTO organisation_members (organisation_id, user_id, member_role, created_at)
VALUES (?, ?, ?, ?)`, orgID, userID, role, at).Error
}

func ensurePersonalWallet(ctx context.Context, db *gorm.DB, userID, name string, at time.Time) error {
	var id string
	_ = db.WithContext(ctx).Raw(`
SELECT id::text FROM wallets WHERE user_id = ? AND kind = 'personal' AND currency = 'UGX'`, userID).Scan(&id).Error
	if id != "" {
		return nil
	}
	username := "guide_" + strings.ReplaceAll(userID[:8], "-", "") + "_ugx"
	return db.WithContext(ctx).Exec(`
INSERT INTO wallets (id, user_id, kind, name, username, currency, balance, is_default, created_at, updated_at)
VALUES (?, ?, 'personal', ?, ?, 'UGX', 0, true, ?, ?)`,
		uuid.NewString(), userID, strings.TrimSpace(name), username, at, at,
	).Error
}

func ensureVirungaPass(ctx context.Context, db *gorm.DB, userID, balance string, at time.Time) error {
	var id string
	_ = db.WithContext(ctx).Raw(`
SELECT id::text FROM wallets WHERE user_id = ? AND kind = 'virungapass' AND currency = 'UGX'`, userID).Scan(&id).Error
	if id != "" {
		return db.WithContext(ctx).Exec(`UPDATE wallets SET balance = ?::numeric, updated_at = ? WHERE id = ?`, balance, at, id).Error
	}
	username := "pass_" + strings.ReplaceAll(userID[:8], "-", "") + "_ugx"
	return db.WithContext(ctx).Exec(`
INSERT INTO wallets (id, user_id, kind, name, username, currency, balance, is_default, created_at, updated_at)
VALUES (?, ?, 'virungapass', 'VirungaPass Wallet', ?, 'UGX', ?::numeric, true, ?, ?)`,
		uuid.NewString(), userID, username, balance, at, at,
	).Error
}

func ensureTrips(ctx context.Context, db *gorm.DB, orgID, touristID string, at time.Time) (int, error) {
	type trip struct {
		Title, Summary, Starts, Ends, Amount string
		Days                                 [][2]string
	}
	trips := []trip{
		{
			Title: "Bwindi gorilla trek", Summary: "Two days in Bwindi with a local guide.",
			Starts: at.AddDate(0, 0, 14).Format("2006-01-02"), Ends: at.AddDate(0, 0, 16).Format("2006-01-02"),
			Amount: "1850.00",
			Days: [][2]string{
				{"Arrival in Buhoma", "Lodge check-in and briefing with your guide."},
				{"Gorilla trek", "Park walk with a Uganda Wildlife Authority ranger and your VirungaPay guide."},
			},
		},
		{
			Title: "Queen Elizabeth safari", Summary: "Game drives and a boat on the Kazinga Channel.",
			Starts: at.AddDate(0, 0, 21).Format("2006-01-02"), Ends: at.AddDate(0, 0, 24).Format("2006-01-02"),
			Amount: "2400.00",
			Days: [][2]string{
				{"Transfer to Mweya", "Scenic drive and evening game drive."},
				{"Kazinga Channel", "Boat cruise and crater lakes."},
				{"Return", "Morning game drive and transfer out."},
			},
		},
	}
	ensured := 0
	for i, t := range trips {
		invoice := fmt.Sprintf("SEED-TRIP-%d", i+1)
		var existing string
		_ = db.WithContext(ctx).Raw(`
SELECT id::text FROM itineraries WHERE organisation_id = ? AND invoice_number = ?`, orgID, invoice).Scan(&existing).Error
		if existing != "" {
			_ = db.WithContext(ctx).Exec(`
UPDATE itineraries SET tourist_user_id = ?, status = 'paid', updated_at = ? WHERE id = ?`, touristID, at, existing).Error
			ensured++
			continue
		}
		id := uuid.NewString()
		paidAt := at
		err := db.WithContext(ctx).Exec(`
INSERT INTO itineraries (
  id, organisation_id, customer_name, customer_email, starts_on, ends_on, party_size,
  title, summary, currency, amount_due, invoice_number, status, sent_at, paid_at,
  tourist_user_id, created_at, updated_at
) VALUES (
  ?, ?, 'Amina Nalwoga', 'tourist@virungapay.demo', ?::date, ?::date, 2,
  ?, ?, 'USD', ?::numeric, ?, 'paid', ?, ?, ?, ?, ?
)`, id, orgID, t.Starts, t.Ends, t.Title, t.Summary, t.Amount, invoice, paidAt, paidAt, touristID, at, at).Error
		if err != nil {
			return ensured, err
		}
		for d, day := range t.Days {
			if err := db.WithContext(ctx).Exec(`
INSERT INTO itinerary_days (id, itinerary_id, day_number, title, body)
VALUES (?, ?, ?, ?, ?)`, uuid.NewString(), id, d+1, day[0], day[1]).Error; err != nil {
				return ensured, err
			}
		}
		_ = db.WithContext(ctx).Exec(`
INSERT INTO itinerary_items (id, itinerary_id, kind, body, position) VALUES
 (?, ?, 'inclusion', 'Park fees', 1),
 (?, ?, 'inclusion', 'Local guide', 2),
 (?, ?, 'exclusion', 'International flights', 1)`,
			uuid.NewString(), id, uuid.NewString(), id, uuid.NewString(), id).Error
		ensured++
	}
	return ensured, nil
}

func ensureGuideExperiences(ctx context.Context, db *gorm.DB, guideIDs []string, at time.Time) (experiences, slots int, err error) {
	if len(guideIDs) == 0 {
		return 0, 0, nil
	}
	type listing struct {
		Slug, Title, Summary, Region, Category string
		Price                                  int64
		GuideIdx                               int
	}
	listings := []listing{
		{
			Slug: "seed-village-coffee-walk", Title: "Village coffee walk", Summary: "Morning with Fort Portal growers.",
			Region: "Fort Portal", Category: "culture", Price: 150000, GuideIdx: 0,
		},
		{
			Slug: "seed-crater-lake-hike", Title: "Crater lake hike", Summary: "Half-day hike to a crater lake with a picnic.",
			Region: "Fort Portal", Category: "nature", Price: 120000, GuideIdx: 0,
		},
		{
			Slug: "seed-kampala-street-food", Title: "Kampala street food evening", Summary: "Taste the city with a local guide.",
			Region: "Kampala", Category: "food", Price: 80000, GuideIdx: min(1, len(guideIDs)-1),
		},
	}
	for _, L := range listings {
		guideID := guideIDs[L.GuideIdx]
		var expID string
		_ = db.WithContext(ctx).Raw(`SELECT id::text FROM experiences WHERE slug = ?`, L.Slug).Scan(&expID).Error
		if expID == "" {
			expID = uuid.NewString()
			err = db.WithContext(ctx).Exec(`
INSERT INTO experiences (
  id, guide_user_id, kind, schedule_type, title, slug, summary, description, region, category,
  duration_minutes, price_minor, price_currency, max_party_size, includes,
  cancellation_policy, status, commission_bps, media, created_at, updated_at
) VALUES (
  ?, ?, 'tour', 'slot_based', ?, ?, ?, ?, ?, ?,
  180, ?, 'UGX', 6, '["Local guide","Water"]'::jsonb,
  'moderate', 'published', 1000, '[]'::jsonb, ?, ?
)`, expID, guideID, L.Title, L.Slug, L.Summary, L.Summary, L.Region, L.Category, L.Price, at, at).Error
			if err != nil {
				return experiences, slots, err
			}
			experiences++
		} else {
			_ = db.WithContext(ctx).Exec(`
UPDATE experiences SET status = 'published', commission_bps = GREATEST(commission_bps, 1000),
  guide_user_id = ?, price_currency = 'UGX', kind = 'tour', schedule_type = 'slot_based', updated_at = ?
WHERE id = ?`, guideID, at, expID).Error
		}
		// Three future morning slots.
		for d := 3; d <= 9; d += 3 {
			starts := time.Date(at.Year(), at.Month(), at.Day(), 9, 0, 0, 0, time.UTC).AddDate(0, 0, d)
			var slotID string
			_ = db.WithContext(ctx).Raw(`
SELECT id::text FROM experience_slots WHERE experience_id = ? AND starts_at = ?`, expID, starts).Scan(&slotID).Error
			if slotID != "" {
				continue
			}
			err = db.WithContext(ctx).Exec(`
INSERT INTO experience_slots (id, experience_id, starts_at, capacity, booked_count, created_at)
VALUES (?, ?, ?, 6, 0, ?)`, uuid.NewString(), expID, starts, at).Error
			if err != nil {
				return experiences, slots, err
			}
			slots++
		}
	}
	return experiences, slots, nil
}

func ensureSampleEvents(ctx context.Context, db *gorm.DB, orgID string, guideIDs []string, at time.Time) (experiences, slots int, err error) {
	type eventSpec struct {
		Slug, Title, Summary, Region, Category, Schedule string
		Price                                          int64
		AnnualMonth, AnnualDay                         int
		Owner                                          string // "org" or "guide"
		GuideIdx                                       int
		StartsOffsetDays                               int // for one_time / first annual occurrence hour fixed 10:00 UTC
		Capacity                                       int
	}
	events := []eventSpec{
		{
			Slug: "seed-kigezi-cultural-night", Title: "Kigezi cultural night",
			Summary: "One evening of dance, food, and storytelling with local performers.",
			Region: "Kabale", Category: "culture", Schedule: "one_time", Price: 95000,
			Owner: "org", StartsOffsetDays: 14, Capacity: 80,
		},
		{
			Slug: "seed-bwindi-gorilla-naming", Title: "Bwindi gorilla naming ceremony",
			Summary: "Annual community ceremony celebrating newborn gorillas — tickets support park communities.",
			Region: "Bwindi", Category: "conservation", Schedule: "annual", Price: 250000,
			AnnualMonth: 9, AnnualDay: 12, Owner: "org", StartsOffsetDays: 0, Capacity: 120,
		},
		{
			Slug: "seed-queen-elizabeth-wildlife-fair", Title: "Queen Elizabeth wildlife fair",
			Summary: "A one-day fair with ranger talks, craft stalls, and family activities.",
			Region: "Kasese", Category: "nature", Schedule: "one_time", Price: 45000,
			Owner: "org", StartsOffsetDays: 28, Capacity: 200,
		},
		{
			Slug: "seed-fort-portal-harvest-festival", Title: "Fort Portal harvest festival",
			Summary: "Guide-hosted annual harvest celebration with farm visits and a shared meal.",
			Region: "Fort Portal", Category: "food", Schedule: "annual", Price: 110000,
			AnnualMonth: 6, AnnualDay: 21, Owner: "guide", GuideIdx: 0, Capacity: 40,
		},
	}

	for _, ev := range events {
		var expID string
		_ = db.WithContext(ctx).Raw(`SELECT id::text FROM experiences WHERE slug = ?`, ev.Slug).Scan(&expID).Error

		var startsAt time.Time
		switch ev.Schedule {
		case "annual":
			month, day := ev.AnnualMonth, ev.AnnualDay
			if month < 1 {
				month = 1
			}
			if day < 1 {
				day = 1
			}
			year := at.Year()
			startsAt = time.Date(year, time.Month(month), day, 10, 0, 0, 0, time.UTC)
			if !startsAt.After(at) {
				startsAt = time.Date(year+1, time.Month(month), day, 10, 0, 0, 0, time.UTC)
			}
		default:
			startsAt = time.Date(at.Year(), at.Month(), at.Day(), 10, 0, 0, 0, time.UTC).
				AddDate(0, 0, max(1, ev.StartsOffsetDays))
		}
		capacity := ev.Capacity
		if capacity <= 0 {
			capacity = 50
		}

		if expID == "" {
			expID = uuid.NewString()
			desc := ev.Summary + " Book ahead — limited capacity."
			if ev.Owner == "org" {
				err = db.WithContext(ctx).Exec(`
INSERT INTO experiences (
  id, organisation_id, kind, schedule_type, annual_month, annual_day,
  title, slug, summary, description, region, category,
  duration_minutes, price_minor, price_currency, max_party_size, includes,
  cancellation_policy, status, commission_bps, media, created_at, updated_at
) VALUES (
  ?, ?, 'event', ?, NULLIF(?, 0), NULLIF(?, 0),
  ?, ?, ?, ?, ?, ?,
  240, ?, 'UGX', ?, ?::jsonb,
  'moderate', 'published', 1000, '[]'::jsonb, ?, ?
)`,
					expID, orgID, ev.Schedule, ev.AnnualMonth, ev.AnnualDay,
					ev.Title, ev.Slug, ev.Summary, desc, ev.Region, ev.Category,
					ev.Price, capacity, `["Entry","Local hosts"]`, at, at,
				).Error
			} else {
				guideID := guideIDs[0]
				if ev.GuideIdx >= 0 && ev.GuideIdx < len(guideIDs) {
					guideID = guideIDs[ev.GuideIdx]
				}
				err = db.WithContext(ctx).Exec(`
INSERT INTO experiences (
  id, guide_user_id, kind, schedule_type, annual_month, annual_day,
  title, slug, summary, description, region, category,
  duration_minutes, price_minor, price_currency, max_party_size, includes,
  cancellation_policy, status, commission_bps, media, created_at, updated_at
) VALUES (
  ?, ?, 'event', ?, NULLIF(?, 0), NULLIF(?, 0),
  ?, ?, ?, ?, ?, ?,
  240, ?, 'UGX', ?, ?::jsonb,
  'moderate', 'published', 1000, '[]'::jsonb, ?, ?
)`,
					expID, guideID, ev.Schedule, ev.AnnualMonth, ev.AnnualDay,
					ev.Title, ev.Slug, ev.Summary, desc, ev.Region, ev.Category,
					ev.Price, capacity, `["Entry","Local guide"]`, at, at,
				).Error
			}
			if err != nil {
				return experiences, slots, err
			}
			experiences++
		} else {
			_ = db.WithContext(ctx).Exec(`
UPDATE experiences SET status = 'published', commission_bps = GREATEST(commission_bps, 1000),
  kind = 'event', schedule_type = ?,
  annual_month = NULLIF(?, 0), annual_day = NULLIF(?, 0),
  price_currency = 'UGX', updated_at = ?
WHERE id = ?`, ev.Schedule, ev.AnnualMonth, ev.AnnualDay, at, expID).Error
			if ev.Owner == "org" && orgID != "" {
				_ = db.WithContext(ctx).Exec(`
UPDATE experiences SET organisation_id = ?, guide_user_id = NULL, supplier_id = NULL, updated_at = ?
WHERE id = ?`, orgID, at, expID).Error
			}
		}

		occurrenceTimes := []time.Time{startsAt}
		if ev.Schedule == "annual" {
			// Seed the following two years as well.
			for y := 1; y <= 2; y++ {
				occurrenceTimes = append(occurrenceTimes, startsAt.AddDate(y, 0, 0))
			}
		}
		for _, starts := range occurrenceTimes {
			var slotID string
			_ = db.WithContext(ctx).Raw(`
SELECT id::text FROM experience_slots WHERE experience_id = ? AND starts_at = ?`, expID, starts).Scan(&slotID).Error
			if slotID != "" {
				continue
			}
			err = db.WithContext(ctx).Exec(`
INSERT INTO experience_slots (id, experience_id, starts_at, capacity, booked_count, created_at)
VALUES (?, ?, ?, ?, 0, ?)`, uuid.NewString(), expID, starts, capacity, at).Error
			if err != nil {
				return experiences, slots, err
			}
			slots++
		}
	}
	return experiences, slots, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
