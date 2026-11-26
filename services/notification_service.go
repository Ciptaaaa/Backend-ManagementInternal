package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/notifier"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

const (
	notifMaxAttempts = 5
	notifBatchLimit  = 50
)

type NotificationService struct {
	repo     repository.NotificationRepository
	users    repository.UserRepository
	tx       repository.TxManager
	notifier notifier.Notifier
	clock    Clock
	log      *slog.Logger
	appURL   string
}

type NotificationDeps struct {
	Repo     repository.NotificationRepository
	Users    repository.UserRepository
	Tx       repository.TxManager
	Notifier notifier.Notifier
	Clock    Clock
	Log      *slog.Logger
	AppURL   string
}

func NewNotificationService(d NotificationDeps) *NotificationService {
	return &NotificationService{
		repo:     d.Repo,
		users:    d.Users,
		tx:       d.Tx,
		notifier: d.Notifier,
		clock:    d.Clock,
		log:      d.Log,
		appURL:   d.AppURL,
	}
}

// EnqueueBestEffort menyimpan notifikasi ke outbox setelah transaksi bisnis commit.
// Kegagalan hanya di-log dan tidak boleh menggagalkan operasi utama (PRD §5.7).
func (s *NotificationService) EnqueueBestEffort(
	ctx context.Context,
	kind models.NotificationKind,
	recipientID uuid.UUID,
	entityType string,
	entityID uuid.UUID,
	payload map[string]any,
) {
	raw, err := json.Marshal(payload)
	if err != nil {
		if s.log != nil {
			s.log.Error("notification_marshal_failed", "kind", kind, "error", err.Error())
		}
		return
	}
	now := s.clock.Now()
	n := &models.Notification{
		ID:              uuid.New(),
		Kind:            kind,
		RecipientUserID: recipientID,
		EntityType:      entityType,
		EntityID:        entityID,
		Payload:         raw,
		Status:          models.NotifStatusPending,
		Attempts:        0,
		NextAttemptAt:   now,
		CreatedAt:       now,
	}
	if err := s.repo.Create(ctx, n); err != nil && s.log != nil {
		s.log.Error("notification_enqueue_failed", "kind", kind, "entity_id", entityID, "error", err.Error())
	}
}

func (s *NotificationService) DispatchDue(ctx context.Context) (int, error) {
	now := s.clock.Now()
	processed := 0
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		rows, err := s.repo.ClaimPendingDue(ctx, now, notifBatchLimit)
		if err != nil {
			return err
		}
		for i := range rows {
			n := rows[i]
			user, err := s.users.FindByID(ctx, n.RecipientUserID)
			if err != nil {
				attempts := n.Attempts + 1
				failed := attempts >= notifMaxAttempts
				_ = s.repo.MarkRetryOrFailed(ctx, n.ID, attempts, nextBackoff(now, attempts), err.Error(), failed)
				processed++
				continue
			}

			msg := s.renderMessage(n, user.Email)
			if err := s.notifier.Send(ctx, msg); err != nil {
				attempts := n.Attempts + 1
				failed := attempts >= notifMaxAttempts
				if err2 := s.repo.MarkRetryOrFailed(ctx, n.ID, attempts, nextBackoff(now, attempts), err.Error(), failed); err2 != nil {
					return err2
				}
			} else {
				if err2 := s.repo.MarkSent(ctx, n.ID, now); err2 != nil {
					return err2
				}
			}
			processed++
		}
		return nil
	})
	return processed, err
}

func (s *NotificationService) ListFailed(ctx context.Context, page, limit int) ([]models.Notification, int64, error) {
	return s.repo.ListFailed(ctx, page, limit)
}

func (s *NotificationService) Resend(ctx context.Context, id uuid.UUID) error {
	err := s.repo.ResetForResend(ctx, id, s.clock.Now())
	if err != nil {
		return notFoundOr(err, "Notifikasi tidak ditemukan")
	}
	return nil
}

func (s *NotificationService) renderMessage(n models.Notification, to string) notifier.Message {
	subject := "Pembaruan Internal System"
	switch n.Kind {
	case models.NotifLeaveSubmitted:
		subject = "Pengajuan Cuti Baru"
	case models.NotifLeaveDecided:
		subject = "Status Pengajuan Cuti Anda Diperbarui"
	case models.NotifCertificateInvalid:
		subject = "Surat Dokter Perlu Diunggah Ulang"
	case models.NotifCertificateReminder:
		subject = "Pengingat Batas Unggah Surat Dokter"
	case models.NotifReimbursementSubmit:
		subject = "Pengajuan Reimbursement Baru"
	case models.NotifReimbursementDecided:
		subject = "Status Pengajuan Reimbursement Anda Diperbarui"
	case models.NotifSessionRevoked:
		subject = "Sesi Anda Diakhiri Karena Aktivitas Mencurigakan"
	}

	body := fmt.Sprintf("Jenis: %s\nReferensi: %s (%s)\nDetail lengkap tersedia di aplikasi: %s",
		n.Kind, n.EntityType, n.EntityID, s.appURL)
	return notifier.Message{To: to, Subject: subject, Body: body}
}

func nextBackoff(now time.Time, attempts int) time.Time {
	switch attempts {
	case 1:
		return now.Add(time.Minute)
	case 2:
		return now.Add(5 * time.Minute)
	default:
		return now.Add(30 * time.Minute)
	}
}
