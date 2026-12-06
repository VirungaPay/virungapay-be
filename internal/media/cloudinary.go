// Package media uploads images to Cloudinary for profiles and experiences.
package media

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	PurposeProfile    = "profile"
	PurposeExperience = "experience"

	MaxProfileBytes    = 2 << 20 // 2 MiB
	MaxExperienceBytes = 4 << 20 // 4 MiB
)

// Config is Cloudinary account credentials.
type Config struct {
	CloudName string
	APIKey    string
	APISecret string
	Folder    string
}

// Enabled reports whether uploads can run.
func (c Config) Enabled() bool {
	return strings.TrimSpace(c.CloudName) != "" &&
		strings.TrimSpace(c.APIKey) != "" &&
		strings.TrimSpace(c.APISecret) != ""
}

// Client talks to Cloudinary's image upload API.
type Client struct {
	cfg    Config
	http   *http.Client
	now    func() time.Time
}

// NewClient builds a Cloudinary upload client.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg: cfg,
		http: &http.Client{Timeout: 60 * time.Second},
		now:  func() time.Time { return time.Now().UTC() },
	}
}

// Result is a successful Cloudinary upload.
type Result struct {
	URL       string
	PublicID  string
	Bytes     int64
	Format    string
	SecureURL string
}

type cloudinaryResponse struct {
	SecureURL string `json:"secure_url"`
	URL       string `json:"url"`
	PublicID  string `json:"public_id"`
	Bytes     int64  `json:"bytes"`
	Format    string `json:"format"`
	Error     *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Upload sends image bytes to Cloudinary under folder.
func (c *Client) Upload(ctx context.Context, filename string, r io.Reader, size int64, folder string) (Result, error) {
	if !c.cfg.Enabled() {
		return Result{}, fmt.Errorf("cloudinary is not configured")
	}
	timestamp := strconv.FormatInt(c.now().Unix(), 10)
	params := map[string]string{
		"folder":    folder,
		"timestamp": timestamp,
	}
	signature := signParams(params, c.cfg.APISecret)

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("api_key", c.cfg.APIKey)
	_ = w.WriteField("timestamp", timestamp)
	_ = w.WriteField("folder", folder)
	_ = w.WriteField("signature", signature)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return Result{}, err
	}
	if _, err := io.Copy(part, r); err != nil {
		return Result{}, err
	}
	if err := w.Close(); err != nil {
		return Result{}, err
	}

	endpoint := fmt.Sprintf("https://api.cloudinary.com/v1_1/%s/image/upload", c.cfg.CloudName)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if size > 0 {
		req.ContentLength = int64(body.Len())
	}

	res, err := c.http.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return Result{}, err
	}
	var parsed cloudinaryResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Result{}, fmt.Errorf("cloudinary: invalid response (%d)", res.StatusCode)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return Result{}, fmt.Errorf("cloudinary: %s", parsed.Error.Message)
	}
	if res.StatusCode >= 300 {
		return Result{}, fmt.Errorf("cloudinary: upload failed (%d)", res.StatusCode)
	}
	url := strings.TrimSpace(parsed.SecureURL)
	if url == "" {
		url = strings.TrimSpace(parsed.URL)
	}
	if url == "" {
		return Result{}, fmt.Errorf("cloudinary: empty url")
	}
	return Result{
		URL:       url,
		SecureURL: url,
		PublicID:  parsed.PublicID,
		Bytes:     parsed.Bytes,
		Format:    parsed.Format,
	}, nil
}

func signParams(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "file" || k == "cloud_name" || k == "resource_type" || k == "api_key" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params[k])
	}
	sum := sha1.Sum([]byte(strings.Join(parts, "&") + secret))
	return hex.EncodeToString(sum[:])
}
