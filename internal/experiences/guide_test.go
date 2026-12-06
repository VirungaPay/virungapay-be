package experiences_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"virungapay-be/internal/database"
)

func TestGuideOwnedExperienceUGXFlow(t *testing.T) {
	handler, db, box, _ := startExperiencesAPI(t)
	adminToken := adminLogin(t, handler, box)
	guideToken, guideID := seedGuide(t, handler, db, "guide-exp@example.com")
	otherToken, _ := seedGuide(t, handler, db, "guide-other@example.com")

	create := postJSON(t, handler, "/v1/guide/experiences", map[string]any{
		"title": "Village coffee walk", "summary": "Morning with growers",
		"region": "Fort Portal", "category": "culture",
		"price_minor": 150000, "price_currency": "UGX",
		"max_party_size": 4, "cancellation_policy": "moderate",
		"includes": []string{"tasting", "guide"},
		"media":    fiveTestMedia(),
	}, guideToken, "")
	require.Equal(t, http.StatusCreated, create.Code, create.Body.String())
	expID := jsonField(t, create.Body.Bytes(), "id")
	require.Equal(t, "UGX", jsonField(t, create.Body.Bytes(), "price_currency"))
	require.Equal(t, guideID, jsonField(t, create.Body.Bytes(), "guide_user_id"))
	require.Equal(t, "draft", jsonField(t, create.Body.Bytes(), "status"))

	bad := putJSON(t, handler, "/v1/guide/experiences/"+expID, map[string]any{
		"title": "Hijacked", "price_minor": 1,
	}, otherToken)
	require.Equal(t, http.StatusForbidden, bad.Code, bad.Body.String())

	submit := postJSON(t, handler, "/v1/guide/experiences/"+expID+"/submit", map[string]any{}, guideToken, "")
	require.Equal(t, http.StatusOK, submit.Code, submit.Body.String())
	require.Equal(t, "pending_review", jsonField(t, submit.Body.Bytes(), "status"))

	bps := 1000
	upd := putJSON(t, handler, "/admin/v1/experiences/"+expID, map[string]any{
		"title": "Village coffee walk", "price_minor": 150000,
		"price_currency": "UGX", "commission_bps": bps, "cancellation_policy": "moderate",
		"max_party_size": 4, "region": "Fort Portal", "summary": "Morning with growers",
		"media": fiveTestMedia(),
	}, adminToken)
	require.Equal(t, http.StatusOK, upd.Code, upd.Body.String())

	pub := postJSON(t, handler, "/admin/v1/experiences/"+expID+"/publish", map[string]any{}, adminToken, "")
	require.Equal(t, http.StatusOK, pub.Code, pub.Body.String())
	require.Equal(t, "published", jsonField(t, pub.Body.Bytes(), "status"))

	starts := time.Now().UTC().Add(5 * 24 * time.Hour)
	slot := postJSON(t, handler, "/v1/guide/experiences/"+expID+"/slots", map[string]any{
		"starts_at": starts.Format(time.RFC3339), "capacity": 4,
	}, guideToken, "")
	require.Equal(t, http.StatusCreated, slot.Code, slot.Body.String())
	slotID := jsonField(t, slot.Body.Bytes(), "id")

	touristToken, touristID := signupTourist(t, handler, box, "book-guide-exp@example.com")
	creditTourist(t, db, touristID, "500000.00")

	book := postJSON(t, handler, "/v1/bookings", map[string]any{
		"experience_id": expID, "slot_id": slotID, "party_size": 1, "currency": "UGX",
	}, touristToken, "guide-ugx-book-1")
	require.Equal(t, http.StatusCreated, book.Code, book.Body.String())
	bookingID := jsonField(t, book.Body.Bytes(), "id")
	require.Equal(t, "UGX", jsonField(t, book.Body.Bytes(), "charged_currency"))
	require.Equal(t, "UGX", jsonField(t, book.Body.Bytes(), "price_currency"))
	require.Equal(t, "same_currency", jsonField(t, book.Body.Bytes(), "fx_risk_bearer"))

	fulfil := postJSON(t, handler, "/admin/v1/bookings/"+bookingID+"/fulfil", map[string]any{}, adminToken, "")
	require.Equal(t, http.StatusOK, fulfil.Code, fulfil.Body.String())

	var currency string
	var amount int64
	var payee string
	require.NoError(t, db.DB().Raw(`
SELECT currency, amount_minor, COALESCE(payee_user_id::text, '') FROM supplier_payables WHERE booking_id = ?`, bookingID).
		Row().Scan(&currency, &amount, &payee))
	require.Equal(t, "UGX", currency)
	require.Equal(t, int64(135000), amount) // 150000 - 10%
	require.Equal(t, guideID, payee)

	rwf := postJSON(t, handler, "/v1/guide/experiences", map[string]any{
		"title": "Kigali walk", "price_minor": 10000, "price_currency": "RWF",
	}, guideToken, "")
	require.Equal(t, http.StatusUnprocessableEntity, rwf.Code, rwf.Body.String())

	noMedia := postJSON(t, handler, "/v1/guide/experiences", map[string]any{
		"title": "Trail without photos", "summary": "Needs pictures",
		"price_minor": 50000, "price_currency": "UGX", "max_party_size": 2,
	}, guideToken, "")
	require.Equal(t, http.StatusCreated, noMedia.Code, noMedia.Body.String())
	noMediaID := jsonField(t, noMedia.Body.Bytes(), "id")
	blocked := postJSON(t, handler, "/v1/guide/experiences/"+noMediaID+"/submit", map[string]any{}, guideToken, "")
	require.Equal(t, http.StatusUnprocessableEntity, blocked.Code, blocked.Body.String())
}

func seedGuide(t *testing.T, h http.Handler, db database.Service, email string) (token, userID string) {
	t.Helper()
	userID = uuid.NewString()
	hash, err := bcrypt.GenerateFromPassword([]byte("password1"), bcrypt.DefaultCost)
	require.NoError(t, err)
	res := db.DB().Exec(`
INSERT INTO users (id, role, first_name, last_name, email, password_hash, status, kyc_status, email_verified_at, created_at, updated_at)
VALUES (?, 'guide', 'Peter', 'Guide', ?, ?, 'active', 'none', NOW(), NOW(), NOW())`,
		userID, email, string(hash))
	require.NoError(t, res.Error)
	walletID := uuid.NewString()
	res = db.DB().Exec(`
INSERT INTO wallets (id, user_id, kind, name, currency, balance, created_at, updated_at)
VALUES (?, ?, 'personal', 'Peter', 'UGX', 0, NOW(), NOW())`, walletID, userID)
	require.NoError(t, res.Error)

	login := postJSON(t, h, "/v1/auth/login", map[string]string{
		"email": email, "password": "password1",
	}, "", "")
	require.Equal(t, http.StatusOK, login.Code, login.Body.String())
	token = jsonField(t, login.Body.Bytes(), "token")
	require.NotEmpty(t, token)
	return token, userID
}

func putJSON(t *testing.T, h http.Handler, path string, body any, token string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
