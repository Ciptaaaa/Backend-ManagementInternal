package seeds

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
)

func Run(ctx context.Context, db *gorm.DB, log *slog.Logger) error {
	if err := seedAdmin(ctx, db, log); err != nil {
		return fmt.Errorf("seed admin: %w", err)
	}
	if err := seedLeaveTypes(ctx, db, log); err != nil {
		return fmt.Errorf("seed leave types: %w", err)
	}
	if err := seedReimbursementCategories(ctx, db, log); err != nil {
		return fmt.Errorf("seed reimbursement categories: %w", err)
	}
	return nil
}

func seedAdmin(ctx context.Context, db *gorm.DB, log *slog.Logger) error {
	email := strings.ToLower(strings.TrimSpace(os.Getenv("SEED_ADMIN_EMAIL")))
	password := os.Getenv("SEED_ADMIN_PASSWORD")
	name := strings.TrimSpace(os.Getenv("SEED_ADMIN_NAME"))

	if email == "" || password == "" {
		log.Info("seed_admin: skip, SEED_ADMIN_EMAIL/PASSWORD kosong")
		return nil
	}
	if problems := utils.ValidatePasswordPolicy(password); len(problems) > 0 {
		return fmt.Errorf("SEED_ADMIN_PASSWORD tidak memenuhi kebijakan: %s", strings.Join(problems, "; "))
	}

	var count int64
	if err := db.WithContext(ctx).Model(&models.User{}).Where("email = ?", email).Count(&count).Error; err != nil {
		return fmt.Errorf("check admin exists: %w", err)
	}
	if count > 0 {
		log.Info("seed_admin: sudah ada, dilewati", "email", email)
		return nil
	}

	hash, err := utils.HashPassword(password)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	admin := &models.User{
		ID:                 uuid.New(),
		Name:               firstNonEmpty(name, "Administrator"),
		Email:              email,
		PasswordHash:       hash,
		Role:               models.RoleAdmin,
		IsActive:           true,
		MustChangePassword: true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := db.WithContext(ctx).Create(admin).Error; err != nil {
		return fmt.Errorf("create admin: %w", err)
	}
	log.Info("seed_admin: dibuat", "email", email)
	return nil
}

type leaveTypeSeed struct {
	Code                string
	Name                string
	AnnualQuotaDays     *int
	MaxConsecWithout    int
	MaxConsecWith       *int
	AttachmentPolicy    models.AttachmentPolicy
	DeductPolicy        models.DeductPolicy
	DeductFromCode      *string
	CertificateGraceDay int
	BackdateDays        int
	MaxAdvanceDays      *int
	MinNoticeDays       int
}

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func seedLeaveTypes(ctx context.Context, db *gorm.DB, log *slog.Logger) error {
	seeds := []leaveTypeSeed{
		{
			Code:             "ANNUAL",
			Name:             "Cuti Tahunan",
			AnnualQuotaDays:  intPtr(12),
			MaxConsecWithout: 3,
			// NULL berarti batas ini tidak berlaku untuk ANNUAL (PRD §5.1).
			MaxConsecWith:       nil,
			AttachmentPolicy:    models.AttachmentNone,
			DeductPolicy:        models.DeductAlways,
			CertificateGraceDay: 0,
			BackdateDays:        0,
			MaxAdvanceDays:      nil,
			MinNoticeDays:       2,
		},
		{
			Code:                "SICK",
			Name:                "Sakit",
			AnnualQuotaDays:     nil,
			MaxConsecWithout:    3,
			MaxConsecWith:       intPtr(7),
			AttachmentPolicy:    models.AttachmentOptional,
			DeductPolicy:        models.DeductUnlessCertificate,
			DeductFromCode:      strPtr("ANNUAL"),
			CertificateGraceDay: 1,
			BackdateDays:        1,
			MaxAdvanceDays:      intPtr(0),
			MinNoticeDays:       0,
		},
	}

	for _, s := range seeds {
		if err := upsertLeaveType(ctx, db, s); err != nil {
			return err
		}
		log.Info("seed_leave_type: ok", "code", s.Code)
	}
	return nil
}

func upsertLeaveType(ctx context.Context, db *gorm.DB, s leaveTypeSeed) error {
	var existing models.LeaveType
	err := db.WithContext(ctx).Where("code = ?", s.Code).First(&existing).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return fmt.Errorf("find leave type %s: %w", s.Code, err)
	}

	var deductFrom *uuid.UUID
	if s.DeductFromCode != nil {
		var target models.LeaveType
		if err := db.WithContext(ctx).Where("code = ?", *s.DeductFromCode).First(&target).Error; err != nil {
			return fmt.Errorf("find deduct target %s: %w", *s.DeductFromCode, err)
		}
		deductFrom = &target.ID
	}

	now := time.Now().UTC()
	if err == gorm.ErrRecordNotFound {
		lt := &models.LeaveType{
			ID:                  uuid.New(),
			Code:                s.Code,
			Name:                s.Name,
			AnnualQuotaDays:     s.AnnualQuotaDays,
			MaxConsecWithout:    s.MaxConsecWithout,
			MaxConsecWith:       s.MaxConsecWith,
			AttachmentPolicy:    s.AttachmentPolicy,
			DeductPolicy:        s.DeductPolicy,
			DeductFromLeaveType: deductFrom,
			CertificateGraceDay: s.CertificateGraceDay,
			BackdateDays:        s.BackdateDays,
			MaxAdvanceDays:      s.MaxAdvanceDays,
			MinNoticeDays:       s.MinNoticeDays,
			IsActive:            true,
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		return db.WithContext(ctx).Create(lt).Error
	}

	return db.WithContext(ctx).Model(&existing).Updates(map[string]any{
		"name":                   s.Name,
		"annual_quota_days":      s.AnnualQuotaDays,
		"max_consec_without":     s.MaxConsecWithout,
		"max_consec_with":        s.MaxConsecWith,
		"attachment_policy":      s.AttachmentPolicy,
		"deduct_policy":          s.DeductPolicy,
		"deduct_from_leave_type": deductFrom,
		"certificate_grace_day":  s.CertificateGraceDay,
		"backdate_days":          s.BackdateDays,
		"max_advance_days":       s.MaxAdvanceDays,
		"min_notice_days":        s.MinNoticeDays,
		"updated_at":             now,
	}).Error
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func seedReimbursementCategories(ctx context.Context, db *gorm.DB, log *slog.Logger) error {
	now := time.Now().UTC()
	categories := []struct {
		Code      string
		Name      string
		MaxAmount *int64
	}{
		{Code: "TRANSPORT", Name: "Transportasi"},
		{Code: "MEAL", Name: "Konsumsi / Uang Makan"},
		{Code: "MEDICAL", Name: "Kesehatan"},
		{Code: "OFFICE", Name: "Perlengkapan Kantor"},
		{Code: "OTHER", Name: "Lainnya"},
	}

	for _, c := range categories {
		var count int64
		if err := db.WithContext(ctx).Model(&models.ReimbursementCategory{}).
			Where("code = ?", c.Code).Count(&count).Error; err != nil {
			return fmt.Errorf("check category %s: %w", c.Code, err)
		}
		if count > 0 {
			continue
		}
		row := &models.ReimbursementCategory{
			ID:        uuid.New(),
			Code:      c.Code,
			Name:      c.Name,
			MaxAmount: c.MaxAmount,
			IsActive:  true,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := db.WithContext(ctx).Create(row).Error; err != nil {
			return fmt.Errorf("create category %s: %w", c.Code, err)
		}
	}
	log.Info("seed_reimbursement_categories: selesai", "count", len(categories))
	return nil
}
