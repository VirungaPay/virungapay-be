package media

import (
	"context"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/rs/zerolog"

	"virungapay-be/internal/auth"
	"virungapay-be/internal/middleware"
)

var allowedMIME = map[string]bool{
	"image/jpeg": true,
	"image/jpg":  true,
	"image/png":  true,
	"image/webp": true,
}

// Service validates and uploads images.
type Service struct {
	client *Client
	cfg    Config
}

// NewService builds the media service.
func NewService(client *Client, cfg Config) *Service {
	return &Service{client: client, cfg: cfg}
}

// UploadResponse is returned to clients.
type UploadResponse struct {
	URL     string `json:"url"`
	Bytes   int64  `json:"bytes"`
	Purpose string `json:"purpose"`
	Stub    bool   `json:"stub"`
}

// UploadFile validates purpose/size/MIME and uploads to Cloudinary.
func (s *Service) UploadFile(ctx context.Context, userID, role, purpose, filename string, r io.Reader, size int64, contentType string) (UploadResponse, error) {
	if !s.cfg.Enabled() {
		return UploadResponse{}, middleware.Unavailable("upload_not_configured", "image upload is not configured")
	}
	purpose = strings.ToLower(strings.TrimSpace(purpose))
	if purpose == "" {
		purpose = PurposeExperience
	}
	maxBytes, folderSuffix, err := purposeLimits(purpose)
	if err != nil {
		return UploadResponse{}, err
	}
	if !canUpload(role) {
		return UploadResponse{}, middleware.Forbidden("forbidden", "you cannot upload images here")
	}
	if size <= 0 {
		return UploadResponse{}, middleware.Invalid("invalid_request", "file is required")
	}
	if size > maxBytes {
		return UploadResponse{}, middleware.Invalid("file_too_large", maxSizeMessage(purpose))
	}
	ctype := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if ctype == "" || ctype == "application/octet-stream" {
		ctype = sniffMIME(filename)
	}
	if !allowedMIME[ctype] {
		return UploadResponse{}, middleware.Invalid("invalid_file_type", "use a JPEG, PNG, or WebP image")
	}
	base := strings.Trim(s.cfg.Folder, "/")
	if base == "" {
		base = "virungapay"
	}
	folder := path.Join(base, folderSuffix, sanitizeID(userID))
	name := strings.TrimSpace(filename)
	if name == "" {
		name = "upload.jpg"
	}
	limited := io.LimitReader(r, maxBytes+1)
	buf := &countReader{r: limited}
	result, err := s.client.Upload(ctx, name, buf, size, folder)
	if err != nil {
		zerolog.Ctx(ctx).Error().Err(err).Str("purpose", purpose).Msg("cloudinary upload failed")
		return UploadResponse{}, middleware.Unavailable("upload_failed", "image could not be uploaded")
	}
	if buf.n > maxBytes {
		return UploadResponse{}, middleware.Invalid("file_too_large", maxSizeMessage(purpose))
	}
	bytes := result.Bytes
	if bytes == 0 {
		bytes = buf.n
	}
	return UploadResponse{URL: result.SecureURL, Bytes: bytes, Purpose: purpose, Stub: false}, nil
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func purposeLimits(purpose string) (max int64, folder string, err error) {
	switch purpose {
	case PurposeProfile:
		return MaxProfileBytes, "profiles", nil
	case PurposeExperience:
		return MaxExperienceBytes, "experiences", nil
	default:
		return 0, "", middleware.Invalid("invalid_purpose", "purpose must be profile or experience")
	}
}

func maxSizeMessage(purpose string) string {
	if purpose == PurposeProfile {
		return "profile pictures must be 2 MB or smaller"
	}
	return "experience pictures must be 4 MB or smaller"
}

func canUpload(role string) bool {
	switch role {
	case auth.RoleTourist, auth.RoleGuide, auth.RoleOperatorOwner, auth.RoleForexBureauOwner,
		auth.RoleVAOps, auth.RoleVAFinance, auth.RoleVASuperadmin:
		return true
	default:
		return false
	}
}

func sniffMIME(filename string) string {
	ext := strings.ToLower(path.Ext(filename))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return ""
	}
}

func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "anon"
	}
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "anon"
	}
	return out
}

// DetectContentType peeks at the start of a file when the client omits Content-Type.
func DetectContentType(sample []byte) string {
	return http.DetectContentType(sample)
}
