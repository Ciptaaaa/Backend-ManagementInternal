package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/notifier"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

type notifRepoFake struct {
	rows       []models.Notification
	sent       int
	failedMark int
	retryMark  int
}

func (f *notifRepoFake) Create(_ context.Context, n *models.Notification) error {
	f.rows = append(f.rows, *n)
	return nil
}
func (f *notifRepoFake) FindByID(_ context.Context, id uuid.UUID) (*models.Notification, error) {
	for i := range f.rows {
		if f.rows[i].ID == id {
			return &f.rows[i], nil
		}
	}
	return nil, repository.ErrNotFound
}
func (f *notifRepoFake) ClaimPendingDue(context.Context, time.Time, int) ([]models.Notification, error) {
	return f.rows, nil
}
func (f *notifRepoFake) MarkSent(context.Context, uuid.UUID, time.Time) error {
	f.sent++
	return nil
}
func (f *notifRepoFake) MarkRetryOrFailed(_ context.Context, _ uuid.UUID, _ int, _ time.Time, _ string, failed bool) error {
	if failed {
		f.failedMark++
	} else {
		f.retryMark++
	}
	return nil
}
func (f *notifRepoFake) ListFailed(context.Context, int, int) ([]models.Notification, int64, error) {
	return nil, 0, nil
}
func (f *notifRepoFake) ResetForResend(context.Context, uuid.UUID, time.Time) error { return nil }

type failingNotifier struct{ err error }

func (f failingNotifier) Send(context.Context, notifier.Message) error { return f.err }

func TestNotificationService_DispatchRetryAndSuccess(t *testing.T) {
	now := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	userID := uuid.New()
	users := &deactivateUserRepoFake{user: &models.User{ID: userID, Email: "a@co.id"}}

	repo := &notifRepoFake{
		rows: []models.Notification{
			{ID: uuid.New(), Kind: models.NotifLeaveDecided, RecipientUserID: userID, EntityType: "leave_request", EntityID: uuid.New(), Attempts: 4},
		},
	}

	// Percobaan ke-5 gagal -> ditandai FAILED.
	svcFail := NewNotificationService(NotificationDeps{
		Repo: repo, Users: users, Tx: recalcTxFake{}, Notifier: failingNotifier{err: errors.New("smtp down")},
		Clock: recalcClockFake{t: now},
	})
	n, err := svcFail.DispatchDue(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, 1, repo.failedMark)

	// Sukses kirim -> ditandai SENT.
	svcOK := NewNotificationService(NotificationDeps{
		Repo: repo, Users: users, Tx: recalcTxFake{}, Notifier: notifier.NoopNotifier{},
		Clock: recalcClockFake{t: now},
	})
	n, err = svcOK.DispatchDue(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, 1, repo.sent)
}
