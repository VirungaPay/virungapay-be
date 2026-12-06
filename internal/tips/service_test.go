package tips_test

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

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"virungapay-be/internal/audit"
	"virungapay-be/internal/auth"
	"virungapay-be/internal/company"
	"virungapay-be/internal/config"
	"virungapay-be/internal/crypto"
	"virungapay-be/internal/database"
	"virungapay-be/internal/mail"
	"virungapay-be/internal/money"
	"virungapay-be/internal/payout"
	"virungapay-be/internal/sms"
	"virungapay-be/internal/tips"
)

func TestFeeAndDisplayConversion(t *testing.T) {
	cases := []struct {
		amount, flat int64
		bps          int
		wantFee      int64
	}{
		{40000, 500, 100, 900},
		{10000, 0, 250, 250},
	}
	for _, tc := range cases {
		require.Equal(t, tc.wantFee, money.FeeMinor(tc.amount, tc.flat, tc.bps))
	}
	usd, err := money.ConvertMinor(40000, "UGX", "USD", "4000")
	require.NoError(t, err)
	require.Equal(t, int64(1000), usd)
}

func TestTipHappyPathIdempotencyRefundAndConcurrency(t *testing.T) {
	handler, db, box := startTipsAPI(t)
	adminToken := adminLogin(t, handler, box)
	touristToken, touristID := signupTourist(t, handler, box, "tipper@example.com")

	// Fund tourist wallet via staff collection path is heavy; credit SQL directly.
	creditTourist(t, db, touristID, "100000.00")

	payee := createVerifiedPayee(t, handler, adminToken, "Okello Guide", "guide", "0772123456")

	body := map[string]any{"payee_id": payee.ID, "amount_minor": 20000, "currency": "UGX", "message": "webale"}
	first := postJSON(t, handler, "/v1/tips", body, touristToken, "idem-1")
	require.Equal(t, http.StatusCreated, first.Code, first.Body.String())
	var tip tips.Tip
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &tip))
	require.Equal(t, int64(20000), tip.AmountMinor)
	require.Equal(t, tips.StatusPending, tip.Status)

	again := postJSON(t, handler, "/v1/tips", body, touristToken, "idem-1")
	require.Equal(t, http.StatusCreated, again.Code)
	var tip2 tips.Tip
	require.NoError(t, json.Unmarshal(again.Body.Bytes(), &tip2))
	require.Equal(t, tip.ID, tip2.ID)

	// Unverified payee rejected.
	pending := createPayee(t, handler, adminToken, "Pending Porter", "porter", "0772987654")
	bad := postJSON(t, handler, "/v1/tips", map[string]any{
		"payee_id": pending.ID, "amount_minor": 1000, "currency": "UGX",
	}, touristToken, "idem-unverified")
	require.Equal(t, http.StatusUnprocessableEntity, bad.Code)

	// Simulate payout failure webhook twice — refund once.
	require.NoError(t, db.DB().Exec(`UPDATE tips SET provider_ref = ? WHERE id = ?`, "ref-fail-1", tip.ID).Error)
	payload := []byte(`{"ref":"ref-fail-1","status":"failed","tip_id":"` + tip.ID + `"}`)
	sig := tips.SignPayoutBody("placeholder-payout-webhook-secret", payload)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/payout", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Payout-Signature", sig)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}
	var refundGroups int64
	require.NoError(t, db.DB().Raw(`SELECT COUNT(DISTINCT group_id) FROM wallet_movements WHERE kind = 'tip_refund'`).Scan(&refundGroups).Error)
	require.Equal(t, int64(1), refundGroups)

	var status string
	require.NoError(t, db.DB().Raw(`SELECT status FROM tips WHERE id = ?`, tip.ID).Scan(&status).Error)
	require.Equal(t, tips.StatusRefunded, status)

	// Concurrency: reset balance and tip two large amounts at once.
	creditTourist(t, db, touristID, "25000.00")
	payee2 := createVerifiedPayee(t, handler, adminToken, "Second Guide", "guide", "0772111222")
	var wg sync.WaitGroup
	results := make([]int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := postJSON(t, handler, "/v1/tips", map[string]any{
				"payee_id": payee2.ID, "amount_minor": 20000, "currency": "UGX",
			}, touristToken, fmt.Sprintf("race-%d", i))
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
	require.Equal(t, 1, ok)
	require.Equal(t, 1, fail)
}

func startTipsAPI(t *testing.T) (http.Handler, database.Service, *mail.Recorder) {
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
		t.Skipf("docker required for tip integration tests: %v", err)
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
		Tips: config.TipsConfig{
			PIIEncryptionKey:    "local-dev-pii-key-32-bytes-long!!",
			PayoutWebhookSecret: "placeholder-payout-webhook-secret",
			DisplayUSDRate:      "3700",
			ResolveRatePerMin:   1000,
		},
	}
	// Use package main's newHandler via building tips stack here to avoid import cycle.
	handler := buildHandler(t, cfg, db, box)
	return handler, db, box
}

func buildHandler(t *testing.T, cfg config.Config, db database.Service, sender mail.Sender) http.Handler {
	t.Helper()
	users := auth.NewRepository(db.DB())
	companies := company.NewRepository(db.DB())
	authSvc := auth.NewService(users, companies, companies, companies, sender, cfg.JWTSecret, cfg.Mail.PublicURL)
	require.NoError(t, authSvc.EnsureStaff(context.Background(), cfg.Staff.Name, cfg.Staff.Email, cfg.Staff.Password))
	companySvc := company.NewService(companies, authSvc, sender, db.WithTx, cfg.Mail.PublicURL)
	authCtrl := auth.NewController(authSvc)
	companyCtrl := company.NewController(companySvc)

	cipher, err := crypto.NewMSISDN(cfg.Tips.PIIEncryptionKey)
	require.NoError(t, err)
	tipsSvc := tips.NewService(
		tips.NewRepository(db.DB()), companySvc,
		payout.NewSimulated(0, 0, false), sms.LogOnly{}, audit.NewWriter(db.DB()),
		db.WithTx, cipher, tips.Config{
			WebhookSecret: cfg.Tips.PayoutWebhookSecret, DisplayUSDRate: cfg.Tips.DisplayUSDRate,
			ResolveRatePerMin: cfg.Tips.ResolveRatePerMin,
		},
	)
	tipsCtrl := tips.NewController(tipsSvc)
	return tipsTestRouter(authCtrl, companyCtrl, tipsCtrl)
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

type payeeResp struct {
	ID string `json:"id"`
}

func createPayee(t *testing.T, h http.Handler, token, name, role, msisdn string) payeeResp {
	t.Helper()
	rec := postJSON(t, h, "/admin/v1/payees", map[string]string{
		"display_name": name, "role": role, "network": "MTN", "msisdn": msisdn, "region": "Bwindi",
	}, token, "")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var p payeeResp
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p))
	return p
}

func createVerifiedPayee(t *testing.T, h http.Handler, token, name, role, msisdn string) payeeResp {
	t.Helper()
	p := createPayee(t, h, token, name, role, msisdn)
	rec := postJSON(t, h, "/admin/v1/payees/"+p.ID+"/verify", map[string]any{}, token, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return p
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
