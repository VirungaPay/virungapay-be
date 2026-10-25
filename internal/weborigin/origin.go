// Package weborigin carries the website address that should appear in emailed links.
package weborigin

import (
	"context"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

type ctxKey struct{}

// NewContext stores a website origin, such as https://dev.virungapay.com.
func NewContext(ctx context.Context, origin string) context.Context {
	if origin == "" {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, origin)
}

// From returns the website origin for this request, or fallback when the request did not name one.
func From(ctx context.Context, fallback string) string {
	if ctx != nil {
		if origin, ok := ctx.Value(ctxKey{}).(string); ok && origin != "" {
			return origin
		}
	}
	return strings.TrimRight(fallback, "/")
}

// Middleware keeps an allowed X-App-Origin on the request so email links match the site that sent the signup.
func Middleware(publicURL string, corsOrigins []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if origin := Allowed(c.GetHeader("X-App-Origin"), publicURL, corsOrigins); origin != "" {
			c.Request = c.Request.WithContext(NewContext(c.Request.Context(), origin))
		}
		c.Next()
	}
}

// Allowed returns a website origin that may be written into an email. Anything else is empty.
func Allowed(raw, configured string, corsOrigins []string) string {
	origin, host, ok := clean(raw)
	if !ok || isAPIHost(host) {
		return ""
	}
	if isVirungaSite(host) {
		return origin
	}
	if sameHost(host, configured) || listed(host, corsOrigins) {
		return origin
	}
	return ""
}

func clean(raw string) (origin, host string, ok bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return "", "", false
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", "", false
	}
	host = strings.ToLower(parsed.Hostname())
	if host == "" {
		return "", "", false
	}
	if parsed.Scheme == "http" && host != "localhost" && host != "127.0.0.1" {
		return "", "", false
	}
	return parsed.Scheme + "://" + parsed.Host, host, true
}

func isVirungaSite(host string) bool {
	return host == "virungapay.com" || strings.HasSuffix(host, ".virungapay.com")
}

func isAPIHost(host string) bool {
	return host == "api.virungapay.com" || strings.Contains(host, ".api.virungapay.com") || strings.HasPrefix(host, "api.")
}

func sameHost(host, raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Hostname(), host)
}

func listed(host string, origins []string) bool {
	for _, origin := range origins {
		if sameHost(host, origin) {
			return true
		}
	}
	return false
}
