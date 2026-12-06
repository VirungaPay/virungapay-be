package media

import (
	"net/url"
	"strings"

	"virungapay-be/internal/middleware"
)

const MaxExperienceMedia = 5

// AllowedAvatarHost reports whether a stored avatar URL is from Cloudinary (or empty to clear).
func AllowedAvatarHost(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return false
	}
	host := strings.ToLower(parsed.Host)
	return host == "res.cloudinary.com" || strings.HasSuffix(host, ".cloudinary.com")
}

// NormalizeExperienceMedia trims and caps media URLs (max 5). Empty strings are dropped.
func NormalizeExperienceMedia(urls []string) ([]string, error) {
	if urls == nil {
		return []string{}, nil
	}
	out := make([]string, 0, len(urls))
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return nil, middleware.Invalid("invalid_media", "each media item must be an http(s) image URL")
		}
		out = append(out, u)
	}
	if len(out) > MaxExperienceMedia {
		return nil, middleware.Invalid("too_many_media", "experiences can have at most 5 pictures")
	}
	return out, nil
}

// RequireExperienceMediaCount requires at least one picture for submit/publish (max 5 via Normalize).
func RequireExperienceMediaCount(urls []string) error {
	if len(urls) < 1 {
		return middleware.Unprocessable("media_required", "at least 1 picture is required before submit or publish")
	}
	return nil
}
