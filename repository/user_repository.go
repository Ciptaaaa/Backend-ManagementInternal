package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

var ErrNotFound = errors.New("not found")

type ListUsersFilter struct {
	Search string
	Role   *models.Role
	Active *bool
	Page   int
	Limit  int
}

type UserRepository interface {
	Create(ctx context.Context, u *models.User) error
	Update(ctx context.Context, u *models.User) error
	FindByID(ctx context.Context, id uuid.UUID) (*models.User, error)
	FindByEmail(ctx context.Context, email string) (*models.User, error)
	List(ctx context.Context, f ListUsersFilter) ([]models.User, int64, error)
	CountActiveAdmins(ctx context.Context, excludeID *uuid.UUID) (int64, error)
	// LockRoleChanges menahan perubahan role/status admin secara global
	// selama transaksi agar pengecekan MIN_ACTIVE_ADMINS tidak balapan.
	LockRoleChanges(ctx context.Context) error
	SetActive(ctx context.Context, id uuid.UUID, active bool) error
}

type userRepository struct{ db *gorm.DB }

func (r *userRepository) Create(ctx context.Context, u *models.User) error {
	if err := TxFrom(ctx, r.db).Create(u).Error; err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

func (r *userRepository) Update(ctx context.Context, u *models.User) error {
	if err := TxFrom(ctx, r.db).Save(u).Error; err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	return nil
}

func (r *userRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	var u models.User
	err := TxFrom(ctx, r.db).Where("id = ?", id).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user %s: %w", id, err)
	}
	return &u, nil
}

func (r *userRepository) FindByEmail(ctx context.Context, email string) (*models.User, error) {
	var u models.User
	err := TxFrom(ctx, r.db).Where("email = ?", email).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user by email: %w", err)
	}
	return &u, nil
}

func (r *userRepository) List(ctx context.Context, f ListUsersFilter) ([]models.User, int64, error) {
	q := TxFrom(ctx, r.db).Model(&models.User{})
	if f.Search != "" {
		like := "%" + f.Search + "%"
		q = q.Where("name ILIKE ? OR email ILIKE ?", like, like)
	}
	if f.Role != nil {
		q = q.Where("role = ?", *f.Role)
	}
	if f.Active != nil {
		q = q.Where("is_active = ?", *f.Active)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}

	var users []models.User
	err := q.Order("created_at DESC").
		Offset((f.Page - 1) * f.Limit).
		Limit(f.Limit).
		Find(&users).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}
	return users, total, nil
}

func (r *userRepository) CountActiveAdmins(ctx context.Context, excludeID *uuid.UUID) (int64, error) {
	q := TxFrom(ctx, r.db).Model(&models.User{}).
		Where("role = ? AND is_active = ?", models.RoleAdmin, true)
	if excludeID != nil {
		q = q.Where("id <> ?", *excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count active admins: %w", err)
	}
	return count, nil
}

func (r *userRepository) SetActive(ctx context.Context, id uuid.UUID, active bool) error {
	res := TxFrom(ctx, r.db).Model(&models.User{}).
		Where("id = ?", id).
		Update("is_active", active)
	if res.Error != nil {
		return fmt.Errorf("set user active: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// LockRoleChanges memakai advisory lock transaksi (otomatis dilepas saat
// COMMIT/ROLLBACK). Angka kunci bersifat tetap dan tidak boleh bentrok dengan
// advisory lock lain di aplikasi ini.
func (r *userRepository) LockRoleChanges(ctx context.Context) error {
	if err := TxFrom(ctx, r.db).Exec(`SELECT pg_advisory_xact_lock(920001)`).Error; err != nil {
		return fmt.Errorf("lock role changes: %w", err)
	}
	return nil
}
