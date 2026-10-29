package repository

import (
	"context"

	"gorm.io/gorm"
)

type Repos struct {
	DB           *gorm.DB
	Tx           TxManager
	User         UserRepository
	RefreshToken RefreshTokenRepository
	AuditLog     AuditLogRepository
}

func New(db *gorm.DB) *Repos {
	tx := &txManager{db: db}
	return &Repos{
		DB:           db,
		Tx:           tx,
		User:         &userRepository{db: db},
		RefreshToken: &refreshTokenRepository{db: db},
		AuditLog:     &auditLogRepository{db: db},
	}
}

// TxManager menjalankan beberapa repository dalam satu transaction.
// Repository memakai DB() sehingga otomatis ikut transaction aktif.
type TxManager interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type txManager struct {
	db *gorm.DB
}

func (t *txManager) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return t.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := context.WithValue(ctx, txKey{}, tx)
		return fn(txCtx)
	})
}

// TxFrom mengembalikan *gorm.DB aktif (transaction atau DB biasa).
func TxFrom(ctx context.Context, fallback *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return fallback.WithContext(ctx)
}

type txKey struct{}
