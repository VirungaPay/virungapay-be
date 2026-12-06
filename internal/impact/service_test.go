package impact_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	"virungapay-be/internal/crypto"
	"virungapay-be/internal/database"
	"virungapay-be/internal/impact"
	"virungapay-be/internal/mail"
	"virungapay-be/internal/middleware"
	"virungapay-be/internal/payout"
	"virungapay-be/internal/sms"
	"virungapay-be/internal/tips"
)

func TestDonationReceiptVoidShareAnonymisation(t *testing.T) {
	handler, db, box := startImpactAPI(t)
	adminToken := adminLogin(t, handler, box)
	touristToken, touristID := signupTourist(t, handler, box, "donor@example.com")
	creditTourist(t, db, touristID, "50000.00")

	projects := getJSON(t, handler, "/v1/impact/projects", touristToken)
	require.Equal(t, http.StatusOK, projects.Code, projects.Body.String())
	var projectList struct {
		Items []impact.Project `json:"items"`
	}
	require.NoError(t, json.Unmarshal(projects.Body.Bytes(), &projectList))
	require.NotEmpty(t, projectList.Items)
	projectID := projectList.Items[0].ID

	don := postJSON(t, handler, "/v1/donations", map[string]any{
		"project_id": projectID, "amount_minor": 10000, "currency": "UGX",
	}, touristToken, "don-1")
	require.Equal(t, http.StatusCreated, don.Code, don.Body.String())
	var donation impact.Donation
	require.NoError(t, json.Unmarshal(don.Body.Bytes(), &donation))
	require.NotNil(t, donation.Receipt)
	require.Equal(t, impact.TaxNoteDonation, donation.Receipt.TaxNote)
	require.NoError(t, impact.ReconcileLines(donation.Receipt.TotalMinor, donation.Receipt.Lines))
	require.Equal(t, int64(10000), donation.Receipt.TotalMinor)

	again := postJSON(t, handler, "/v1/donations", map[string]any{
		"project_id": projectID, "amount_minor": 10000, "currency": "UGX",
	}, touristToken, "don-1")
	require.Equal(t, http.StatusCreated, again.Code)
	var donation2 impact.Donation
	require.NoError(t, json.Unmarshal(again.Body.Bytes(), &donation2))
	require.Equal(t, donation.ID, donation2.ID)

	// Round-up over cap rejected.
	tooBig := postJSON(t, handler, "/v1/donations", map[string]any{
		"project_id": projectID, "amount_minor": 5000, "currency": "UGX", "is_roundup": true,
	}, touristToken, "don-roundup")
	require.Equal(t, http.StatusUnprocessableEntity, tooBig.Code)

	share := postJSON(t, handler, "/v1/impact/share", map[string]any{"scope": "summary"}, touristToken, "")
	require.Equal(t, http.StatusCreated, share.Code, share.Body.String())
	var link impact.ShareLink
	require.NoError(t, json.Unmarshal(share.Body.Bytes(), &link))
	require.NotEmpty(t, link.Token)

	pub := getJSON(t, handler, "/v1/share/"+link.Token, "")
	require.Equal(t, http.StatusOK, pub.Code, pub.Body.String())
	var public map[string]any
	require.NoError(t, json.Unmarshal(pub.Body.Bytes(), &public))
	require.Contains(t, public, "total_minor")
	require.Contains(t, public, "project_names")
	require.NotContains(t, public, "user_id")
	require.NotContains(t, public, "payee")
	require.NotContains(t, public, "msisdn")
	require.NotContains(t, public, "phone")
	raw := pub.Body.String()
	require.NotContains(t, raw, touristID)
	require.NotContains(t, raw, "donor@example.com")

	revoke := deleteJSON(t, handler, "/v1/impact/share/"+link.ID, touristToken)
	require.Equal(t, http.StatusNoContent, revoke.Code)
	gone := getJSON(t, handler, "/v1/share/"+link.Token, "")
	require.Equal(t, http.StatusNotFound, gone.Code)

	// Tip completes → receipt; void adjusts summary.
	payee := createVerifiedPayee(t, handler, adminToken, "Okello Guide", "guide", "0772123456")
	tipRec := postJSON(t, handler, "/v1/tips", map[string]any{
		"payee_id": payee.ID, "amount_minor": 20000, "currency": "UGX",
	}, touristToken, "tip-impact-1")
	require.Equal(t, http.StatusCreated, tipRec.Code, tipRec.Body.String())
	var tip tips.Tip
	require.NoError(t, json.Unmarshal(tipRec.Body.Bytes(), &tip))
	require.NoError(t, db.DB().Exec(`UPDATE tips SET provider_ref = ? WHERE id = ?`, "ref-sent-1", tip.ID).Error)
	payload := []byte(`{"ref":"ref-sent-1","status":"sent","tip_id":"` + tip.ID + `"}`)
	sig := tips.SignPayoutBody("placeholder-payout-webhook-secret", payload)
	req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/payout", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Payout-Signature", sig)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	sumBefore := getJSON(t, handler, "/v1/impact/summary", touristToken)
	require.Equal(t, http.StatusOK, sumBefore.Code, sumBefore.Body.String())
	var summary impact.Summary
	require.NoError(t, json.Unmarshal(sumBefore.Body.Bytes(), &summary))
	require.Greater(t, summary.TotalMinor, int64(0))
	require.Greater(t, summary.LocalPeoplePaid, 0)

	receipts := getJSON(t, handler, "/v1/receipts", touristToken)
	require.Equal(t, http.StatusOK, receipts.Code)
	var page impact.Page
	require.NoError(t, json.Unmarshal(receipts.Body.Bytes(), &page))
	var tipReceipt impact.Receipt
	for _, r := range page.Items {
		if r.SourceType == impact.SourceTip && r.SourceID == tip.ID {
			tipReceipt = r
		}
	}
	require.NotEmpty(t, tipReceipt.ID)
	require.NoError(t, impact.ReconcileLines(tipReceipt.TotalMinor, tipReceipt.Lines))

	voided := postJSON(t, handler, "/admin/v1/receipts/"+tipReceipt.ID+"/void", map[string]string{
		"reason": "test void",
	}, adminToken, "")
	require.Equal(t, http.StatusOK, voided.Code, voided.Body.String())

	sumAfter := getJSON(t, handler, "/v1/impact/summary", touristToken)
	require.Equal(t, http.StatusOK, sumAfter.Code)
	var summary2 impact.Summary
	require.NoError(t, json.Unmarshal(sumAfter.Body.Bytes(), &summary2))
	require.Less(t, summary2.TotalMinor, summary.TotalMinor)
}

func startImpactAPI(t *testing.T) (http.Handler, database.Service, *mail.Recorder) {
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
		t.Skipf("docker required for impact integration tests: %v", err)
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
		Impact: config.ImpactConfig{
			RoundupMaxMinor: 2000, DisplayUSDRate: "3700", ShareRatePerMin: 1000, ShareDefaultHours: 24,
		},
	}
	return buildHandler(t, cfg, db, box), db, box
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
	audits := audit.NewWriter(db.DB())

	cipher, err := crypto.NewMSISDN(cfg.Tips.PIIEncryptionKey)
	require.NoError(t, err)
	tipsSvc := tips.NewService(
		tips.NewRepository(db.DB()), companySvc,
		payout.NewSimulated(0, 0, false), sms.LogOnly{}, audits,
		db.WithTx, cipher, tips.Config{
			WebhookSecret: cfg.Tips.PayoutWebhookSecret, DisplayUSDRate: cfg.Tips.DisplayUSDRate,
			ResolveRatePerMin: cfg.Tips.ResolveRatePerMin,
		},
	)
	impactSvc := impact.NewService(
		impact.NewRepository(db.DB()), companySvc, audits, db.WithTx,
		impact.Config{
			RoundupMaxMinor: cfg.Impact.RoundupMaxMinor, DisplayUSDRate: cfg.Impact.DisplayUSDRate,
			ShareRatePerMin: cfg.Impact.ShareRatePerMin, ShareDefaultHours: cfg.Impact.ShareDefaultHours,
		},
	)
	tipsSvc.SetReceiptSink(impactSvc)
	tipsCtrl := tips.NewController(tipsSvc)
	impactCtrl := impact.NewController(impactSvc)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.RequestID())
	r.Use(middleware.Recovery())
	authCtrl.Mount(r)
	companyCtrl.Mount(r, middleware.RequireAuth(authCtrl))
	companyCtrl.MountAdmin(r, middleware.RequireAuth(authCtrl))
	tipsCtrl.Mount(r, middleware.RequireAuth(authCtrl))
	tipsCtrl.MountAdmin(r, middleware.RequireAuth(authCtrl))
	impactCtrl.Mount(r, middleware.RequireAuth(authCtrl))
	impactCtrl.MountAdmin(r, middleware.RequireAuth(authCtrl))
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

func deleteJSON(t *testing.T, h http.Handler, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, path, nil)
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
