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
	Holiday  HolidayConfig
}

type AppConfig struct {
	Env            string
	Port           string
	Timezone       string
	MinActiveAdmin int
	TrustedProxies []string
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
	RateLimitMaxKeys     int
}

type StorageConfig struct {
	Driver   string
	LocalDir string
	// CloudinaryURL berformat cloudinary://<key>:<secret>@<cloud>.
	CloudinaryURL string
	// Variabel terpisah; dipakai bila CloudinaryURL kosong.
	CloudinaryCloud  string
	CloudinaryKey    string
	CloudinarySecret string
	// CloudinaryFolder adalah prefix public_id, mis. "internal".
	CloudinaryFolder string
}

// HolidayConfig mengatur sumber data hari libur. Provider HANYA dipanggil oleh
// job terjadwal atau aksi admin; request pengguna selalu membaca cache lokal.
type HolidayConfig struct {
	Provider string
	BaseURL  string
	APIKey   string
	Timeout  time.Duration
}

const (
	EnvDevelopment = "development"
	EnvStaging     = "staging"
	EnvProduction  = "production"
)

var validEnvs = map[string]bool{
	EnvDevelopment: true,
	EnvStaging:     true,
	EnvProduction:  true,
}

var validSSLMode = map[string]bool{
	"disable": true, "allow": true, "prefer": true,
	"require": true, "verify-ca": true, "verify-full": true,
}

// loader mengumpulkan error konfigurasi agar semua masalah terlihat sekaligus
// dan aplikasi gagal start, bukan diam-diam memakai nilai default.
type loader struct {
	errs []string
}

func (l *loader) fail(format string, args ...any) {
	l.errs = append(l.errs, fmt.Sprintf(format, args...))
}

// str membaca env dan memakai fallback bila variabel tidak diset ATAU kosong.
// Env kosong (mis. STORAGE_LOCAL_DIR=) tidak boleh menjadi nilai kosong karena
// sistem akan memakai direktori kerja proses sebagai lokasi penyimpanan.
func (l *loader) str(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// required mengembalikan nilai apa adanya; kosong dicatat sebagai error.
func (l *loader) required(key string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		l.fail("%s wajib diisi", key)
	}
	return v
}

// integer membaca nilai bulat. Nilai yang tidak bisa diparse adalah ERROR,
// bukan alasan untuk memakai default diam-diam.
func (l *loader) integer(key string, fallback, min, max int) int {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		l.fail("%s harus berupa angka bulat (diterima: %q)", key, raw)
		return fallback
	}
	if v < min || v > max {
		l.fail("%s harus di antara %d dan %d (diterima: %d)", key, min, max, v)
	}
	return v
}

// duration membaca durasi Go (mis. 15m, 168h). Typo seperti "15x" gagal start.
func (l *loader) duration(key string, fallback, min, max time.Duration) time.Duration {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	v, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		l.fail("%s bukan durasi yang valid, contoh 15m atau 168h (diterima: %q)", key, raw)
		return fallback
	}
	if v < min || v > max {
		l.fail("%s harus di antara %s dan %s (diterima: %s)", key, min, max, v)
	}
	return v
}

// oneOf memvalidasi nilai enum.
func (l *loader) oneOf(key, fallback string, allowed map[string]bool) string {
	v := strings.ToLower(l.str(key, fallback))
	if !allowed[v] {
		l.fail("%s harus salah satu dari %s (diterima: %q)", key, keysOf(allowed), v)
	}
	return v
}

func keysOf(m map[string]bool) string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return strings.Join(out, ", ")
}

func Load() (*Config, error) {
	// .env hanya untuk lokal; di production env diinjeksi oleh platform.
	_ = godotenv.Load()

	l := &loader{}
	cfg := &Config{
		App: AppConfig{
			Env:            l.oneOf("APP_ENV", EnvDevelopment, validEnvs),
			Port:           l.str("APP_PORT", "8080"),
			Timezone:       l.str("APP_TIMEZONE", "Asia/Jakarta"),
			MinActiveAdmin: l.integer("MIN_ACTIVE_ADMINS", 2, 2, 100),
			TrustedProxies: splitAndTrim(l.str("TRUSTED_PROXIES", "")),
		},
		DB: DBConfig{
			Host:            l.required("DB_HOST"),
			Port:            l.str("DB_PORT", "5432"),
			User:            l.required("DB_USER"),
			Password:        l.str("DB_PASSWORD", ""),
			Name:            l.required("DB_NAME"),
			SSLMode:         l.oneOf("DB_SSLMODE", "disable", validSSLMode),
			MaxOpenConns:    l.integer("DB_MAX_OPEN_CONNS", 25, 1, 1000),
			MaxIdleConns:    l.integer("DB_MAX_IDLE_CONNS", 10, 1, 1000),
			ConnMaxLifetime: l.duration("DB_CONN_MAX_LIFETIME", time.Hour, time.Minute, 24*time.Hour),
		},
		JWT: JWTConfig{
			Secret:        l.required("JWT_SECRET"),
			AccessTTL:     l.duration("JWT_ACCESS_TTL", 15*time.Minute, time.Minute, 24*time.Hour),
			RefreshTTL:    l.duration("REFRESH_TOKEN_TTL", 168*time.Hour, time.Hour, 90*24*time.Hour),
			RefreshGrace:  l.duration("REFRESH_GRACE_WINDOW", 60*time.Second, time.Second, 10*time.Minute),
			LoginMaxRetry: l.integer("LOGIN_MAX_ATTEMPTS", 10, 1, 100),
			LoginLockout:  l.duration("LOGIN_LOCK_MINUTES", 15*time.Minute, time.Minute, 24*time.Hour),
		},
		CORS: CORSConfig{
			AllowedOrigins: splitAndTrim(l.str("CORS_ALLOWED_ORIGINS", "")),
		},
		Security: SecurityConfig{
			RateLimitPerMinute:   l.integer("RATE_LIMIT_PER_MINUTE", 5, 1, 10_000),
			RefreshRatePerMinute: l.integer("REFRESH_RATE_LIMIT_PER_MINUTE", 60, 1, 10_000),
			RateLimitMaxKeys:     l.integer("RATE_LIMIT_MAX_KEYS", 10_000, 100, 1_000_000),
		},
		Storage: StorageConfig{
			Driver:           l.oneOf("STORAGE_DRIVER", "local", map[string]bool{"local": true, "cloudinary": true}),
			LocalDir:         l.str("STORAGE_LOCAL_DIR", "uploads"),
			CloudinaryURL:    l.str("CLOUDINARY_URL", ""),
			CloudinaryCloud:  l.str("CLOUDINARY_CLOUD_NAME", ""),
			CloudinaryKey:    l.str("CLOUDINARY_API_KEY", ""),
			CloudinarySecret: l.str("CLOUDINARY_API_SECRET", ""),
			CloudinaryFolder: l.str("STORAGE_FOLDER", ""),
		},
		Holiday: HolidayConfig{
			Provider: l.oneOf("HOLIDAY_PROVIDER", "apiindonesia",
				map[string]bool{"apiindonesia": true, "none": true}),
			BaseURL: l.str("HOLIDAY_API_BASE_URL", "https://use.apiindonesia.id"),
			APIKey:  l.str("HOLIDAY_API_KEY", ""),
			Timeout: l.duration("HOLIDAY_API_TIMEOUT", 10*time.Second, time.Second, 2*time.Minute),
		},
	}

	if cfg.Storage.Driver == "cloudinary" {
		if err := cfg.Storage.validateCloudinary(); err != nil {
			l.fail("%s", err.Error())
		}
	}

	// Provider hari libur membutuhkan API key. Tanpa key, sinkronisasi akan
	// gagal saat dijalankan, jadi lebih baik gagal saat start.
	if cfg.Holiday.Provider == "apiindonesia" && cfg.Holiday.APIKey == "" {
		l.fail("HOLIDAY_API_KEY wajib diisi bila HOLIDAY_PROVIDER=apiindonesia")
	}

	if err := cfg.validate(); err != nil {
		l.fail("%s", err.Error())
	}

	if len(l.errs) > 0 {
		return nil, fmt.Errorf("konfigurasi tidak valid:\n  - %s", strings.Join(l.errs, "\n  - "))
	}
	return cfg, nil
}

func (c *Config) IsProduction() bool {
	return c.App.Env == EnvProduction
}

// IsProductionLike mencakup staging karena keduanya harus memakai TLS DB.
func (c *Config) IsProductionLike() bool {
	return c.App.Env == EnvProduction || c.App.Env == EnvStaging
}

func (c *Config) validate() error {
	var problems []string

	if len(c.JWT.Secret) < 32 {
		problems = append(problems, fmt.Sprintf(
			"JWT_SECRET minimal 32 karakter (saat ini %d)", len(c.JWT.Secret)))
	}
	if _, err := time.LoadLocation(c.App.Timezone); err != nil {
		problems = append(problems, fmt.Sprintf("APP_TIMEZONE tidak valid (%q)", c.App.Timezone))
	}
	if err := validateOrigins(c.CORS.AllowedOrigins, c.IsProduction()); err != nil {
		problems = append(problems, err.Error())
	}
	if err := validateDBSecurity(c); err != nil {
		problems = append(problems, err.Error())
	}

	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "; "))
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

// validateDBSecurity menolak konfigurasi yang tidak aman untuk staging dan
// production: koneksi DB tanpa TLS atau tanpa verifikasi sertifikat.
func validateDBSecurity(c *Config) error {
	if !c.IsProductionLike() {
		return nil
	}
	if c.DB.SSLMode == "disable" {
		return fmt.Errorf("DB_SSLMODE tidak boleh 'disable' di %s; gunakan verify-full", c.App.Env)
	}
	if c.DB.SSLMode == "require" || c.DB.SSLMode == "prefer" || c.DB.SSLMode == "allow" {
		return fmt.Errorf("DB_SSLMODE=%s tidak memverifikasi sertifikat; gunakan verify-full di %s",
			c.DB.SSLMode, c.App.Env)
	}
	if c.Storage.Driver == "local" {
		return fmt.Errorf("STORAGE_DRIVER=local tidak persisten di %s; gunakan cloudinary", c.App.Env)
	}
	return nil
}

// validateCloudinary memastikan kredensial tersedia. CLOUDINARY_URL dipakai
// bila ada (format cloudinary://key:secret@cloud); jika tidak, variabel
// terpisah wajib lengkap.
func (s *StorageConfig) validateCloudinary() error {
	if s.CloudinaryURL != "" {
		if !strings.HasPrefix(s.CloudinaryURL, "cloudinary://") {
			return fmt.Errorf("CLOUDINARY_URL harus berawalan cloudinary://")
		}
		return nil
	}
	if s.CloudinaryCloud == "" || s.CloudinaryKey == "" || s.CloudinarySecret == "" {
		return fmt.Errorf("CLOUDINARY_URL atau CLOUDINARY_CLOUD_NAME/API_KEY/API_SECRET wajib diisi " +
			"bila STORAGE_DRIVER=cloudinary")
	}
	return nil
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
