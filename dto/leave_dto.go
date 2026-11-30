package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type PreviewLeaveRequest struct {
	LeaveTypeID    uuid.UUID `json:"leave_type_id" validate:"required"`
	StartDate      string    `json:"start_date" validate:"required,datetime=2006-01-02"`
	EndDate        string    `json:"end_date" validate:"required,datetime=2006-01-02"`
	HasCertificate bool      `json:"has_certificate"`
}

type SubmitLeaveRequest struct {
	LeaveTypeID uuid.UUID `json:"leave_type_id" form:"leave_type_id" validate:"required"`
	StartDate   string    `json:"start_date" form:"start_date" validate:"required,datetime=2006-01-02"`
	EndDate     string    `json:"end_date" form:"end_date" validate:"required,datetime=2006-01-02"`
	Reason      string    `json:"reason" form:"reason" validate:"required,min=5,max=1000"`
}

type DecideLeaveRequest struct {
	Note string `json:"note" validate:"max=1000"`
	// ConfirmNegativeBalance wajib true bila approve membuat saldo minus.
	ConfirmNegativeBalance bool `json:"confirm_negative_balance"`
}

type AdminCancelLeaveRequest struct {
	Reason string `json:"reason" validate:"required,min=10,max=1000"`
}

type ReviewCertificateRequest struct {
	Status                 string `json:"status" validate:"required,oneof=VALID INVALID"`
	Note                   string `json:"note" validate:"max=1000"`
	ConfirmNegativeBalance bool   `json:"confirm_negative_balance"`
}

// LeaveListQuery adalah filter daftar cuti dari query string. Controller
// mengisi DTO ini; pemetaan ke filter repository dilakukan di service.
type LeaveListQuery struct {
	UserID           *uuid.UUID
	Status           *models.RequestStatus
	CertPending      bool
	DuplicateSuspect *bool
	Page             int
	Limit            int
}

type LeaveRequestResponse struct {
	ID               uuid.UUID            `json:"id"`
	UserID           uuid.UUID            `json:"user_id"`
	LeaveTypeID      uuid.UUID            `json:"leave_type_id"`
	LeaveTypeCode    string               `json:"leave_type_code,omitempty"`
	LeaveYear        int                  `json:"leave_year"`
	StartDate        string               `json:"start_date"`
	EndDate          string               `json:"end_date"`
	TotalDays        int                  `json:"total_days"`
	DeductedDays     int                  `json:"deducted_days"`
	CertificateDueAt *time.Time           `json:"certificate_due_at"`
	DuplicateSuspect bool                 `json:"duplicate_suspected"`
	Reason           string               `json:"reason"`
	Status           models.RequestStatus `json:"status"`
	ReviewNote       *string              `json:"review_note"`
	ReviewedAt       *time.Time           `json:"reviewed_at"`
	CancelReason     *models.CancelReason `json:"cancel_reason"`
	CreatedAt        time.Time            `json:"created_at"`

	// Karyawan hanya menerima jumlah; admin menerima daftar nama.
	ConflictsCount int                `json:"conflicts_count"`
	Conflicts      []LeaveConflictDTO `json:"conflicts,omitempty"`

	Certificates []CertificateDTO `json:"certificates,omitempty"`
}

type LeaveConflictDTO struct {
	Name string `json:"name"`
}

type CertificateDTO struct {
	ID           uuid.UUID  `json:"id"`
	OriginalName string     `json:"original_name"`
	MimeType     string     `json:"mime_type"`
	SizeBytes    int64      `json:"size_bytes"`
	ReviewStatus string     `json:"review_status"`
	ReviewNote   *string    `json:"review_note"`
	ReviewedAt   *time.Time `json:"reviewed_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

type RecalculateLeaveRequest struct {
	Year                   int        `json:"year" validate:"required,min=2020,max=2100"`
	UserID                 *uuid.UUID `json:"user_id"`
	ConfirmNegativeBalance bool       `json:"confirm_negative_balance"`
}
