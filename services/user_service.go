package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/dto"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

type UserService struct {
	users     repository.UserRepository
	tokens    repository.RefreshTokenRepository
	leaveReqs repository.LeaveRequestRepository
	reimbs    repository.ReimbursementRepository
	tx        repository.TxManager
	audit     *AuditService
	clock     Clock
	minAdmin  int
}

type UserDeps struct {
	Users     repository.UserRepository
	Tokens    repository.RefreshTokenRepository
	LeaveReqs repository.LeaveRequestRepository
	Reimbs    repository.ReimbursementRepository
	Tx        repository.TxManager
	Audit     *AuditService
	Clock     Clock
	MinAdmin  int
}

func NewUserService(d UserDeps) *UserService {
	return &UserService{
		users:     d.Users,
		tokens:    d.Tokens,
		leaveReqs: d.LeaveReqs,
		reimbs:    d.Reimbs,
		tx:        d.Tx,
		audit:     d.Audit,
		clock:     d.Clock,
		minAdmin:  d.MinAdmin,
	}
}

type CreateUserInput struct {
	Name       string
	Email      string
	Password   string
	Role       models.Role
	Position   *string
	Department *string
	JoinDate   *time.Time
	ActorID    uuid.UUID
	ActorIP    string
}

type UpdateUserInput struct {
	Name       *string
	Position   *string
	Department *string
	JoinDate   *time.Time
	Role       *models.Role
	ActorID    uuid.UUID
	ActorIP    string
}

func (s *UserService) Create(ctx context.Context, in CreateUserInput) (*models.User, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))

	if problems := utils.ValidatePasswordPolicy(in.Password); len(problems) > 0 {
		details := make([]apperror.FieldError, 0, len(problems))
		for _, p := range problems {
			details = append(details, apperror.FieldError{Field: "password", Message: p})
		}
		return nil, apperror.Validation(details)
	}
	if !in.Role.IsValid() {
		return nil, apperror.Validation([]apperror.FieldError{{
			Field: "role", Message: "role harus EMPLOYEE atau ADMIN",
		}})
	}

	if _, err := s.users.FindByEmail(ctx, email); err == nil {
		return nil, apperror.Conflict(apperror.CodeConflict, "Email sudah terdaftar")
	} else if !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}

	hash, err := utils.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	user := &models.User{
		ID:                 uuid.New(),
		Name:               in.Name,
		Email:              email,
		PasswordHash:       hash,
		Role:               in.Role,
		Position:           in.Position,
		Department:         in.Department,
		JoinDate:           in.JoinDate,
		IsActive:           true,
		MustChangePassword: true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.users.Create(ctx, user); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.ActorID,
			Action:     models.AuditUserCreated,
			EntityType: "user",
			EntityID:   &user.ID,
			Metadata:   map[string]any{"email": user.Email, "role": user.Role},
			IP:         in.ActorIP,
		})
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

func (s *UserService) Update(ctx context.Context, id uuid.UUID, in UpdateUserInput) (*models.User, error) {
	var demotingLastAdmin bool
	user, err := s.users.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundOr(err, "User tidak ditemukan")
	}

	if in.Role != nil && *in.Role != user.Role {
		if !in.Role.IsValid() {
			return nil, apperror.Validation([]apperror.FieldError{{
				Field: "role", Message: "role harus EMPLOYEE atau ADMIN",
			}})
		}
		if user.ID == in.ActorID {
			return nil, apperror.Validation([]apperror.FieldError{{
				Field: "role", Message: "Anda tidak dapat mengubah role akun sendiri",
			}})
		}
		if user.Role == models.RoleAdmin && *in.Role != models.RoleAdmin {
			// Dicek ulang di dalam transaksi (lihat WithTx di bawah) agar
			// advisory lock benar-benar menahan perubahan bersamaan.
			demotingLastAdmin = true
		}
		user.Role = *in.Role
	}
	if in.Name != nil {
		user.Name = *in.Name
	}
	if in.Position != nil {
		user.Position = in.Position
	}
	if in.Department != nil {
		user.Department = in.Department
	}
	if in.JoinDate != nil {
		user.JoinDate = in.JoinDate
	}
	user.UpdatedAt = s.clock.Now()

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if demotingLastAdmin {
			if err := s.ensureAdminRemains(ctx, user.ID); err != nil {
				return err
			}
		}
		if err := s.users.Update(ctx, user); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.ActorID,
			Action:     models.AuditUserUpdated,
			EntityType: "user",
			EntityID:   &user.ID,
			Metadata:   map[string]any{"role": user.Role, "email": user.Email},
			IP:         in.ActorIP,
		})
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

func (s *UserService) SetActive(ctx context.Context, id uuid.UUID, active bool, actorID uuid.UUID, ip string) error {
	user, err := s.users.FindByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "User tidak ditemukan")
	}
	if user.IsActive == active {
		return nil
	}
	checkAdmin := !active && user.Role == models.RoleAdmin

	now := s.clock.Now()
	action := models.AuditUserDeactivated
	if active {
		action = models.AuditUserReactivated
	}

	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		if checkAdmin {
			if err := s.ensureAdminRemains(ctx, user.ID); err != nil {
				return err
			}
		}
		if err := s.users.SetActive(ctx, id, active); err != nil {
			return err
		}
		if !active {
			if err := s.tokens.RevokeAllForUser(ctx, id, models.RevokeUserDeactivated, now); err != nil {
				return err
			}
			if s.leaveReqs != nil {
				cancelled, err := s.leaveReqs.CancelPendingByUser(ctx, id, models.CancelUserDeactivated, now)
				if err != nil {
					return err
				}
				if cancelled > 0 {
					if err := s.audit.Record(ctx, AuditInput{
						ActorID:    &actorID,
						Action:     models.AuditLeaveCancelledOnDeactive,
						EntityType: "user",
						EntityID:   &user.ID,
						Metadata:   map[string]any{"cancelled_count": cancelled},
						IP:         ip,
					}); err != nil {
						return err
					}
				}
			}
			if s.reimbs != nil {
				cancelledReimb, err := s.reimbs.CancelPendingByUser(ctx, id, models.CancelUserDeactivated, now)
				if err != nil {
					return err
				}
				if cancelledReimb > 0 {
					if err := s.audit.Record(ctx, AuditInput{
						ActorID:    &actorID,
						Action:     models.AuditReimbursementCancelledOnDeact,
						EntityType: "user",
						EntityID:   &user.ID,
						Metadata:   map[string]any{"cancelled_count": cancelledReimb},
						IP:         ip,
					}); err != nil {
						return err
					}
				}
			}
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &actorID,
			Action:     action,
			EntityType: "user",
			EntityID:   &user.ID,
			Metadata:   map[string]any{"email": user.Email},
			IP:         ip,
		})
	})
}

func (s *UserService) ResetPassword(ctx context.Context, id uuid.UUID, newPassword string, actorID uuid.UUID, ip string) error {
	if problems := utils.ValidatePasswordPolicy(newPassword); len(problems) > 0 {
		details := make([]apperror.FieldError, 0, len(problems))
		for _, p := range problems {
			details = append(details, apperror.FieldError{Field: "new_password", Message: p})
		}
		return apperror.Validation(details)
	}
	user, err := s.users.FindByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "User tidak ditemukan")
	}
	hash, err := utils.HashPassword(newPassword)
	if err != nil {
		return err
	}
	now := s.clock.Now()

	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		user.PasswordHash = hash
		user.MustChangePassword = true
		user.UpdatedAt = now
		if err := s.users.Update(ctx, user); err != nil {
			return err
		}
		if err := s.tokens.RevokeAllForUser(ctx, user.ID, models.RevokeRotated, now); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &actorID,
			Action:     models.AuditPasswordResetByAdmin,
			EntityType: "user",
			EntityID:   &user.ID,
			IP:         ip,
		})
	})
}

func (s *UserService) Get(ctx context.Context, id uuid.UUID) (*models.User, error) {
	user, err := s.users.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundOr(err, "User tidak ditemukan")
	}
	return user, nil
}

func (s *UserService) ListUsers(ctx context.Context, q dto.UserListQuery) ([]models.User, int64, error) {
	return s.users.List(ctx, repository.ListUsersFilter{
		Search: q.Search,
		Role:   q.Role,
		Active: q.Active,
		Page:   q.Page,
		Limit:  q.Limit,
	})
}

func (s *UserService) ensureAdminRemains(ctx context.Context, excludeID uuid.UUID) error {
	if err := s.users.LockRoleChanges(ctx); err != nil {
		return err
	}
	count, err := s.users.CountActiveAdmins(ctx, &excludeID)
	if err != nil {
		return err
	}
	if count < int64(s.minAdmin) {
		return apperror.Conflict(apperror.CodeLastAdminProtect,
			"Sistem harus memiliki minimal 2 admin aktif")
	}
	return nil
}

func notFoundOr(err error, msg string) error {
	if errors.Is(err, repository.ErrNotFound) {
		return apperror.NotFound(msg)
	}
	return err
}
