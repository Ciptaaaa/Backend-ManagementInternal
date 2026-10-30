package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cloudinary/cloudinary-go/v2"
	"github.com/cloudinary/cloudinary-go/v2/api"
	"github.com/cloudinary/cloudinary-go/v2/api/uploader"
	"github.com/google/uuid"
)

// CloudinaryConfig menampung kredensial Cloudinary. Format URL gabungan
// (cloudinary://key:secret@cloud) dan variabel terpisah sama-sama didukung.
type CloudinaryConfig struct {
	CloudName string
	APIKey    string
	APISecret string
	// Folder adalah prefix public_id, mis. "internal".
	Folder string
}

// ParseCloudinaryURL membaca format cloudinary://<api_key>:<api_secret>@<cloud_name>.
func ParseCloudinaryURL(raw string) (CloudinaryConfig, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return CloudinaryConfig{}, fmt.Errorf("parse CLOUDINARY_URL: %w", err)
	}
	if u.Scheme != "cloudinary" {
		return CloudinaryConfig{}, fmt.Errorf("CLOUDINARY_URL harus berawalan cloudinary://")
	}
	key := u.User.Username()
	secret, _ := u.User.Password()
	cloud := u.Host
	if cloud == "" {
		cloud = strings.TrimPrefix(u.Path, "/")
	}
	if key == "" || secret == "" || cloud == "" {
		return CloudinaryConfig{}, fmt.Errorf("CLOUDINARY_URL harus berisi api_key, api_secret, dan cloud_name")
	}
	return CloudinaryConfig{CloudName: cloud, APIKey: key, APISecret: secret}, nil
}

// CloudinaryStorage menyimpan lampiran sebagai aset authenticated sehingga
// tidak ada URL publik yang bisa dibuka langsung. Client tidak pernah menerima
// URL Cloudinary; unduhan selalu lewat backend (RULES 6).
type CloudinaryStorage struct {
	cld    *cloudinary.Cloudinary
	folder string
}

func NewCloudinaryStorage(cfg CloudinaryConfig) (*CloudinaryStorage, error) {
	if cfg.CloudName == "" || cfg.APIKey == "" || cfg.APISecret == "" {
		return nil, fmt.Errorf("kredensial Cloudinary tidak lengkap")
	}
	cld, err := cloudinary.NewFromParams(cfg.CloudName, cfg.APIKey, cfg.APISecret)
	if err != nil {
		return nil, fmt.Errorf("init cloudinary: %w", err)
	}
	return &CloudinaryStorage{cld: cld, folder: strings.Trim(strings.TrimSpace(cfg.Folder), "/")}, nil
}

func (c *CloudinaryStorage) Upload(ctx context.Context, in UploadInput) (UploadResult, error) {
	img, err := ValidateImage(in.Data)
	if err != nil {
		return UploadResult{}, err
	}

	publicID := strings.Trim(strings.TrimSpace(in.Folder), "/")
	if c.folder != "" {
		publicID = c.folder + "/" + publicID
	}
	publicID += "/" + randomID()

	// Tipe authenticated: URL mentah tidak dapat dibuka tanpa signature.
	_, err = c.cld.Upload.Upload(ctx, bytes.NewReader(in.Data), uploader.UploadParams{
		PublicID:     publicID,
		ResourceType: "image",
		Type:         "authenticated",
	})
	if err != nil {
		return UploadResult{}, fmt.Errorf("cloudinary upload: %w", err)
	}

	return UploadResult{
		PublicID:     publicID,
		ResourceType: "image",
		SizeBytes:    img.Size,
		Width:        img.Width,
		Height:       img.Height,
		SHA256:       img.SHA256,
		MimeType:     img.MimeType,
	}, nil
}

func (c *CloudinaryStorage) Open(ctx context.Context, ref FileRef) (io.ReadCloser, FileMeta, error) {
	// Signed URL berumur pendek, hanya dipakai backend untuk mengambil file
	// lalu diteruskan ke client. Client tidak pernah melihat URL ini.
	expires := time.Now().Add(5 * time.Minute)
	link, err := c.cld.Upload.PrivateDownloadURL(uploader.PrivateDownloadURLParams{
		PublicID:     ref.PublicID,
		ResourceType: api.Image,
		DeliveryType: "authenticated",
		ExpiresAt:    &expires,
	})
	if err != nil {
		return nil, FileMeta{}, fmt.Errorf("cloudinary sign url: %w", err)
	}
	return newHTTPStream(ctx, link)
}

func (c *CloudinaryStorage) Delete(ctx context.Context, ref FileRef) error {
	_, err := c.cld.Upload.Destroy(ctx, uploader.DestroyParams{
		PublicID:     ref.PublicID,
		ResourceType: ref.ResourceType,
		Type:         "authenticated",
		Invalidate:   boolPtr(true),
	})
	if err != nil {
		return fmt.Errorf("cloudinary delete: %w", err)
	}
	return nil
}

func boolPtr(b bool) *bool { return &b }

// randomID menghasilkan nama acak untuk public_id sehingga tidak bisa ditebak.
func randomID() string { return uuid.NewString() }

// httpStream membaca file dari signed URL Cloudinary. Close wajib juga
// melepas cancel context agar timer timeout tidak bocor.
type httpStream struct {
	body   io.ReadCloser
	cancel context.CancelFunc
}

func (s *httpStream) Read(p []byte) (int, error) { return s.body.Read(p) }

func (s *httpStream) Close() error {
	err := s.body.Close()
	s.cancel()
	return err
}

// newHTTPStream membuka signed URL. Timeout dibatasi agar request tidak
// menggantung bila Cloudinary lambat.
func newHTTPStream(parent context.Context, rawURL string) (io.ReadCloser, FileMeta, error) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, FileMeta{}, fmt.Errorf("cloudinary request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		return nil, FileMeta{}, fmt.Errorf("cloudinary fetch: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, FileMeta{}, fmt.Errorf("cloudinary fetch status %d", resp.StatusCode)
	}
	return &httpStream{body: resp.Body, cancel: cancel}, FileMeta{
		MimeType: contentType(resp.Header.Get("Content-Type")),
		Size:     resp.ContentLength,
	}, nil
}

// contentType memakai header hanya bila itu gambar; selain itu kembali ke
// nilai aman agar client tidak salah menafsirkan tipe file.
func contentType(raw string) string {
	if raw == "image/png" || raw == "image/jpeg" {
		return raw
	}
	return "application/octet-stream"
}
