package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

type AuthService struct {
	users        repository.UserRepository
	tokens       repository.RefreshTokenRepository
	tx           repository.TxManager
	audit        *AuditService
	clock        Clock
	tm           *utils.TokenManager
	refreshTTL   time.Duration
	graceWindow  time.Duration
	loginTracker *LoginTracker
}

type AuthDeps struct {
	Users       repository.UserRepository
	Tokens      repository.RefreshTokenRepository
	Tx          repository.TxManager
	Audit       *AuditService
	Clock       Clock
	Tokens2     *utils.TokenManager
	RefreshTTL  time.Duration
	GraceWindow time.Duration
	MaxAttempts int
	Lockout     time.Duration
}

func NewAuthService(d AuthDeps) *AuthService {
	return &AuthService{
		users:        d.Users,
		tokens:       d.Tokens,
		tx:           d.Tx,
		audit:        d.Audit,
		clock:        d.Clock,
		tm:           d.Tokens2,
		refreshTTL:   d.RefreshTTL,
		graceWindow:  d.GraceWindow,
		loginTracker: NewLoginTracker(d.MaxAttempts, d.Lockout),
	}
}

type Session struct {
	AccessToken  string
	ExpiresAt    time.Time
	RefreshToken string
	User         *models.User
}

// errRotationRace menandai token yang sudah diputar request lain.
var errRotationRace = errors.New("refresh token rotation race")

type LoginInput struct {
	Email     string
	Password  string
	UserAgent string
	IP        string
}

func (s *AuthService) Login(ctx context.Context, in LoginInput) (*Session, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	now := s.clock.Now()

	if s.loginTracker.IsLocked(email, in.IP, now) {
		return nil, apperror.New(apperror.CodeAccountLocked,
			"Akun terkunci sementara karena terlalu banyak percobaan login", 423)
	}

	user, err := s.users.FindByEmail(ctx, email)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}
	if errors.Is(err, repository.ErrNotFound) || user == nil || !user.IsActive {
		// Tetap bandingkan hash agar waktu respons tidak membocorkan keberadaan email.
		utils.DummyCompare(in.Password)
		s.recordFailure(ctx, email, in.IP, now)
		return nil, apperror.New(apperror.CodeInvalidCreds, "Email atau password salah", 401)
	}
	if !utils.ComparePassword(user.PasswordHash, in.Password) {
		utils.DummyCompare(in.Password)
		s.recordFailure(ctx, email, in.IP, now)
		return nil, apperror.New(apperror.CodeInvalidCreds, "Email atau password salah", 401)
	}

	s.loginTracker.Reset(email, in.IP)

	session, err := s.issueSession(ctx, user, in.UserAgent, in.IP, now)
	if err != nil {
		return nil, err
	}
	return session, nil
}

func (s *AuthService) recordFailure(ctx context.Context, email, ip string, now time.Time) {
	attempts := s.loginTracker.RegisterFailure(email, ip, now)
	if attempts < 5 {
		return
	}
	_ = s.audit.Record(ctx, AuditInput{
		Action:     models.AuditLoginFailedRepeated,
		EntityType: "user",
		Metadata:   map[string]any{"email": email, "attempts": attempts},
		IP:         ip,
	})
	if s.loginTracker.IsLocked(email, ip, now) {
		_ = s.audit.Record(ctx, AuditInput{
			Action:     models.AuditAccountLocked,
			EntityType: "user",
			Metadata:   map[string]any{"email": email, "attempts": attempts},
			IP:         ip,
		})
	}
}

func (s *AuthService) issueSession(ctx context.Context, user *models.User, ua, ip string, now time.Time) (*Session, error) {
	access, exp, err := s.tm.IssueAccess(user.ID, string(user.Role), now)
	if err != nil {
		return nil, err
	}
	raw, hash, err := utils.GenerateRefreshToken()
	if err != nil {
		return nil, err
	}
	rt := &models.RefreshToken{
		ID:        uuid.New(),
		UserID:    user.ID,
		TokenHash: hash,
		ExpiresAt: now.Add(s.refreshTTL),
		UserAgent: truncate(ua, 255),
		IP:        truncate(ip, 45),
		CreatedAt: now,
	}
	if err := s.tokens.Create(ctx, rt); err != nil {
		return nil, err
	}
	return &Session{
		AccessToken:  access,
		ExpiresAt:    exp,
		RefreshToken: raw,
		User:         user,
	}, nil
}

// Refresh memutar refresh token. Reuse di dalam grace window dianggap retry
// dari tab/perangkat yang sama sehingga tidak memutus semua sesi.
func (s *AuthService) Refresh(ctx context.Context, rawToken, ua, ip string) (*Session, error) {
	now := s.clock.Now()
	hash := utils.HashToken(rawToken)

	stored, err := s.tokens.FindByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, apperror.Unauthorized("Sesi tidak valid")
		}
		return nil, err
	}

	user, err := s.users.FindByID(ctx, stored.UserID)
	if err != nil || !user.IsActive {
		_ = s.tokens.Revoke(ctx, stored.ID, models.RevokeUserDeactivated, now)
		return nil, apperror.Unauthorized("Sesi tidak valid")
	}

	if stored.RevokedAt != nil {
		if s.isWithinGrace(stored, now) {
			_ = s.audit.Record(ctx, AuditInput{
				ActorID:    &user.ID,
				Action:     models.AuditRefreshGraceHit,
				EntityType: "user",
				EntityID:   &user.ID,
				IP:         ip,
			})
			access, exp, err := s.tm.IssueAccess(user.ID, string(user.Role), now)
			if err != nil {
				return nil, err
			}
			return &Session{AccessToken: access, ExpiresAt: exp, User: user}, nil
		}
		return nil, s.handleReuse(ctx, stored, user, ip, now)
	}

	if now.After(stored.ExpiresAt) {
		_ = s.tokens.Revoke(ctx, stored.ID, models.RevokeRotated, now)
		return nil, apperror.Unauthorized("Sesi telah berakhir, silakan login ulang")
	}

	access, exp, err := s.tm.IssueAccess(user.ID, string(user.Role), now)
	if err != nil {
		return nil, err
	}
	rawNew, hashNew, err := utils.GenerateRefreshToken()
	if err != nil {
		return nil, err
	}
	newID := uuid.New()
	newRT := &models.RefreshToken{
		ID:        newID,
		UserID:    user.ID,
		TokenHash: hashNew,
		ExpiresAt: now.Add(s.refreshTTL),
		UserAgent: truncate(ua, 255),
		IP:        truncate(ip, 45),
		CreatedAt: now,
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.tokens.Rotate(ctx, stored.ID, newID, now); err != nil {
			// Rotate 0 baris: token sudah diputar request lain yang berjalan
			// hampir bersamaan. Anggap grace hit, jangan putus sesi user.
			if errors.Is(err, repository.ErrNotFound) {
				return errRotationRace
			}
			return err
		}
		return s.tokens.Create(ctx, newRT)
	})
	if errors.Is(err, errRotationRace) {
		// Kembalikan access token baru tanpa token refresh baru; cookie lama
		// tetap milik request pemenang sehingga tidak terjadi logout paksa.
		_ = s.audit.Record(ctx, AuditInput{
			ActorID:    &user.ID,
			Action:     models.AuditRefreshGraceHit,
			EntityType: "user",
			EntityID:   &user.ID,
			Metadata:   map[string]any{"reason": "concurrent_rotation"},
			IP:         ip,
		})
		return &Session{AccessToken: access, ExpiresAt: exp, User: user}, nil
	}
	if err != nil {
		return nil, err
	}

	return &Session{
		AccessToken:  access,
		ExpiresAt:    exp,
		RefreshToken: rawNew,
		User:         user,
	}, nil
}

func (s *AuthService) isWithinGrace(t *models.RefreshToken, now time.Time) bool {
	if t.RevokedAt == nil || t.ReplacedBy == nil {
		return false
	}
	if *t.RevokeReason != models.RevokeRotated {
		return false
	}
	return now.Sub(*t.RevokedAt) <= s.graceWindow
}

func (s *AuthService) handleReuse(ctx context.Context, stored *models.RefreshToken, user *models.User, ip string, now time.Time) error {
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.tokens.RevokeAllForUser(ctx, user.ID, models.RevokeReuseDetected, now); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &user.ID,
			Action:     models.AuditRefreshReuse,
			EntityType: "user",
			EntityID:   &user.ID,
			Metadata:   map[string]any{"token_id": stored.ID},
			IP:         ip,
		})
	})
	if err != nil {
		return err
	}
	return apperror.Unauthorized("Sesi diakhiri karena aktivitas mencurigakan")
}

func (s *AuthService) Logout(ctx context.Context, rawToken string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	now := s.clock.Now()
	stored, err := s.tokens.FindByHash(ctx, utils.HashToken(rawToken))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil
		}
		return err
	}
	return s.tokens.Revoke(ctx, stored.ID, models.RevokeLogout, now)
}

func (s *AuthService) ChangePassword(ctx context.Context, actorID uuid.UUID, oldPassword, newPassword string) error {
	user, err := s.users.FindByID(ctx, actorID)
	if err != nil {
		return apperror.Unauthorized("")
	}
	if !utils.ComparePassword(user.PasswordHash, oldPassword) {
		return apperror.New(apperror.CodeInvalidCreds, "Password lama salah", 401)
	}
	if problems := utils.ValidatePasswordPolicy(newPassword); len(problems) > 0 {
		details := make([]apperror.FieldError, 0, len(problems))
		for _, p := range problems {
			details = append(details, apperror.FieldError{Field: "new_password", Message: p})
		}
		return apperror.Validation(details)
	}
	if utils.ComparePassword(user.PasswordHash, newPassword) {
		return apperror.Validation([]apperror.FieldError{{
			Field:   "new_password",
			Message: "Password baru harus berbeda dari password lama",
		}})
	}

	hash, err := utils.HashPassword(newPassword)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		user.PasswordHash = hash
		user.MustChangePassword = false
		user.UpdatedAt = now
		if err := s.users.Update(ctx, user); err != nil {
			return err
		}
		if err := s.tokens.RevokeAllForUser(ctx, user.ID, models.RevokeRotated, now); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &user.ID,
			Action:     models.AuditPasswordChanged,
			EntityType: "user",
			EntityID:   &user.ID,
		})
	})
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
