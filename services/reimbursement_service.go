package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/dto"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
	"github.com/Ciptaaaa/Backend-ManagementInternal/storage"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

const maxReimbursementAttachments = 5

type ReimbursementService struct {
	cats   repository.ReimbursementCategoryRepository
	reimbs repository.ReimbursementRepository
	attach repository.ReimbursementAttachmentRepository
	tx     repository.TxManager
	audit  *AuditService
	notif  *NotificationService
	clock  Clock
	files  storage.FileStorage
	loc    *time.Location
	env    string
}

type ReimbursementDeps struct {
	Cats   repository.ReimbursementCategoryRepository
	Reimbs repository.ReimbursementRepository
	Attach repository.ReimbursementAttachmentRepository
	Tx     repository.TxManager
	Audit  *AuditService
	Notif  *NotificationService
	Clock  Clock
	Files  storage.FileStorage
	Loc    *time.Location
	Env    string
}

func NewReimbursementService(d ReimbursementDeps) *ReimbursementService {
	return &ReimbursementService{
		cats:   d.Cats,
		reimbs: d.Reimbs,
		attach: d.Attach,
		tx:     d.Tx,
		audit:  d.Audit,
		notif:  d.Notif,
		clock:  d.Clock,
		files:  d.Files,
		loc:    d.Loc,
		env:    d.Env,
	}
}

func (s *ReimbursementService) ListActiveCategories(ctx context.Context) ([]models.ReimbursementCategory, error) {
	return s.cats.ListActive(ctx)
}

func (s *ReimbursementService) ListAllCategories(ctx context.Context) ([]models.ReimbursementCategory, error) {
	return s.cats.ListAll(ctx)
}

type CreateCategoryInput struct {
	AdminID   uuid.UUID
	Code      string
	Name      string
	MaxAmount *int64
}

func (s *ReimbursementService) CreateCategory(ctx context.Context, in CreateCategoryInput) (*models.ReimbursementCategory, error) {
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	name := strings.TrimSpace(in.Name)
	if in.MaxAmount != nil && *in.MaxAmount <= 0 {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "max_amount", Message: "max_amount harus lebih dari 0"}})
	}
	now := s.clock.Now()
	cat := &models.ReimbursementCategory{
		ID:        uuid.New(),
		Code:      code,
		Name:      name,
		MaxAmount: in.MaxAmount,
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.cats.Create(ctx, cat); err != nil {
			if errors.Is(err, repository.ErrDuplicateCategory) {
				return apperror.Conflict(apperror.CodeConflict, "Kode kategori sudah terdaftar")
			}
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditReimbursementCategoryCreated,
			EntityType: "reimbursement_category",
			EntityID:   &cat.ID,
			Metadata:   map[string]any{"code": cat.Code, "max_amount": cat.MaxAmount},
		})
	})
	if err != nil {
		return nil, err
	}
	return cat, nil
}

type UpdateCategoryInput struct {
	AdminID   uuid.UUID
	ID        uuid.UUID
	Name      *string
	MaxAmount *int64
	ClearMax  bool
	IsActive  *bool
}

func (s *ReimbursementService) UpdateCategory(ctx context.Context, in UpdateCategoryInput) (*models.ReimbursementCategory, error) {
	cat, err := s.cats.FindByID(ctx, in.ID)
	if err != nil {
		return nil, notFoundOr(err, "Kategori tidak ditemukan")
	}
	if in.Name != nil {
		cat.Name = strings.TrimSpace(*in.Name)
	}
	if in.ClearMax {
		cat.MaxAmount = nil
	} else if in.MaxAmount != nil {
		if *in.MaxAmount <= 0 {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "max_amount", Message: "max_amount harus lebih dari 0"}})
		}
		cat.MaxAmount = in.MaxAmount
	}
	if in.IsActive != nil {
		cat.IsActive = *in.IsActive
	}
	cat.UpdatedAt = s.clock.Now()

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.cats.Update(ctx, cat); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditReimbursementCategoryUpdated,
			EntityType: "reimbursement_category",
			EntityID:   &cat.ID,
			Metadata:   map[string]any{"code": cat.Code, "is_active": cat.IsActive, "max_amount": cat.MaxAmount},
		})
	})
	if err != nil {
		return nil, err
	}
	return cat, nil
}

type SubmitReimbursementInput struct {
	UserID      uuid.UUID
	CategoryID  uuid.UUID
	Title       string
	Description *string
	Amount      int64
	ExpenseDate time.Time
	Files       []FileUpload
}

func (s *ReimbursementService) Submit(ctx context.Context, in SubmitReimbursementInput) (*models.Reimbursement, []models.ReimbursementAttachment, error) {
	if len(in.Files) == 0 {
		return nil, nil, apperror.Validation([]apperror.FieldError{{
			Field: "attachments", Message: "Minimal 1 lampiran struk wajib diunggah",
		}})
	}
	if len(in.Files) > maxReimbursementAttachments {
		return nil, nil, apperror.Unprocessable(apperror.CodeFileTooMany,
			fmt.Sprintf("Maksimal %d lampiran per pengajuan", maxReimbursementAttachments))
	}

	cat, err := s.cats.FindByID(ctx, in.CategoryID)
	if err != nil {
		return nil, nil, notFoundOr(err, "Kategori reimbursement tidak ditemukan")
	}
	if !cat.IsActive {
		return nil, nil, apperror.Unprocessable(apperror.CodeValidationError, "Kategori reimbursement tidak aktif")
	}
	if in.Amount <= 0 {
		return nil, nil, apperror.Validation([]apperror.FieldError{{Field: "amount", Message: "Nominal harus lebih dari 0"}})
	}
	if cat.MaxAmount != nil && in.Amount > *cat.MaxAmount {
		return nil, nil, apperror.Unprocessable("AMOUNT_EXCEEDS_CATEGORY_LIMIT",
			fmt.Sprintf("Nominal melebihi batas kategori (%d)", *cat.MaxAmount))
	}

	now := s.clock.Now()
	today := day(now.In(s.loc))
	expenseDay := day(in.ExpenseDate.In(s.loc))
	if expenseDay.After(today) {
		return nil, nil, apperror.Validation([]apperror.FieldError{{
			Field: "expense_date", Message: "Tanggal pengeluaran tidak boleh di masa depan",
		}})
	}

	reimbID := uuid.New()
	folder := storage.AttachmentFolder(s.env, in.UserID, storage.FolderReimbursements, reimbID)

	uploaded := make([]storage.UploadResult, 0, len(in.Files))
	hashes := make([]string, 0, len(in.Files))
	attachments := make([]models.ReimbursementAttachment, 0, len(in.Files))

	cleanup := func() {
		for _, u := range uploaded {
			_ = s.files.Delete(ctx, storage.FileRef{PublicID: u.PublicID, ResourceType: u.ResourceType})
		}
	}

	for _, f := range in.Files {
		up, err := s.files.Upload(ctx, storage.UploadInput{
			FileName: f.FileName,
			MimeType: f.MimeType,
			Data:     f.Data,
			Folder:   folder,
		})
		if err != nil {
			cleanup()
			return nil, nil, storageError(err)
		}
		uploaded = append(uploaded, up)
		hashes = append(hashes, up.SHA256)
		attachments = append(attachments, models.ReimbursementAttachment{
			ID:              uuid.New(),
			ReimbursementID: reimbID,
			UploadedBy:      in.UserID,
			StoragePublicID: up.PublicID,
			ResourceType:    up.ResourceType,
			OriginalName:    sanitizeFileName(f.FileName),
			MimeType:        up.MimeType,
			SizeBytes:       up.SizeBytes,
			Width:           up.Width,
			Height:          up.Height,
			SHA256:          up.SHA256,
			CreatedAt:       now,
		})
	}

	duplicate, err := s.attach.HasOtherActiveHashes(ctx, hashes, reimbID)
	if err != nil {
		cleanup()
		return nil, nil, err
	}

	item := &models.Reimbursement{
		ID:                 reimbID,
		UserID:             in.UserID,
		CategoryID:         cat.ID,
		Title:              strings.TrimSpace(in.Title),
		Description:        in.Description,
		Amount:             in.Amount,
		ExpenseDate:        expenseDay,
		Status:             models.ReimbStatusPending,
		DuplicateSuspected: duplicate,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.reimbs.Create(ctx, item); err != nil {
			return err
		}
		if err := s.attach.CreateBatch(ctx, attachments); err != nil {
			return err
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.UserID,
			Action:     models.AuditReimbursementSubmitted,
			EntityType: "reimbursement",
			EntityID:   &item.ID,
			Metadata:   map[string]any{"amount": item.Amount, "duplicate_suspected": duplicate},
		})
	})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return item, attachments, nil
}

func (s *ReimbursementService) ListMine(ctx context.Context, userID uuid.UUID, q dto.ReimbursementListQuery) ([]models.Reimbursement, int64, error) {
	return s.reimbs.ListByUser(ctx, repository.ListReimbursementFilter{
		UserID:     &userID,
		CategoryID: q.CategoryID,
		Status:     q.Status,
		DateFrom:   q.DateFrom,
		DateTo:     q.DateTo,
		Page:       q.Page,
		Limit:      q.Limit,
	})
}

func (s *ReimbursementService) ListAll(ctx context.Context, q dto.ReimbursementListQuery) ([]models.Reimbursement, int64, error) {
	return s.reimbs.ListAll(ctx, repository.ListReimbursementFilter{
		UserID:     q.UserID,
		CategoryID: q.CategoryID,
		Status:     q.Status,
		DateFrom:   q.DateFrom,
		DateTo:     q.DateTo,
		Duplicate:  q.Duplicate,
		Page:       q.Page,
		Limit:      q.Limit,
	})
}

func (s *ReimbursementService) GetDetail(ctx context.Context, actorID uuid.UUID, role models.Role, id uuid.UUID) (*models.Reimbursement, []models.ReimbursementAttachment, error) {
	item, err := s.reimbs.FindByID(ctx, id)
	if err != nil {
		return nil, nil, notFoundOr(err, "Pengajuan reimbursement tidak ditemukan")
	}
	if role != models.RoleAdmin && item.UserID != actorID {
		return nil, nil, apperror.NotFound("Pengajuan reimbursement tidak ditemukan")
	}
	atts, err := s.attach.ListByReimbursement(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return item, atts, nil
}

func (s *ReimbursementService) DownloadAttachment(ctx context.Context, actorID uuid.UUID, role models.Role, reimbID, attachmentID uuid.UUID) (*CertificateStream, error) {
	item, err := s.reimbs.FindByID(ctx, reimbID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan reimbursement tidak ditemukan")
	}
	if role != models.RoleAdmin && item.UserID != actorID {
		return nil, apperror.NotFound("Pengajuan reimbursement tidak ditemukan")
	}
	att, err := s.attach.FindByID(ctx, reimbID, attachmentID)
	if err != nil {
		return nil, notFoundOr(err, "Lampiran tidak ditemukan")
	}
	rc, meta, err := s.files.Open(ctx, storage.FileRef{
		PublicID:     att.StoragePublicID,
		ResourceType: att.ResourceType,
	})
	if err != nil {
		return nil, storageError(err)
	}
	mime := meta.MimeType
	if mime == "" {
		mime = att.MimeType
	}
	size := meta.Size
	if size <= 0 {
		size = att.SizeBytes
	}
	return &CertificateStream{Body: rc, MimeType: mime, Size: size}, nil
}

func (s *ReimbursementService) CancelMine(ctx context.Context, actorID, id uuid.UUID) (*models.Reimbursement, error) {
	item, err := s.reimbs.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan reimbursement tidak ditemukan")
	}
	if item.UserID != actorID {
		return nil, apperror.NotFound("Pengajuan reimbursement tidak ditemukan")
	}
	now := s.clock.Now()
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		ok, err := s.reimbs.UpdateStatus(ctx, item.ID, []models.ReimbursementStatus{models.ReimbStatusPending}, map[string]any{
			"status":        models.ReimbStatusCancelled,
			"cancelled_at":  now,
			"cancel_reason": models.CancelByEmployee,
			"updated_at":    now,
		})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict(apperror.CodeInvalidStatus, "Hanya pengajuan PENDING yang dapat dibatalkan")
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &actorID,
			Action:     models.AuditReimbursementCancelledByOwner,
			EntityType: "reimbursement",
			EntityID:   &item.ID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.reimbs.FindByID(ctx, item.ID)
}

type ApproveReimbursementInput struct {
	AdminID        uuid.UUID
	ID             uuid.UUID
	ApprovedAmount *int64
	Note           string
}

func (s *ReimbursementService) Approve(ctx context.Context, in ApproveReimbursementInput) (*models.Reimbursement, error) {
	item, err := s.reimbs.FindByID(ctx, in.ID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan reimbursement tidak ditemukan")
	}
	if item.UserID == in.AdminID {
		return nil, apperror.Forbidden("Anda tidak dapat menyetujui pengajuan sendiri")
	}

	approved := item.Amount
	if in.ApprovedAmount != nil {
		approved = *in.ApprovedAmount
	}
	if approved < 1 || approved > item.Amount {
		return nil, apperror.Validation([]apperror.FieldError{{
			Field:   "approved_amount",
			Message: fmt.Sprintf("Nominal disetujui harus antara 1 dan %d", item.Amount),
		}})
	}
	if approved < item.Amount && strings.TrimSpace(in.Note) == "" {
		return nil, apperror.Unprocessable("REVIEW_NOTE_REQUIRED",
			"Catatan wajib diisi bila menyetujui sebagian nominal")
	}

	now := s.clock.Now()
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		ok, err := s.reimbs.UpdateStatus(ctx, item.ID, []models.ReimbursementStatus{models.ReimbStatusPending}, map[string]any{
			"status":          models.ReimbStatusApproved,
			"approved_amount": approved,
			"reviewed_by":     in.AdminID,
			"reviewed_at":     now,
			"review_note":     nullableNote(in.Note),
			"updated_at":      now,
		})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict(apperror.CodeInvalidStatus, "Pengajuan sudah diproses")
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditReimbursementApproved,
			EntityType: "reimbursement",
			EntityID:   &item.ID,
			Metadata:   map[string]any{"amount": item.Amount, "approved_amount": approved},
		})
	})
	if err != nil {
		return nil, err
	}
	if s.notif != nil {
		s.notif.EnqueueBestEffort(ctx, models.NotifReimbursementDecided, item.UserID, "reimbursement", item.ID, map[string]any{
			"status":          models.ReimbStatusApproved,
			"approved_amount": approved,
		})
	}
	return s.reimbs.FindByID(ctx, item.ID)
}

func (s *ReimbursementService) Reject(ctx context.Context, adminID, id uuid.UUID, note string) (*models.Reimbursement, error) {
	if strings.TrimSpace(note) == "" {
		return nil, apperror.Unprocessable("REVIEW_NOTE_REQUIRED", "Alasan penolakan wajib diisi")
	}
	item, err := s.reimbs.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan reimbursement tidak ditemukan")
	}
	if item.UserID == adminID {
		return nil, apperror.Forbidden("Anda tidak dapat menolak pengajuan sendiri")
	}

	now := s.clock.Now()
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		ok, err := s.reimbs.UpdateStatus(ctx, item.ID, []models.ReimbursementStatus{models.ReimbStatusPending}, map[string]any{
			"status":      models.ReimbStatusRejected,
			"reviewed_by": adminID,
			"reviewed_at": now,
			"review_note": strings.TrimSpace(note),
			"updated_at":  now,
		})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict(apperror.CodeInvalidStatus, "Pengajuan sudah diproses")
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &adminID,
			Action:     models.AuditReimbursementRejected,
			EntityType: "reimbursement",
			EntityID:   &item.ID,
		})
	})
	if err != nil {
		return nil, err
	}
	if s.notif != nil {
		s.notif.EnqueueBestEffort(ctx, models.NotifReimbursementDecided, item.UserID, "reimbursement", item.ID, map[string]any{
			"status": models.ReimbStatusRejected,
			"note":   strings.TrimSpace(note),
		})
	}
	return s.reimbs.FindByID(ctx, item.ID)
}

func (s *ReimbursementService) AdminCancel(ctx context.Context, adminID, id uuid.UUID, reason string) (*models.Reimbursement, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, apperror.Unprocessable("REVIEW_NOTE_REQUIRED", "Alasan pembatalan wajib diisi")
	}
	item, err := s.reimbs.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan reimbursement tidak ditemukan")
	}
	now := s.clock.Now()
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		ok, err := s.reimbs.UpdateStatus(ctx, item.ID,
			[]models.ReimbursementStatus{models.ReimbStatusPending, models.ReimbStatusApproved},
			map[string]any{
				"status":        models.ReimbStatusCancelled,
				"cancelled_at":  now,
				"cancel_reason": models.CancelByAdmin,
				"review_note":   strings.TrimSpace(reason),
				"updated_at":    now,
			})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict(apperror.CodeInvalidStatus, "Pengajuan sudah dibayar atau selesai")
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &adminID,
			Action:     models.AuditReimbursementCancelledByAdmin,
			EntityType: "reimbursement",
			EntityID:   &item.ID,
			Metadata:   map[string]any{"reason": strings.TrimSpace(reason)},
		})
	})
	if err != nil {
		return nil, err
	}
	return s.reimbs.FindByID(ctx, item.ID)
}

type MarkPaidInput struct {
	AdminID     uuid.UUID
	ID          uuid.UUID
	PaidAt      *time.Time
	PaymentNote string
}

func (s *ReimbursementService) MarkPaid(ctx context.Context, in MarkPaidInput) (*models.Reimbursement, error) {
	item, err := s.reimbs.FindByID(ctx, in.ID)
	if err != nil {
		return nil, notFoundOr(err, "Pengajuan reimbursement tidak ditemukan")
	}
	if item.Status != models.ReimbStatusApproved || item.ReviewedAt == nil || item.ApprovedAmount == nil {
		return nil, apperror.Conflict(apperror.CodeInvalidStatus, "Hanya pengajuan APPROVED yang dapat ditandai PAID")
	}

	now := s.clock.Now()
	paidAt := now
	if in.PaidAt != nil {
		paidAt = in.PaidAt.UTC()
	}
	if paidAt.After(now) || paidAt.Before(*item.ReviewedAt) {
		return nil, apperror.Unprocessable("PAID_AT_INVALID",
			"Tanggal pembayaran tidak boleh di masa depan atau sebelum tanggal persetujuan")
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		ok, err := s.reimbs.UpdateStatus(ctx, item.ID, []models.ReimbursementStatus{models.ReimbStatusApproved}, map[string]any{
			"status":       models.ReimbStatusPaid,
			"paid_by":      in.AdminID,
			"paid_at":      paidAt,
			"payment_note": nullableNote(in.PaymentNote),
			"updated_at":   now,
		})
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict(apperror.CodeInvalidStatus, "Pengajuan sudah diproses")
		}
		return s.audit.Record(ctx, AuditInput{
			ActorID:    &in.AdminID,
			Action:     models.AuditReimbursementPaid,
			EntityType: "reimbursement",
			EntityID:   &item.ID,
			Metadata:   map[string]any{"approved_amount": *item.ApprovedAmount, "paid_at": paidAt},
		})
	})
	if err != nil {
		return nil, err
	}
	return s.reimbs.FindByID(ctx, item.ID)
}
