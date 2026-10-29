package services

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

// AuthLookup memenuhi interface middleware.UserLookup: middleware butuh status
// terbaru user agar perubahan is_active/must_change_password langsung berlaku.
type AuthLookup struct {
	users repository.UserRepository
}

func NewAuthLookup(users repository.UserRepository) *AuthLookup {
	return &AuthLookup{users: users}
}

func (l *AuthLookup) LookupForAuth(ctx context.Context, id uuid.UUID) (middleware.AuthUser, error) {
	user, err := l.users.FindByID(ctx, id)
	if err != nil {
		return middleware.AuthUser{}, fmt.Errorf("lookup auth user: %w", err)
	}
	if !user.IsActive {
		return middleware.AuthUser{}, repository.ErrNotFound
	}
	return middleware.AuthUser{
		ID:         user.ID,
		Role:       string(user.Role),
		MustChange: user.MustChangePassword,
	}, nil
}
