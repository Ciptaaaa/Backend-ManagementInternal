package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// RateLimitRepository menyimpan hitungan percobaan lintas proses, sehingga
// batas tetap berlaku ketika beberapa instance aplikasi berjalan bersamaan.
type RateLimitRepository interface {
	// Hit menambah satu percobaan dan mengembalikan jumlah percobaan pada
	// jendela yang sama. Nilai lebih dari limit berarti permintaan ditolak.
	Hit(ctx context.Context, scope, key string, window time.Duration) (int, error)
	// Sweep membuang jendela yang sudah lewat agar tabel tidak tumbuh.
	Sweep(ctx context.Context, olderThan time.Time) (int64, error)
}

type rateLimitRepository struct{ db *gorm.DB }

func (r *rateLimitRepository) Hit(ctx context.Context, scope, key string, window time.Duration) (int, error) {
	secs := int(window.Seconds())
	if secs < 1 {
		secs = 1
	}

	// Satu INSERT ... ON CONFLICT DO UPDATE membuat kenaikan counter atomik.
	// Tanpa itu, dua instance bisa membaca nilai yang sama lalu sama-sama
	// menulis hitungan yang tidak bertambah dua kali.
	var hits int
	err := TxFrom(ctx, r.db).Raw(`
		INSERT INTO rate_limit_hits (scope, key, window_start, hits)
		VALUES (?, ?, to_timestamp(floor(extract(epoch FROM now()) / ?) * ?), 1)
		ON CONFLICT (scope, key, window_start)
		DO UPDATE SET hits = rate_limit_hits.hits + 1
		RETURNING hits`,
		scope, key, secs, secs).Scan(&hits).Error
	if err != nil {
		return 0, fmt.Errorf("rate limit hit: %w", err)
	}
	return hits, nil
}

func (r *rateLimitRepository) Sweep(ctx context.Context, olderThan time.Time) (int64, error) {
	res := TxFrom(ctx, r.db).Exec(`DELETE FROM rate_limit_hits WHERE window_start < ?`, olderThan)
	if res.Error != nil {
		return 0, fmt.Errorf("rate limit sweep: %w", res.Error)
	}
	return res.RowsAffected, nil
}
