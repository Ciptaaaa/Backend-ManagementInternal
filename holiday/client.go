package holiday

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ClientConfig mengatur klien HTTP ke layanan Holiday API.
type ClientConfig struct {
	// BaseURL contoh: http://holidayapi:8080/api/v1
	BaseURL string
	// Timeout per percobaan. Default 5 detik.
	Timeout time.Duration
	// MaxRetry untuk error jaringan/5xx. 0 berarti tanpa retry.
	// Gunakan -1 untuk memakai default (2).
	MaxRetry int
	// Client opsional; dipakai test untuk menyuntikkan transport.
	Client *http.Client
}

// Client membaca data dari layanan Holiday API.
type Client struct {
	baseURL  *url.URL
	client   *http.Client
	timeout  time.Duration
	maxRetry int
}

func NewClient(cfg ClientConfig) (*Client, error) {
	raw := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if raw == "" {
		return nil, fmt.Errorf("HOLIDAY_API_BASE_URL wajib diisi")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("HOLIDAY_API_BASE_URL tidak valid: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("HOLIDAY_API_BASE_URL harus http atau https")
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	// Nilai negatif berarti memakai default; 0 berarti tanpa retry.
	retry := cfg.MaxRetry
	if retry < 0 {
		retry = 2
	}

	client := cfg.Client
	if client == nil {
		client = &http.Client{}
	}

	return &Client{baseURL: u, client: client, timeout: timeout, maxRetry: retry}, nil
}

// apiResponse adalah bentuk respons layanan Holiday API.
type apiResponse struct {
	Success bool              `json:"success"`
	Data    []apiHolidayEntry `json:"data"`
	Meta    struct {
		Total int `json:"total"`
		Year  int `json:"year"`
	} `json:"meta"`
}

type apiHolidayEntry struct {
	ID          any    `json:"id"`
	Date        string `json:"date"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

// FetchYear memanggil /holidays/year/{year} dan memvalidasi isinya.
//
// Parsing bersifat defensif: entri dengan tanggal rusak, tahun berbeda, atau
// nama kosong dilewati (bukan menggagalkan seluruh sinkronisasi), tetapi
// respons kosong dianggap error.
func (c *Client) FetchYear(ctx context.Context, year int) ([]ExternalHoliday, error) {
	endpoint := *c.baseURL
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + fmt.Sprintf("/holidays/year/%d", year)

	var lastErr error
	for attempt := 0; attempt <= c.maxRetry; attempt++ {
		if attempt > 0 {
			// Backoff sederhana: 1s, 2s.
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

// fetchOnce melakukan satu percobaan. retryable menandai error jaringan/5xx.
func (c *Client) fetchOnce(ctx context.Context, endpoint string, year int) (
	entries []ExternalHoliday, retryable bool, err error,
) {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, fmt.Errorf("buat request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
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

	if resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("holiday api status %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("holiday api status %d", resp.StatusCode)
	}

	var parsed apiResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, false, fmt.Errorf("respons bukan JSON valid: %w", err)
	}
	if !parsed.Success {
		return nil, false, fmt.Errorf("holiday api melaporkan success=false")
	}
	if len(parsed.Data) == 0 {
		return nil, false, ErrEmptyResponse
	}

	entries = normalize(parsed.Data, year)
	if len(entries) == 0 {
		return nil, false, fmt.Errorf("tidak ada entri hari libur %d yang valid", year)
	}
	return entries, false, nil
}

// normalize membuang entri tidak valid dan menormalkan tipe.
// Duplikat tanggal diselesaikan dengan memilih NATIONAL.
func normalize(raw []apiHolidayEntry, year int) []ExternalHoliday {
	byDate := make(map[string]ExternalHoliday, len(raw))

	for _, e := range raw {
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

		typ, ok := parseType(e.Type)
		if !ok {
			// Tipe tak dikenal dianggap nasional: lebih aman menganggap
			// hari non-kerja daripada mengabaikannya.
			typ = TypeNational
		}

		key := date.Format("2006-01-02")
		existing, exists := byDate[key]
		if exists && existing.Type == TypeNational {
			continue
		}

		byDate[key] = ExternalHoliday{
			Date:        date,
			Name:        name,
			Type:        typ,
			Description: strings.TrimSpace(e.Description),
		}
	}

	out := make([]ExternalHoliday, 0, len(byDate))
	for _, v := range byDate {
		out = append(out, v)
	}
	// Urutkan agar hasil deterministik (penting untuk test).
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Date.Before(out[j-1].Date); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func parseType(raw string) (Type, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "national":
		return TypeNational, true
	case "collective_leave":
		return TypeCollectiveLeave, true
	default:
		return TypeNational, false
	}
}
