package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// AuthMode controls how HTTP requests are authenticated.
type AuthMode string

const (
	AuthLocal        AuthMode = "local"
	AuthDisabled     AuthMode = "disabled"
	AuthReverseProxy AuthMode = "reverse_proxy"
)

// Config holds runtime settings for Armarito.
type Config struct {
	Addr               string
	IngressAddr        string
	IngressProxyIP     string
	HAOptionsPath      string
	DBPath             string
	MediaDir           string
	AuthMode           AuthMode
	ReverseProxyHeader string
	BaseURL            string
	Language           string
	Currency           string
	EnergyUnit         string
	DefaultDueSoonDays int
	SessionTTL         time.Duration
	SecureCookies      bool
	AllowedOrigins     []string
	OpenFoodFactsURL   string
	Demo               bool
}

// Default returns sensible defaults populated from environment variables.
func Default() Config {
	dataDir := envStr("ARMARITO_DATA_DIR", "./data")
	dbPath := envStr("ARMARITO_DB_PATH", filepath.Join(dataDir, "armarito.db"))
	mediaDir := envStr("ARMARITO_MEDIA_DIR", filepath.Join(dataDir, "media"))

	mode := AuthMode(strings.ToLower(envStr("ARMARITO_AUTH_MODE", string(AuthLocal))))
	switch mode {
	case AuthLocal, AuthDisabled, AuthReverseProxy:
	default:
		mode = AuthLocal
	}

	var allowedOrigins []string
	if raw := strings.TrimSpace(os.Getenv("ARMARITO_ALLOWED_ORIGINS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				allowedOrigins = append(allowedOrigins, p)
			}
		}
	}

	return Config{
		Addr:               envStr("ARMARITO_ADDR", "127.0.0.1:8080"),
		IngressAddr:        envStr("ARMARITO_INGRESS_ADDR", ""),
		IngressProxyIP:     envStr("ARMARITO_INGRESS_PROXY_IP", "172.30.32.2"),
		HAOptionsPath:      envStr("ARMARITO_HA_OPTIONS", ""),
		DBPath:             dbPath,
		MediaDir:           mediaDir,
		AuthMode:           mode,
		ReverseProxyHeader: envStr("ARMARITO_PROXY_HEADER", "Remote-User"),
		BaseURL:            strings.TrimRight(envStr("ARMARITO_BASE_URL", ""), "/"),
		Language:           strings.ToLower(envStr("ARMARITO_LANGUAGE", "auto")),
		Currency:           envStr("ARMARITO_CURRENCY", "USD"),
		EnergyUnit:         envStr("ARMARITO_ENERGY_UNIT", "kcal"),
		DefaultDueSoonDays: envInt("ARMARITO_DUE_SOON_DAYS", 5),
		SessionTTL:         time.Duration(envInt("ARMARITO_SESSION_TTL_HOURS", 24*30)) * time.Hour,
		SecureCookies:      envBool("ARMARITO_SECURE_COOKIES", false),
		AllowedOrigins:     allowedOrigins,
		OpenFoodFactsURL:   envStr("ARMARITO_OPENFOODFACTS_URL", "https://world.openfoodfacts.org"),
		Demo:               envBool("ARMARITO_DEMO", false),
	}
}

func envStr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func envInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			return b
		}
	}
	return def
}
