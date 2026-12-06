// Package config loads process configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config is the process configuration. Database access uses DATABASE_URL only.
type Config struct {
	Port        int
	AppEnv      string
	JWTSecret   string
	CORSOrigins []string
	Database    DatabaseConfig
	Mail        MailConfig
	Staff       StaffConfig
	FX          FXConfig
	Sumsub      SumsubConfig
	Tips         TipsConfig
	Impact       ImpactConfig
	Experiences  ExperiencesConfig
	Cloudinary   CloudinaryConfig
}

// CloudinaryConfig is image upload credentials. Empty values disable uploads.
type CloudinaryConfig struct {
	CloudName string
	APIKey    string
	APISecret string
	Folder    string
}

// ExperiencesConfig is curated experiences / booking simulation settings.
type ExperiencesConfig struct {
	// FXRiskBearer gates who carries FX exposure between wallet charge and USD payable.
	// TODO(fx-risk): product decision — default supplier_usd_fixed for the simulation.
	FXRiskBearer string
	SimFXRate    string // PLACEHOLDER USD/UGX for SimulatedFX
}

// ImpactConfig is impact receipts / donations / share-link settings.
type ImpactConfig struct {
	RoundupMaxMinor   int64  // PLACEHOLDER cap for round-up donations (minor units)
	DisplayUSDRate    string // PLACEHOLDER USD/UGX for display
	ShareRatePerMin   int
	ShareDefaultHours int
}

// TipsConfig is fair-price tipping / payout simulation settings.
// Placeholder defaults are clearly for local demos only.
type TipsConfig struct {
	PIIEncryptionKey    string // 32-byte AES key (raw or base64)
	PayoutWebhookSecret string
	PayoutDelay         time.Duration
	PayoutFailEvery     int
	PayoutFailAlways    bool
	DisplayUSDRate      string // PLACEHOLDER USD/UGX for guide display
	ResolveRatePerMin   int
}

// SumsubConfig is the Sumsub KYC API credentials and verification level.
type SumsubConfig struct {
	AppToken      string
	SecretKey     string
	LevelName     string
	WebhookSecret string
	BaseURL       string
}

// FXConfig is the scheduled USD/UGX quotation check.
// RateURL stays empty until the rate partner is chosen.
type FXConfig struct {
	CheckEveryHours int
	RateURL         string
	RateToken       string
}

// StaffConfig is the local superadmin created at startup when both fields are set.
type StaffConfig struct {
	Name     string
	Email    string
	Password string
}

// MailConfig is Mailjet and the public app origin used in emailed links.
type MailConfig struct {
	APIKey    string
	SecretKey string
	From      string
	PublicURL string
	PWAURL    string
}

// DatabaseConfig is the Postgres pool configuration.
type DatabaseConfig struct {
	URL             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// Load reads .env without overriding variables that are already set.
func Load() (Config, error) {
	_ = godotenv.Load()

	port, err := getenvInt("PORT", 8080)
	if err != nil {
		return Config{}, err
	}
	maxOpen, err := getenvInt("DB_MAX_OPEN_CONNS", 25)
	if err != nil {
		return Config{}, err
	}
	maxIdle, err := getenvInt("DB_MAX_IDLE_CONNS", 5)
	if err != nil {
		return Config{}, err
	}
	lifetime, err := getenvDuration("DB_CONN_MAX_LIFETIME", 30*time.Minute)
	if err != nil {
		return Config{}, err
	}
	checkEvery, err := getenvInt("FX_CHECK_EVERY_HOURS", 6)
	if err != nil {
		return Config{}, err
	}
	if checkEvery < 0 {
		return Config{}, errors.New("FX_CHECK_EVERY_HOURS must be 0 or more")
	}
	rateURL := strings.TrimSpace(os.Getenv("FX_RATE_URL"))
	if rateURL != "" {
		parsed, err := url.ParseRequestURI(rateURL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return Config{}, errors.New("FX_RATE_URL must be an http or https URL")
		}
	}

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	jwtSecret := os.Getenv("JWT_SECRET")
	if strings.TrimSpace(jwtSecret) == "" {
		return Config{}, errors.New("JWT_SECRET is required")
	}
	origins := splitCSV(os.Getenv("CORS_ORIGINS"))
	if len(origins) == 0 {
		return Config{}, errors.New("CORS_ORIGINS is required")
	}
	if maxOpen < 1 {
		return Config{}, errors.New("DB_MAX_OPEN_CONNS must be >= 1")
	}
	if maxIdle < 0 || maxIdle > maxOpen {
		return Config{}, errors.New("DB_MAX_IDLE_CONNS must be between 0 and DB_MAX_OPEN_CONNS")
	}
	payoutDelay, err := getenvDuration("PAYOUT_SIM_DELAY", 0)
	if err != nil {
		return Config{}, err
	}
	failEvery, err := getenvInt("PAYOUT_SIM_FAIL_EVERY", 0)
	if err != nil {
		return Config{}, err
	}
	resolveRate, err := getenvInt("TIP_RESOLVE_RATE_PER_MIN", 30)
	if err != nil {
		return Config{}, err
	}
	roundupMax, err := getenvInt64("IMPACT_ROUNDUP_MAX_MINOR", 2000) // PLACEHOLDER
	if err != nil {
		return Config{}, err
	}
	shareRate, err := getenvInt("IMPACT_SHARE_RATE_PER_MIN", 30)
	if err != nil {
		return Config{}, err
	}
	shareHours, err := getenvInt("IMPACT_SHARE_DEFAULT_HOURS", 24*30)
	if err != nil {
		return Config{}, err
	}

	return Config{
		Port:        port,
		AppEnv:      getenv("APP_ENV", "local"),
		JWTSecret:   jwtSecret,
		CORSOrigins: origins,
		Database: DatabaseConfig{
			URL:             databaseURL,
			MaxOpenConns:    maxOpen,
			MaxIdleConns:    maxIdle,
			ConnMaxLifetime: lifetime,
		},
		Mail: MailConfig{
			APIKey:    os.Getenv("MAILJET_API_KEY"),
			SecretKey: os.Getenv("MAILJET_SECRET_KEY"),
			From:      getenv("MAIL_FROM", "no-reply@virungapay.demo"),
			PublicURL: strings.TrimRight(getenv("APP_PUBLIC_URL", "http://localhost:5173"), "/"),
			PWAURL:    strings.TrimRight(getenv("APP_PWA_URL", "http://localhost:3001"), "/"),
		},
		Staff: StaffConfig{
			Name:     getenv("ADMIN_NAME", "VirungaPay Admin"),
			Email:    strings.TrimSpace(os.Getenv("ADMIN_EMAIL")),
			Password: os.Getenv("ADMIN_PASSWORD"),
		},
		FX: FXConfig{
			CheckEveryHours: checkEvery,
			RateURL:         rateURL,
			RateToken:       strings.TrimSpace(os.Getenv("FX_RATE_TOKEN")),
		},
		Sumsub: SumsubConfig{
			AppToken:      strings.TrimSpace(os.Getenv("SUMSUB_APP_TOKEN")),
			SecretKey:     strings.TrimSpace(os.Getenv("SUMSUB_SECRET_KEY")),
			LevelName:     getenv("SUMSUB_LEVEL_NAME", "basic-kyc-level"),
			WebhookSecret: strings.TrimSpace(os.Getenv("SUMSUB_WEBHOOK_SECRET")),
			BaseURL:       strings.TrimRight(getenv("SUMSUB_BASE_URL", "https://api.sumsub.com"), "/"),
		},
		Tips: TipsConfig{
			// PLACEHOLDER local key — replace before any real MSISDN storage.
			PIIEncryptionKey:    getenv("PII_ENCRYPTION_KEY", "local-dev-pii-key-32-bytes-long!!"),
			PayoutWebhookSecret: getenv("PAYOUT_WEBHOOK_SECRET", "placeholder-payout-webhook-secret"),
			PayoutDelay:         payoutDelay,
			PayoutFailEvery:     failEvery,
			PayoutFailAlways:    strings.EqualFold(strings.TrimSpace(os.Getenv("PAYOUT_SIM_FAIL_ALWAYS")), "true"),
			DisplayUSDRate:      getenv("TIP_DISPLAY_USD_UGX_RATE", "3700"), // PLACEHOLDER
			ResolveRatePerMin:   resolveRate,
		},
		Impact: ImpactConfig{
			RoundupMaxMinor:   roundupMax,
			DisplayUSDRate:    getenv("TIP_DISPLAY_USD_UGX_RATE", "3700"), // PLACEHOLDER
			ShareRatePerMin:   shareRate,
			ShareDefaultHours: shareHours,
		},
		Experiences: ExperiencesConfig{
			// TODO(fx-risk): who carries FX risk between booking and paying the operator in USD.
			FXRiskBearer: getenv("EXPERIENCES_FX_RISK_BEARER", "supplier_usd_fixed"),
			SimFXRate:    getenv("EXPERIENCES_SIM_FX_RATE", "3700"), // PLACEHOLDER
		},
		Cloudinary: CloudinaryConfig{
			CloudName: strings.TrimSpace(os.Getenv("CLOUDINARY_CLOUD_NAME")),
			APIKey:    strings.TrimSpace(os.Getenv("CLOUDINARY_API_KEY")),
			APISecret: strings.TrimSpace(os.Getenv("CLOUDINARY_API_SECRET")),
			Folder:    getenv("CLOUDINARY_FOLDER", "virungapay"),
		},
	}, nil
}

// ExposeDocs reports whether OpenAPI UI should be mounted.
func (c Config) ExposeDocs() bool {
	switch strings.ToLower(c.AppEnv) {
	case "prod", "production":
		return false
	default:
		return true
	}
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getenvInt(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

func getenvInt64(key string, fallback int64) (int64, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

func getenvDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
