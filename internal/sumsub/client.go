// Package sumsub talks to the Sumsub REST API with HMAC-signed requests.
package sumsub

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.sumsub.com"

// Config is Sumsub API credentials and the verification level used for SDK tokens.
type Config struct {
	AppToken      string
	SecretKey     string
	LevelName     string
	WebhookSecret string
	BaseURL       string
}

// Enabled reports whether Sumsub is configured for access-token minting.
func (c Config) Enabled() bool {
	return strings.TrimSpace(c.AppToken) != "" &&
		strings.TrimSpace(c.SecretKey) != "" &&
		strings.TrimSpace(c.LevelName) != ""
}

// Client is a thin Sumsub HTTP client.
type Client struct {
	cfg        Config
	httpClient *http.Client
}

// NewClient builds a Sumsub client. BaseURL defaults to the public API host.
func NewClient(cfg Config) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = defaultBaseURL
	}
	cfg.BaseURL = base
	return &Client{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

// AccessToken is the SDK token response.
type AccessToken struct {
	Token  string `json:"token"`
	UserID string `json:"userId"`
}

type accessTokenRequest struct {
	UserID               string                `json:"userId"`
	LevelName            string                `json:"levelName"`
	TTLInSecs            int                   `json:"ttlInSecs,omitempty"`
	ApplicantIdentifiers *applicantIdentifiers `json:"applicantIdentifiers,omitempty"`
}

type applicantIdentifiers struct {
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
}

// CreateAccessToken mints a short-lived MobileSDK / WebSDK token for externalUserId.
func (c *Client) CreateAccessToken(ctx context.Context, externalUserID, email, phone string) (AccessToken, error) {
	body := accessTokenRequest{
		UserID:    externalUserID,
		LevelName: c.cfg.LevelName,
		TTLInSecs: 600,
	}
	ids := applicantIdentifiers{Email: strings.TrimSpace(email), Phone: strings.TrimSpace(phone)}
	if ids.Email != "" || ids.Phone != "" {
		body.ApplicantIdentifiers = &ids
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return AccessToken{}, err
	}
	raw, err := c.do(ctx, http.MethodPost, "/resources/accessTokens/sdk", payload)
	if err != nil {
		return AccessToken{}, err
	}
	var out AccessToken
	if err := json.Unmarshal(raw, &out); err != nil {
		return AccessToken{}, err
	}
	if out.Token == "" {
		return AccessToken{}, fmt.Errorf("sumsub: empty access token")
	}
	return out, nil
}

// Applicant is a subset of Sumsub applicant review fields.
type Applicant struct {
	ID             string `json:"id"`
	ExternalUserID string `json:"externalUserId"`
	Review         Review `json:"review"`
}

// Review holds Sumsub review status/answer.
type Review struct {
	ReviewStatus string       `json:"reviewStatus"`
	ReviewResult ReviewAnswer `json:"reviewResult"`
}

// ReviewAnswer is the GREEN/RED decision payload.
type ReviewAnswer struct {
	ReviewAnswer string `json:"reviewAnswer"`
}

// ApplicantByExternalUserID loads an applicant by our user id.
func (c *Client) ApplicantByExternalUserID(ctx context.Context, externalUserID string) (Applicant, error) {
	path := "/resources/applicants/-;externalUserId=" + url.PathEscape(externalUserID) + "/one"
	raw, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return Applicant{}, err
	}
	var out Applicant
	if err := json.Unmarshal(raw, &out); err != nil {
		return Applicant{}, err
	}
	return out, nil
}

// MapKYCStatus converts Sumsub review fields into our kyc_status enum.
func MapKYCStatus(applicant Applicant) string {
	return MapReview(applicant.Review.ReviewResult.ReviewAnswer, applicant.Review.ReviewStatus)
}

// MapReview converts Sumsub reviewAnswer/reviewStatus into our kyc_status enum.
func MapReview(reviewAnswer, reviewStatus string) string {
	answer := strings.ToUpper(strings.TrimSpace(reviewAnswer))
	status := strings.ToLower(strings.TrimSpace(reviewStatus))
	switch {
	case answer == "GREEN":
		return "verified"
	case answer == "RED":
		return "rejected"
	case status == "" || status == "init":
		return "pending"
	default:
		return "pending"
	}
}

func (c *Client) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, reader)
	if err != nil {
		return nil, err
	}
	ts := time.Now().Unix()
	req.Header.Set("X-App-Token", c.cfg.AppToken)
	req.Header.Set("X-App-Access-Ts", strconv.FormatInt(ts, 10))
	req.Header.Set("X-App-Access-Sig", sign(c.cfg.SecretKey, ts, method, path, body))
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("sumsub: %s %s returned %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func sign(secret string, ts int64, method, path string, body []byte) string {
	h := hmac.New(sha256.New, []byte(secret))
	_, _ = h.Write([]byte(strconv.FormatInt(ts, 10) + method + path))
	if len(body) > 0 {
		_, _ = h.Write(body)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// VerifyWebhookDigest checks Sumsub's X-Payload-Digest header when a webhook secret is set.
func VerifyWebhookDigest(secret string, body []byte, digestHeader string) bool {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return true
	}
	digestHeader = strings.TrimSpace(digestHeader)
	if digestHeader == "" {
		return false
	}
	h := hmac.New(sha256.New, []byte(secret))
	_, _ = h.Write(body)
	expected := hex.EncodeToString(h.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(expected)), []byte(strings.ToLower(digestHeader)))
}
