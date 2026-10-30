package holiday

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// APIIndonesiaConfig mengatur klien ke API Indonesia (apiindonesia.id).
type APIIndonesiaConfig struct {
	// BaseURL default https://use.apiindonesia.id
	BaseURL string
	// APIKey berformat aip_live_...
	APIKey  string
	Timeout time.Duration
	// MaxRetry untuk error jaringan/5xx. 0 berarti tanpa retry.
	MaxRetry int
	Client   *http.Client
}

// APIIndonesiaClient mengambil hari libur dari API Indonesia.
//
// Endpoint: GET /api/v1/libur?tahun=YYYY dengan header x-api-key.
// Satu request sukses memakai 2 kredit, jadi klien ini HANYA dipanggil dari
// job terjadwal atau aksi admin, tidak pernah dari request pengguna.
type APIIndonesiaClient struct {
	baseURL  *url.URL
	apiKey   string
	client   *http.Client
	timeout  time.Duration
	maxRetry int
}

const defaultAPIIndonesiaBaseURL = "https://use.apiindonesia.id"

func NewAPIIndonesiaClient(cfg APIIndonesiaConfig) (*APIIndonesiaClient, error) {
	raw := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if raw == "" {
		raw = defaultAPIIndonesiaBaseURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("HOLIDAY_API_BASE_URL tidak valid: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, fmt.Errorf("HOLIDAY_API_BASE_URL harus http atau https")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("HOLIDAY_API_KEY wajib diisi untuk provider apiindonesia")
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	retry := cfg.MaxRetry
	if retry < 0 {
		retry = 2
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{}
	}

	return &APIIndonesiaClient{
		baseURL: u, apiKey: strings.TrimSpace(cfg.APIKey),
		client: client, timeout: timeout, maxRetry: retry,
	}, nil
}

// apiIndonesiaEntry adalah satu entri dari endpoint /api/v1/libur.
//
// Perhatikan: date TANPA timezone, type bernilai nasional/keagamaan/cuti_bersama,
// dan cuti bersama ditandai juga oleh is_joint_leave.
type apiIndonesiaEntry struct {
	ID           string `json:"id"`
	Date         string `json:"date"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	IsJointLeave int    `json:"is_joint_leave"`
	Description  any    `json:"description"`
	Year         int    `json:"year"`
	IsActive     int    `json:"is_active"`
}

type apiIndonesiaResponse struct {
	Data  []apiIndonesiaEntry `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// FetchYear mengambil seluruh hari libur satu tahun.
func (c *APIIndonesiaClient) FetchYear(ctx context.Context, year int) ([]ExternalHoliday, error) {
	if year < 1900 || year > 2200 {
		return nil, fmt.Errorf("tahun %d tidak masuk akal", year)
	}

	endpoint := *c.baseURL
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/api/v1/libur"
	q := endpoint.Query()
	q.Set("tahun", strconv.Itoa(year))
	endpoint.RawQuery = q.Encode()

	var lastErr error
	for attempt := 0; attempt <= c.maxRetry; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}

		entries, retryable, err := c.fetchOnce(ctx, endpoint.String(), year)
		if err == nil {
			return entries, nil
		}
		lastErr = err
		if !retryable {
			return nil, err
		}
	}
	return nil, fmt.Errorf("ambil hari libur %d gagal setelah %d percobaan: %w",
		year, c.maxRetry+1, lastErr)
}

func (c *APIIndonesiaClient) fetchOnce(ctx context.Context, endpoint string, year int) (
	entries []ExternalHoliday, retryable bool, err error,
) {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, fmt.Errorf("buat request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("User-Agent", "management-internal-backend/1.0")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("koneksi ke holiday api: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, true, fmt.Errorf("baca respons: %w", err)
	}

	// 402 = kredit habis, 401 = key salah. Keduanya TIDAK boleh diretry
	// karena percobaan gagal tetap tidak memotong kredit, tetapi retry
	// hanya akan memperlambat dan mengulang kesalahan yang sama.
	switch {
	case resp.StatusCode >= 500:
		return nil, true, fmt.Errorf("holiday api status %d", resp.StatusCode)
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, false, fmt.Errorf("API key hari libur ditolak (401): %s", errorMessage(body))
	case resp.StatusCode == http.StatusPaymentRequired:
		return nil, false, fmt.Errorf("kredit API hari libur habis (402): %s", errorMessage(body))
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, true, fmt.Errorf("rate limit hari libur (429)")
	case resp.StatusCode != http.StatusOK:
		return nil, false, fmt.Errorf("holiday api status %d: %s",
			resp.StatusCode, errorMessage(body))
	}

	var parsed apiIndonesiaResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, false, fmt.Errorf("respons bukan JSON valid: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Code != "" {
		return nil, false, fmt.Errorf("holiday api error %s: %s",
			parsed.Error.Code, parsed.Error.Message)
	}
	if len(parsed.Data) == 0 {
		// Respons kosong TIDAK boleh menghapus cache lokal (ARCHITECTURE 5B).
		return nil, false, ErrEmptyResponse
	}

	entries = normalizeAPIIndonesia(parsed.Data, year)
	if len(entries) == 0 {
		return nil, false, fmt.Errorf("tidak ada entri hari libur %d yang valid", year)
	}
	return entries, false, nil
}

// normalizeAPIIndonesia membuang entri nonaktif/rusak dan memetakan tipe.
//
// SEMUA tipe diperlakukan sebagai hari non-kerja. Ini penting: type
// 'keagamaan' pada data 2026 mencakup 13 hari libur nasional (Idul Fitri,
// Natal, Nyepi, dst). Menganggapnya hari kerja akan membuat cuti memotong
// kuota lebih banyak dari seharusnya.
func normalizeAPIIndonesia(raw []apiIndonesiaEntry, year int) []ExternalHoliday {
	byDate := make(map[string]ExternalHoliday, len(raw))

	for _, e := range raw {
		if e.IsActive == 0 {
			continue
		}
		date, err := time.Parse("2006-01-02", strings.TrimSpace(e.Date))
		if err != nil {
			continue
		}
		if date.Year() != year {
			continue
		}
		name := strings.TrimSpace(e.Name)
		if name == "" {
			continue
		}

		key := date.Format("2006-01-02")
		existing, exists := byDate[key]
		// Cuti bersama menang atas nasional pada tanggal yang sama karena
		// kebijakannya bisa berbeda (mis. sebagian perusahaan tetap masuk).
		if exists && existing.Type == TypeCollectiveLeave {
			continue
		}

		byDate[key] = ExternalHoliday{
			Date:        date,
			Name:        name,
			Type:        mapAPIIndonesiaType(e.Type, e.IsJointLeave),
			Description: stringify(e.Description),
		}
	}

	out := make([]ExternalHoliday, 0, len(byDate))
	for _, v := range byDate {
		out = append(out, v)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Date.Before(out[j-1].Date); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// mapAPIIndonesiaType memetakan tipe API ke tipe internal.
// is_joint_leave menjadi penentu utama karena lebih tegas daripada string type.
func mapAPIIndonesiaType(raw string, isJoint int) Type {
	if isJoint == 1 {
		return TypeCollectiveLeave
	}
	if strings.EqualFold(strings.TrimSpace(raw), "cuti_bersama") {
		return TypeCollectiveLeave
	}
	return TypeNational
}

func stringify(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

// errorMessage mengambil pesan error dari envelope API untuk log yang berguna.
func errorMessage(body []byte) string {
	var parsed apiIndonesiaResponse
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Error != nil {
		return parsed.Error.Code + ": " + parsed.Error.Message
	}
	s := strings.TrimSpace(string(body))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
