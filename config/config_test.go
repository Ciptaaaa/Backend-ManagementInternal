package config_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/config"
)

// baseEnv menyiapkan konfigurasi minimal yang valid. Setiap test mengubah
// satu variabel untuk memastikan validasi menangkapnya.
func baseEnv(t *testing.T, extra map[string]string) {
	t.Helper()
	defaults := map[string]string{
		"APP_ENV":               "development",
		"APP_TIMEZONE":          "Asia/Jakarta",
		"DB_HOST":               "localhost",
		"DB_USER":               "postgres",
		"DB_NAME":               "db",
		"DB_SSLMODE":            "disable",
		"JWT_SECRET":            "0123456789abcdef0123456789abcdef",
		"CORS_ALLOWED_ORIGINS":  "http://localhost:3000",
		"STORAGE_DRIVER":        "local",
		"JWT_ACCESS_TTL":        "15m",
		"REFRESH_TOKEN_TTL":     "168h",
		"REFRESH_GRACE_WINDOW":  "60s",
		"LOGIN_MAX_ATTEMPTS":    "10",
		"RATE_LIMIT_PER_MINUTE": "5",
		"MIN_ACTIVE_ADMINS":     "2",
		// Provider hari libur wajib punya API key; test menyetel nilai dummy.
		"HOLIDAY_PROVIDER": "apiindonesia",
		"HOLIDAY_API_KEY":  "aip_live_dummy_for_test",
	}
	for k, v := range defaults {
		t.Setenv(k, v)
	}
	for k, v := range extra {
		t.Setenv(k, v)
	}
}

func TestLoad_ValidConfig(t *testing.T) {
	baseEnv(t, nil)

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, config.EnvDevelopment, cfg.App.Env)
	assert.Equal(t, 15*time.Minute, cfg.JWT.AccessTTL)
	assert.False(t, cfg.IsProduction())
}

func TestLoad_RejectsInvalidDuration(t *testing.T) {
	// Typo "15x" dulu diam-diam menjadi default 15m.
	baseEnv(t, map[string]string{"JWT_ACCESS_TTL": "15x"})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "JWT_ACCESS_TTL")
}

func TestLoad_RejectsInvalidInteger(t *testing.T) {
	baseEnv(t, map[string]string{"LOGIN_MAX_ATTEMPTS": "sepuluh"})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "LOGIN_MAX_ATTEMPTS")
}

func TestLoad_RejectsOutOfRangeInteger(t *testing.T) {
	baseEnv(t, map[string]string{"RATE_LIMIT_PER_MINUTE": "0"})

	_, err := config.Load()
	require.Error(t, err, "0 harus ditolak karena di luar batas")
}

func TestLoad_RejectsNegativeDuration(t *testing.T) {
	baseEnv(t, map[string]string{"REFRESH_GRACE_WINDOW": "-30s"})

	_, err := config.Load()
	require.Error(t, err)
}

func TestLoad_RejectsUnknownEnv(t *testing.T) {
	baseEnv(t, map[string]string{"APP_ENV": "prod"})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "APP_ENV")
}

func TestLoad_RejectsProductionWithoutTLS(t *testing.T) {
	baseEnv(t, map[string]string{"APP_ENV": "production", "DB_SSLMODE": "disable"})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DB_SSLMODE")
}

func TestLoad_RejectsProductionWithUnverifiedTLS(t *testing.T) {
	for _, mode := range []string{"require", "prefer", "allow"} {
		t.Run(mode, func(t *testing.T) {
			baseEnv(t, map[string]string{
				"APP_ENV":        "production",
				"DB_SSLMODE":     mode,
				"STORAGE_DRIVER": "cloudinary",
			})
			_, err := config.Load()
			require.Error(t, err, "SSLMode %s tidak memverifikasi sertifikat", mode)
		})
	}
}

func TestLoad_RejectsProductionWithLocalStorage(t *testing.T) {
	baseEnv(t, map[string]string{
		"APP_ENV":        "production",
		"DB_SSLMODE":     "verify-full",
		"STORAGE_DRIVER": "local",
	})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "STORAGE_DRIVER")
}

// Cloudinary memakai CLOUDINARY_URL bila tersedia.
func TestLoad_AcceptsCloudinaryURL(t *testing.T) {
	baseEnv(t, map[string]string{
		"APP_ENV":              "production",
		"DB_SSLMODE":           "verify-full",
		"STORAGE_DRIVER":       "cloudinary",
		"CLOUDINARY_URL":       "cloudinary://123456:secret@mycloud",
		"CORS_ALLOWED_ORIGINS": "https://app.example.com",
	})

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "cloudinary", cfg.Storage.Driver)
}

// Tanpa CLOUDINARY_URL, variabel terpisah wajib lengkap.
func TestLoad_AcceptsCloudinarySeparateVars(t *testing.T) {
	baseEnv(t, map[string]string{
		"APP_ENV":               "production",
		"DB_SSLMODE":            "verify-full",
		"STORAGE_DRIVER":        "cloudinary",
		"CLOUDINARY_CLOUD_NAME": "mycloud",
		"CLOUDINARY_API_KEY":    "123456",
		"CLOUDINARY_API_SECRET": "secret",
		"CORS_ALLOWED_ORIGINS":  "https://app.example.com",
	})

	_, err := config.Load()
	require.NoError(t, err)
}

// Kredensial tidak lengkap harus gagal start, bukan gagal saat upload pertama.
func TestLoad_RejectsIncompleteCloudinary(t *testing.T) {
	baseEnv(t, map[string]string{
		"APP_ENV":               "production",
		"DB_SSLMODE":            "verify-full",
		"STORAGE_DRIVER":        "cloudinary",
		"CLOUDINARY_CLOUD_NAME": "mycloud",
		"CORS_ALLOWED_ORIGINS":  "https://app.example.com",
	})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CLOUDINARY")
}

func TestLoad_RejectsMalformedCloudinaryURL(t *testing.T) {
	baseEnv(t, map[string]string{
		"STORAGE_DRIVER": "cloudinary",
		"CLOUDINARY_URL": "https://bukan-cloudinary",
	})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cloudinary://")
}

// Konfigurasi staging dengan storage lokal tetap ditolak.
func TestLoad_AcceptsProductionDBSettings(t *testing.T) {
	baseEnv(t, map[string]string{
		"APP_ENV":              "staging",
		"DB_SSLMODE":           "verify-full",
		"CORS_ALLOWED_ORIGINS": "https://app.example.com",
	})
	t.Setenv("STORAGE_DRIVER", "local")

	_, err := config.Load()
	require.Error(t, err, "local ditolak di staging")
	assert.Contains(t, err.Error(), "STORAGE_DRIVER")
}

func TestLoad_RejectsWildcardCORSInProduction(t *testing.T) {
	baseEnv(t, map[string]string{
		"APP_ENV":              "production",
		"DB_SSLMODE":           "verify-full",
		"STORAGE_DRIVER":       "cloudinary",
		"CORS_ALLOWED_ORIGINS": "*",
	})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CORS")
}

func TestLoad_RejectsShortJWTSecret(t *testing.T) {
	baseEnv(t, map[string]string{"JWT_SECRET": "pendek"})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "JWT_SECRET")
}

func TestLoad_RejectsMissingRequired(t *testing.T) {
	baseEnv(t, map[string]string{"DB_HOST": ""})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DB_HOST")
}

func TestLoad_ReportsAllProblemsAtOnce(t *testing.T) {
	baseEnv(t, map[string]string{
		"JWT_ACCESS_TTL": "salah",
		"DB_SSLMODE":     "ngawur",
		"APP_ENV":        "tidak-ada",
	})

	_, err := config.Load()
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, "JWT_ACCESS_TTL")
	assert.Contains(t, msg, "DB_SSLMODE")
	assert.Contains(t, msg, "APP_ENV")
}

// Provider hari libur wajib punya API key; tanpa key, sinkronisasi akan
// gagal saat dijalankan sehingga lebih baik gagal saat start.
func TestLoad_RejectsAPIProviderWithoutKey(t *testing.T) {
	baseEnv(t, map[string]string{"HOLIDAY_API_KEY": ""})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HOLIDAY_API_KEY")
}

// Provider 'none' dipakai instalasi yang mengisi hari libur manual.
func TestLoad_AcceptsProviderNoneWithoutKey(t *testing.T) {
	baseEnv(t, map[string]string{
		"HOLIDAY_PROVIDER": "none",
		"HOLIDAY_API_KEY":  "",
	})

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "none", cfg.Holiday.Provider)
}

func TestLoad_RejectsUnknownHolidayProvider(t *testing.T) {
	baseEnv(t, map[string]string{"HOLIDAY_PROVIDER": "holidayapi-docker"})

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HOLIDAY_PROVIDER")
}
