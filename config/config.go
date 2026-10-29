package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	App      AppConfig
	DB       DBConfig
	JWT      JWTConfig
	CORS     CORSConfig
	Security SecurityConfig
	Storage  StorageConfig
}

type StorageConfig struct {
	Driver   string
	LocalDir string
}

type AppConfig struct {
	Env            string
	Port           string
	Timezone       string
	MinActiveAdmin int
}

type DBConfig struct {
	Host            string
	Port            string
	User            string
	Password        string
	Name            string
	SSLMode         string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

type JWTConfig struct {
	Secret        string
	AccessTTL     time.Duration
	RefreshTTL    time.Duration
	RefreshGrace  time.Duration
	LoginMaxRetry int
	LoginLockout  time.Duration
}

type CORSConfig struct {
	AllowedOrigins []string
}

type SecurityConfig struct {
	RateLimitPerMinute   int
	RefreshRatePerMinute int
}

func Load() (*Config, error) {
	// .env hanya untuk lokal; di production env diinjeksi oleh platform.
	_ = godotenv.Load()

	cfg := &Config{
		App: AppConfig{
			Env:            getEnv("APP_ENV", "development"),
			Port:           getEnv("APP_PORT", "8080"),
			Timezone:       getEnv("APP_TIMEZONE", "Asia/Jakarta"),
			MinActiveAdmin: getEnvInt("MIN_ACTIVE_ADMINS", 2),
		},
		DB: DBConfig{
			Host:            getEnv("DB_HOST", ""),
			Port:            getEnv("DB_PORT", "5432"),
			User:            getEnv("DB_USER", ""),
			Password:        getEnv("DB_PASSWORD", ""),
			Name:            getEnv("DB_NAME", ""),
			SSLMode:         getEnv("DB_SSLMODE", "disable"),
			MaxOpenConns:    getEnvInt("DB_MAX_OPEN_CONNS", 25),
			MaxIdleConns:    getEnvInt("DB_MAX_IDLE_CONNS", 10),
			ConnMaxLifetime: getEnvDuration("DB_CONN_MAX_LIFETIME", time.Hour),
		},
		JWT: JWTConfig{
			Secret:        getEnv("JWT_SECRET", ""),
			AccessTTL:     getEnvDuration("JWT_ACCESS_TTL", 15*time.Minute),
			RefreshTTL:    getEnvDuration("REFRESH_TOKEN_TTL", 168*time.Hour),
			RefreshGrace:  getEnvDuration("REFRESH_GRACE_WINDOW", 60*time.Second),
			LoginMaxRetry: getEnvInt("LOGIN_MAX_ATTEMPTS", 10),
			LoginLockout:  getEnvDuration("LOGIN_LOCK_MINUTES", 15*time.Minute),
		},
		CORS: CORSConfig{
			AllowedOrigins: splitAndTrim(getEnv("CORS_ALLOWED_ORIGINS", "")),
		},
		Security: SecurityConfig{
			RateLimitPerMinute:   getEnvInt("RATE_LIMIT_PER_MINUTE", 5),
			RefreshRatePerMinute: getEnvInt("REFRESH_RATE_LIMIT_PER_MINUTE", 60),
		},
		Storage: StorageConfig{
			Driver:   getEnv("STORAGE_DRIVER", "local"),
			LocalDir: getEnv("STORAGE_LOCAL_DIR", "uploads"),
		},
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) IsProduction() bool {
	return c.App.Env == "production"
}

func (c *Config) validate() error {
	if c.DB.Host == "" {
		return fmt.Errorf("DB_HOST wajib diisi")
	}
	if c.DB.User == "" {
		return fmt.Errorf("DB_USER wajib diisi")
	}
	if c.DB.Name == "" {
		return fmt.Errorf("DB_NAME wajib diisi")
	}
	if len(c.JWT.Secret) < 32 {
		return fmt.Errorf("JWT_SECRET wajib diisi minimal 32 karakter (saat ini %d)", len(c.JWT.Secret))
	}
	if c.App.MinActiveAdmin < 2 {
		return fmt.Errorf("MIN_ACTIVE_ADMINS minimal 2 (saat ini %d)", c.App.MinActiveAdmin)
	}
	if _, err := time.LoadLocation(c.App.Timezone); err != nil {
		return fmt.Errorf("APP_TIMEZONE tidak valid: %w", err)
	}
	if err := validateOrigins(c.CORS.AllowedOrigins, c.IsProduction()); err != nil {
		return err
	}
	return nil
}

func validateOrigins(origins []string, production bool) error {
	if len(origins) == 0 {
		return fmt.Errorf("CORS_ALLOWED_ORIGINS wajib diisi")
	}
	for _, origin := range origins {
		if origin == "*" && production {
			return fmt.Errorf("CORS_ALLOWED_ORIGINS tidak boleh '*' di production")
		}
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return v
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	v, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return v
}

func splitAndTrim(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}
