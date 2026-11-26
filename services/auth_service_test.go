package services_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
)

type fakeUserRepo struct {
	user *models.User
}

func (f *fakeUserRepo) Create(context.Context, *models.User) error { return nil }
func (f *fakeUserRepo) Update(context.Context, *models.User) error { return nil }
func (f *fakeUserRepo) FindByID(_ context.Context, id uuid.UUID) (*models.User, error) {
	if f.user != nil && f.user.ID == id {
		return f.user, nil
	}
	return nil, repository.ErrNotFound
}
func (f *fakeUserRepo) FindByEmail(_ context.Context, email string) (*models.User, error) {
	if f.user != nil && f.user.Email == email {
		return f.user, nil
	}
	return nil, repository.ErrNotFound
}
func (f *fakeUserRepo) List(context.Context, repository.ListUsersFilter) ([]models.User, int64, error) {
	return nil, 0, nil
}
func (f *fakeUserRepo) CountActiveAdmins(context.Context, *uuid.UUID) (int64, error) { return 2, nil }
func (f *fakeUserRepo) LockRoleChanges(context.Context) error                        { return nil }
func (f *fakeUserRepo) SetActive(context.Context, uuid.UUID, bool) error             { return nil }

type fakeTokenRepo struct {
	mu   sync.Mutex
	rows map[string]*models.RefreshToken
}

func newFakeTokenRepo() *fakeTokenRepo {
	return &fakeTokenRepo{rows: make(map[string]*models.RefreshToken)}
}

func (f *fakeTokenRepo) Create(_ context.Context, t *models.RefreshToken) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *t
	f.rows[t.TokenHash] = &cp
	return nil
}
func (f *fakeTokenRepo) FindByHash(_ context.Context, hash string) (*models.RefreshToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.rows[hash]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *t
	return &cp, nil
}
func (f *fakeTokenRepo) Rotate(_ context.Context, oldID, newID uuid.UUID, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.rows {
		if t.ID == oldID && t.RevokedAt == nil {
			t.RevokedAt = &now
			reason := models.RevokeRotated
			t.RevokeReason = &reason
			t.ReplacedBy = &newID
			return nil
		}
	}
	return repository.ErrNotFound
}
func (f *fakeTokenRepo) Revoke(_ context.Context, id uuid.UUID, reason models.RevokeReason, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.rows {
		if t.ID == id && t.RevokedAt == nil {
			t.RevokedAt = &now
			t.RevokeReason = &reason
		}
	}
	return nil
}
func (f *fakeTokenRepo) RevokeByID(ctx context.Context, id uuid.UUID, r models.RevokeReason, now time.Time) error {
	return f.Revoke(ctx, id, r, now)
}
func (f *fakeTokenRepo) RevokeAllForUser(_ context.Context, userID uuid.UUID, reason models.RevokeReason, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.rows {
		if t.UserID == userID && t.RevokedAt == nil {
			t.RevokedAt = &now
			t.RevokeReason = &reason
		}
	}
	return nil
}

type noopAudit struct{ action []models.AuditAction }

type fakeTx struct{}

func (fakeTx) WithTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type fakeAuditRepo struct {
	mu     sync.Mutex
	events []models.AuditAction
}

func (f *fakeAuditRepo) Create(_ context.Context, l *models.AuditLog) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, l.Action)
	return nil
}
func (f *fakeAuditRepo) List(context.Context, repository.ListAuditFilter) ([]models.AuditLog, int64, error) {
	return nil, 0, nil
}

type harness struct {
	svc    *services.AuthService
	tokens *fakeTokenRepo
	audit  *fakeAuditRepo
	clock  *utils.FakeClock
}

func newHarness(now time.Time) *harness {
	pw, _ := utils.HashPassword("rahasia12345")
	user := &models.User{
		ID:                 uuid.New(),
		Name:               "Test",
		Email:              "test@local.test",
		PasswordHash:       pw,
		Role:               models.RoleAdmin,
		IsActive:           true,
		MustChangePassword: false,
	}
	tokens := newFakeTokenRepo()
	auditRepo := &fakeAuditRepo{}
	clock := &utils.FakeClock{T: now}
	auditSvc := services.NewAuditService(auditRepo, clock)

	svc := services.NewAuthService(services.AuthDeps{
		Users:       &fakeUserRepo{user: user},
		Tokens:      tokens,
		Tx:          fakeTx{},
		Audit:       auditSvc,
		Clock:       clock,
		Tokens2:     utils.NewTokenManager("0123456789abcdef0123456789abcdef", 15*time.Minute),
		RefreshTTL:  time.Hour,
		GraceWindow: 60 * time.Second,
		MaxAttempts: 10,
		Lockout:     15 * time.Minute,
	})
	return &harness{svc: svc, tokens: tokens, audit: auditRepo, clock: clock}
}

func (h *harness) login(t *testing.T) *services.Session {
	t.Helper()
	s, err := h.svc.Login(context.Background(), services.LoginInput{
		Email: "test@local.test", Password: "rahasia12345",
	})
	require.NoError(t, err)
	return s
}

func TestRefresh_RotatesToken(t *testing.T) {
	h := newHarness(time.Now().UTC())
	s := h.login(t)

	rotated, err := h.svc.Refresh(context.Background(), s.RefreshToken, "ua", "ip")
	require.NoError(t, err)
	assert.NotEmpty(t, rotated.RefreshToken)
	assert.NotEqual(t, s.RefreshToken, rotated.RefreshToken, "refresh token harus diputar")
}

func TestRefresh_GraceWindowKeepsSessionAlive(t *testing.T) {
	h := newHarness(time.Now().UTC())
	s := h.login(t)

	first, err := h.svc.Refresh(context.Background(), s.RefreshToken, "ua", "ip")
	require.NoError(t, err)

	// Tab lain mengirim token lama 30 detik kemudian: harus sukses, bukan logout paksa.
	h.clock.Advance(30 * time.Second)
	second, err := h.svc.Refresh(context.Background(), s.RefreshToken, "ua2", "ip2")
	require.NoError(t, err, "reuse dalam grace window tidak boleh menggagalkan sesi")
	assert.Empty(t, second.RefreshToken, "grace hit tidak memutar token lagi")

	// Token hasil rotasi tetap valid.
	h.clock.Advance(1 * time.Second)
	_, err = h.svc.Refresh(context.Background(), first.RefreshToken, "ua", "ip")
	require.NoError(t, err, "sesi tidak boleh diputus oleh grace hit")

	assert.Contains(t, h.audit.events, models.AuditRefreshGraceHit)
	assert.NotContains(t, h.audit.events, models.AuditRefreshReuse)
}

func TestRefresh_ReuseOutsideGraceRevokesAll(t *testing.T) {
	h := newHarness(time.Now().UTC())
	s := h.login(t)

	latest, err := h.svc.Refresh(context.Background(), s.RefreshToken, "ua", "ip")
	require.NoError(t, err)

	// Pemakaian ulang setelah 61 detik = indikasi pencurian token.
	h.clock.Advance(61 * time.Second)
	_, err = h.svc.Refresh(context.Background(), s.RefreshToken, "attacker", "ip")
	require.Error(t, err)

	assert.Contains(t, h.audit.events, models.AuditRefreshReuse)

	h.clock.Advance(time.Second)
	_, err = h.svc.Refresh(context.Background(), latest.RefreshToken, "ua", "ip")
	assert.Error(t, err, "semua sesi user harus dicabut setelah reuse terdeteksi")
}

func TestRefresh_AfterLogoutIsRejected(t *testing.T) {
	h := newHarness(time.Now().UTC())
	s := h.login(t)

	require.NoError(t, h.svc.Logout(context.Background(), s.RefreshToken))

	_, err := h.svc.Refresh(context.Background(), s.RefreshToken, "ua", "ip")
	require.Error(t, err)
}

func TestLogin_UnknownEmailAndWrongPasswordLookIdentical(t *testing.T) {
	h := newHarness(time.Now().UTC())

	_, err1 := h.svc.Login(context.Background(), services.LoginInput{
		Email: "tidakada@local.test", Password: "apasaja123",
	})
	_, err2 := h.svc.Login(context.Background(), services.LoginInput{
		Email: "test@local.test", Password: "salah123456",
	})
	require.Error(t, err1)
	require.Error(t, err2)
	assert.EqualError(t, err1, err2.Error(), "pesan error harus identik agar tidak bisa enumerasi user")
}

// Regresi: dua refresh bersamaan dengan token yang sama (dua tab / mobile+laptop)
// tidak boleh memutus sesi. Rotate mengembalikan 0 baris untuk yang kalah.
func TestRefresh_ConcurrentRotationKeepsSession(t *testing.T) {
	h := newHarness(time.Now().UTC())
	s := h.login(t)

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = h.svc.Refresh(context.Background(), s.RefreshToken, "ua", "ip")
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		assert.NoError(t, err, "refresh #%d tidak boleh gagal", i)
	}
}
