package experiences_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"virungapay-be/internal/audit"
	"virungapay-be/internal/auth"
	"virungapay-be/internal/company"
	"virungapay-be/internal/config"
	"virungapay-be/internal/database"
	"virungapay-be/internal/experiences"
	"virungapay-be/internal/impact"
	"virungapay-be/internal/mail"
	"virungapay-be/internal/middleware"
)

func TestBookingConcurrencyLastSeat(t *testing.T) {
	handler, db, box, fx := startExperiencesAPI(t)
	adminToken := adminLogin(t, handler, box)
	touristA, idA := signupTourist(t, handler, box, "booker-a@example.com")
	touristB, idB := signupTourist(t, handler, box, "booker-b@example.com")
	creditTourist(t, db, idA, "500000.00")
	creditTourist(t, db, idB, "500000.00")

	expID, slotID := seedPublishedExperience(t, handler, adminToken, experiences.PolicyFlexible, 1)
	fx.SetRate("3700")

	var wg sync.WaitGroup
	results := make([]int, 2)
	tokens := []string{touristA, touristB}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := postJSON(t, handler, "/v1/bookings", map[string]any{
				"experience_id": expID, "slot_id": slotID, "party_size": 1, "currency": "UGX",
			}, tokens[i], fmt.Sprintf("race-seat-%d", i))
			results[i] = rec.Code
		}(i)
	}
	wg.Wait()
	ok, fail := 0, 0
	for _, code := range results {
		switch code {
		case http.StatusCreated:
			ok++
		case http.StatusUnprocessableEntity:
			fail++
		}
	}
	require.Equal(t, 1, ok, "results=%v", results)
	require.Equal(t, 1, fail, "results=%v", results)

	var booked int
	require.NoError(t, db.DB().Raw(`SELECT booked_count FROM experience_slots WHERE id = ?`, slotID).Scan(&booked).Error)
	require.Equal(t, 1, booked)
}

func TestBookingFXLockAndCancellationMatrix(t *testing.T) {
	handler, db, box, fx := startExperiencesAPI(t)
	adminToken := adminLogin(t, handler, box)
	touristToken, touristID := signupTourist(t, handler, box, "fx-booker@example.com")
	creditTourist(t, db, touristID, "1000000.00")
	fx.SetRate("4000")

	// Moderate policy, slot 3 days out → 50% refund.
	expID, slotID := seedPublishedExperienceAt(t, handler, adminToken, experiences.PolicyModerate, 4,
		time.Now().UTC().Add(72*time.Hour))

	book := postJSON(t, handler, "/v1/bookings", map[string]any{
		"experience_id": expID, "slot_id": slotID, "party_size": 1, "currency": "UGX",
	}, touristToken, "fx-idem-1")
	require.Equal(t, http.StatusCreated, book.Code, book.Body.String())
	var booking experiences.Booking
	require.NoError(t, json.Unmarshal(book.Body.Bytes(), &booking))
	require.Equal(t, "4000", booking.FXRate)
	require.Equal(t, int64(200000), booking.ChargedMinor) // $50 * 4000
	require.Equal(t, "UGX", booking.ChargedCurrency)
	require.Equal(t, "USD", booking.PriceCurrency)

	// Live rate change must not affect refund (uses locked rate / charged_minor).
	fx.SetRate("9999")
	preview := getJSON(t, handler, "/v1/bookings/"+booking.ID+"/cancel-preview", touristToken)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	var prev experiences.CancelPreview
	require.NoError(t, json.Unmarshal(preview.Body.Bytes(), &prev))
	require.Equal(t, experiences.ModeratePartialRefundBps, prev.RefundFractionBps)
	require.Equal(t, int64(100000), prev.RefundableMinor)

	cancel := postJSON(t, handler, "/v1/bookings/"+booking.ID+"/cancel", map[string]any{}, touristToken, "")
	require.Equal(t, http.StatusOK, cancel.Code, cancel.Body.String())
	require.NoError(t, json.Unmarshal(cancel.Body.Bytes(), &booking))
	require.Equal(t, experiences.BookingCancelled, booking.Status)
	require.Equal(t, int64(100000), booking.RefundedMinor)

	var bal string
	require.NoError(t, db.DB().Raw(`SELECT balance::text FROM wallets WHERE user_id = ? AND kind = 'virungapass'`, touristID).Scan(&bal).Error)
	require.Equal(t, "900000.00", bal) // 1_000_000 - 200_000 + 100_000
}

func TestFulfilCreatesPayableAndReceipt(t *testing.T) {
	handler, db, box, fx := startExperiencesAPI(t)
	adminToken := adminLogin(t, handler, box)
	touristToken, touristID := signupTourist(t, handler, box, "fulfil@example.com")
	creditTourist(t, db, touristID, "500000.00")
	fx.SetRate("3700")

	expID, slotID := seedPublishedExperience(t, handler, adminToken, experiences.PolicyFlexible, 2)
	book := postJSON(t, handler, "/v1/bookings", map[string]any{
		"experience_id": expID, "slot_id": slotID, "party_size": 1, "currency": "UGX",
	}, touristToken, "fulfil-1")
	require.Equal(t, http.StatusCreated, book.Code, book.Body.String())
	var booking experiences.Booking
	require.NoError(t, json.Unmarshal(book.Body.Bytes(), &booking))

	fulfil := postJSON(t, handler, "/admin/v1/bookings/"+booking.ID+"/fulfil", map[string]any{}, adminToken, "")
	require.Equal(t, http.StatusOK, fulfil.Code, fulfil.Body.String())
	require.NoError(t, json.Unmarshal(fulfil.Body.Bytes(), &booking))
	require.Equal(t, experiences.BookingFulfilled, booking.Status)
	require.Equal(t, int64(500), booking.CommissionMinor)       // 10% of 5000
	require.Equal(t, int64(4500), booking.SupplierPayableMinor) // USD fixed payable

	var payables int64
	require.NoError(t, db.DB().Raw(`SELECT COUNT(*) FROM supplier_payables WHERE booking_id = ? AND currency = 'USD' AND amount_minor = 4500`, booking.ID).Scan(&payables).Error)
	require.Equal(t, int64(1), payables)

	var receipts int64
	require.NoError(t, db.DB().Raw(`SELECT COUNT(*) FROM receipts WHERE source_type = 'booking' AND source_id = ?`, booking.ID).Scan(&receipts).Error)
	require.Equal(t, int64(1), receipts)

	var feeLines int64
	require.NoError(t, db.DB().Raw(`
SELECT COUNT(*) FROM receipt_lines l
JOIN receipts r ON r.id = l.receipt_id
WHERE r.source_id = ? AND l.recipient_type IN ('operator', 'platform_fee')
`, booking.ID).Scan(&feeLines).Error)
	require.Equal(t, int64(2), feeLines)

	// Fulfilled cannot cancel.
	bad := postJSON(t, handler, "/v1/bookings/"+booking.ID+"/cancel", map[string]any{}, touristToken, "")
	require.Equal(t, http.StatusUnprocessableEntity, bad.Code)
}

func seedPublishedExperience(t *testing.T, h http.Handler, adminToken, policy string, capacity int) (expID, slotID string) {
	t.Helper()
	return seedPublishedExperienceAt(t, h, adminToken, policy, capacity, time.Now().UTC().Add(10*24*time.Hour))
}

func seedPublishedExperienceAt(t *testing.T, h http.Handler, adminToken, policy string, capacity int, startsAt time.Time) (expID, slotID string) {
	t.Helper()
	sup := postJSON(t, h, "/admin/v1/suppliers", map[string]any{
		"name": "Bwindi Walks Ltd", "licence_number": "LIC-100", "contact_name": "Ada",
		"contact_email": "ops@bwindi.test", "payout_currency": "USD", "status": "active",
	}, adminToken, "")
	require.Equal(t, http.StatusCreated, sup.Code, sup.Body.String())
	supplierID := jsonField(t, sup.Body.Bytes(), "id")

	bps := 1000
	exp := postJSON(t, h, "/admin/v1/experiences", map[string]any{
		"supplier_id": supplierID, "title": "Forest canopy walk", "summary": "Half day",
		"region": "Bwindi", "category": "nature", "price_minor": 5000, "price_currency": "USD",
		"max_party_size": 6, "cancellation_policy": policy, "commission_bps": bps,
		"includes": []string{"guide", "water"},
		"media":    fiveTestMedia(),
	}, adminToken, "")
	require.Equal(t, http.StatusCreated, exp.Code, exp.Body.String())
	expID = jsonField(t, exp.Body.Bytes(), "id")

	submit := postJSON(t, h, "/admin/v1/experiences/"+expID+"/submit", map[string]any{}, adminToken, "")
	require.Equal(t, http.StatusOK, submit.Code, submit.Body.String())
	pub := postJSON(t, h, "/admin/v1/experiences/"+expID+"/publish", map[string]any{}, adminToken, "")
	require.Equal(t, http.StatusOK, pub.Code, pub.Body.String())

	slot := postJSON(t, h, "/admin/v1/experiences/"+expID+"/slots", map[string]any{
		"starts_at": startsAt.Format(time.RFC3339), "capacity": capacity,
	}, adminToken, "")
	require.Equal(t, http.StatusCreated, slot.Code, slot.Body.String())
	slotID = jsonField(t, slot.Body.Bytes(), "id")
	return expID, slotID
}

func startExperiencesAPI(t *testing.T) (http.Handler, database.Service, *mail.Recorder, *experiences.SimulatedFX) {
	t.Helper()
	ctx := context.Background()
	container, err := postgres.Run(ctx, "postgres:16",
		postgres.WithDatabase("virungapay"),
		postgres.WithUsername("user"),
		postgres.WithPassword("password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		t.Skipf("docker required for experience integration tests: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })

	host, err := container.Host(ctx)
	require.NoError(t, err)
	port, err := container.MappedPort(ctx, "5432/tcp")
	require.NoError(t, err)
	dsn := fmt.Sprintf("postgres://user:password@%s:%s/virungapay?sslmode=disable", host, port.Port())
	require.NoError(t, database.MigrateUp(dsn, filepath.Join(moduleRoot(t), "migrations")))

	db, err := database.New(config.DatabaseConfig{URL: dsn, MaxOpenConns: 10, MaxIdleConns: 5, ConnMaxLifetime: time.Minute})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	box := &mail.Recorder{}
	cfg := config.Config{
		Port: 8080, AppEnv: "test", JWTSecret: "test-secret",
		CORSOrigins: []string{"http://localhost:5173"},
		Mail:        config.MailConfig{PublicURL: "http://app.test"},
		Staff:       config.StaffConfig{Name: "Admin", Email: "admin@virungapay.demo", Password: "password1"},
		Experiences: config.ExperiencesConfig{FXRiskBearer: "supplier_usd_fixed", SimFXRate: "3700"},
	}
	fx := experiences.NewSimulatedFX(cfg.Experiences.SimFXRate, "simulated")
	handler := buildHandler(t, cfg, db, box, fx)
	return handler, db, box, fx
}

func buildHandler(t *testing.T, cfg config.Config, db database.Service, sender mail.Sender, fx *experiences.SimulatedFX) http.Handler {
	t.Helper()
	users := auth.NewRepository(db.DB())
	companies := company.NewRepository(db.DB())
	authSvc := auth.NewService(users, companies, companies, companies, sender, cfg.JWTSecret, cfg.Mail.PublicURL)
	require.NoError(t, authSvc.EnsureStaff(context.Background(), cfg.Staff.Name, cfg.Staff.Email, cfg.Staff.Password))
	companySvc := company.NewService(companies, authSvc, sender, db.WithTx, cfg.Mail.PublicURL)
	authCtrl := auth.NewController(authSvc)

	audits := audit.NewWriter(db.DB())
	impactSvc := impact.NewService(
		impact.NewRepository(db.DB()), companySvc, audits, db.WithTx,
		impact.Config{DisplayUSDRate: "3700"},
	)
	expSvc := experiences.NewService(
		experiences.NewRepository(db.DB()), companySvc, fx, audits, db.WithTx,
		experiences.Config{FXRiskBearer: cfg.Experiences.FXRiskBearer, SimFXRate: cfg.Experiences.SimFXRate},
	)
	expSvc.SetReceiptSink(impactSvc)
	expCtrl := experiences.NewController(expSvc)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.RequestID())
	r.Use(middleware.Recovery())
	authCtrl.Mount(r)
	expCtrl.Mount(r, middleware.RequireAuth(authCtrl))
	expCtrl.MountAdmin(r, middleware.RequireAuth(authCtrl))
	return r
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent)
		dir = parent
	}
}

func creditTourist(t *testing.T, db database.Service, userID, balance string) {
	t.Helper()
	res := db.DB().Exec(`UPDATE wallets SET balance = ?::numeric WHERE user_id = ? AND kind = 'virungapass'`, balance, userID)
	require.NoError(t, res.Error)
	require.Equal(t, int64(1), res.RowsAffected)
}

func adminLogin(t *testing.T, h http.Handler, box *mail.Recorder) string {
	t.Helper()
	rec := postJSON(t, h, "/admin/v1/auth/login", map[string]string{
		"email": "admin@virungapay.demo", "password": "password1",
	}, "", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return jsonField(t, rec.Body.Bytes(), "token")
}

func signupTourist(t *testing.T, h http.Handler, box *mail.Recorder, email string) (token, userID string) {
	t.Helper()
	rec := postJSON(t, h, "/v1/auth/tourists", map[string]string{
		"first_name": "Amina", "last_name": "Nalwoga", "email": email,
	}, "", "")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	codeSent := postJSON(t, h, "/v1/auth/login-code", map[string]string{"email": email}, "", "")
	require.Equal(t, http.StatusOK, codeSent.Code)
	login := postJSON(t, h, "/v1/auth/login-code/verify", map[string]string{
		"email": email, "code": box.CodeFor(email),
	}, "", "")
	require.Equal(t, http.StatusOK, login.Code, login.Body.String())
	token = jsonField(t, login.Body.Bytes(), "token")
	userID = jsonField(t, login.Body.Bytes(), "user.id")
	if userID == "" {
		var body map[string]any
		require.NoError(t, json.Unmarshal(login.Body.Bytes(), &body))
		if user, ok := body["user"].(map[string]any); ok {
			userID, _ = user["id"].(string)
		}
	}
	require.NotEmpty(t, userID)
	return token, userID
}

func postJSON(t *testing.T, h http.Handler, path string, body any, token, idem string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func getJSON(t *testing.T, h http.Handler, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func jsonField(t *testing.T, raw []byte, path string) string {
	t.Helper()
	var v any
	require.NoError(t, json.Unmarshal(raw, &v))
	cur := v
	for _, part := range splitPath(path) {
		m, ok := cur.(map[string]any)
		require.True(t, ok, "path %s", path)
		cur = m[part]
	}
	s, _ := cur.(string)
	return s
}

func splitPath(path string) []string {
	var parts []string
	cur := ""
	for _, r := range path {
		if r == '.' {
			parts = append(parts, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		parts = append(parts, cur)
	}
	return parts
}

func fiveTestMedia() []string {
	return []string{
		"https://res.cloudinary.com/demo/image/upload/v1/a.jpg",
		"https://res.cloudinary.com/demo/image/upload/v1/b.jpg",
		"https://res.cloudinary.com/demo/image/upload/v1/c.jpg",
		"https://res.cloudinary.com/demo/image/upload/v1/d.jpg",
		"https://res.cloudinary.com/demo/image/upload/v1/e.jpg",
	}
}
