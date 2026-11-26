package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type CreateReimbursementCategoryRequest struct {
	Code      string `json:"code" validate:"required,min=2,max=30"`
	Name      string `json:"name" validate:"required,min=2,max=100"`
	MaxAmount *int64 `json:"max_amount" validate:"omitempty,min=1"`
}

type UpdateReimbursementCategoryRequest struct {
	Name      *string `json:"name" validate:"omitempty,min=2,max=100"`
	MaxAmount *int64  `json:"max_amount" validate:"omitempty,min=1"`
	ClearMax  bool    `json:"clear_max_amount"`
	IsActive  *bool   `json:"is_active"`
}

type ReimbursementCategoryResponse struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	MaxAmount *int64    `json:"max_amount"`
	IsActive  bool      `json:"is_active"`
}

type SubmitReimbursementRequest struct {
	CategoryID  uuid.UUID `validate:"required"`
	Title       string    `validate:"required,min=3,max=150"`
	Description *string   `validate:"omitempty,max=2000"`
	Amount      int64     `validate:"required,min=1"`
	ExpenseDate string    `validate:"required,len=10"`
}

type ReimbursementListQuery struct {
	UserID     *uuid.UUID
	CategoryID *uuid.UUID
	Status     *models.ReimbursementStatus
	DateFrom   *time.Time
	DateTo     *time.Time
	Duplicate  *bool
	Page       int
	Limit      int
}

type ApproveReimbursementRequest struct {
	ApprovedAmount *int64 `json:"approved_amount" validate:"omitempty,min=1"`
	Note           string `json:"note" validate:"max=500"`
}

type RejectReimbursementRequest struct {
	Note string `json:"note" validate:"required,min=3,max=500"`
}

type AdminCancelReimbursementRequest struct {
	Reason string `json:"reason" validate:"required,min=3,max=500"`
}

type MarkPaidReimbursementRequest struct {
	PaidAt      *time.Time `json:"paid_at"`
	PaymentNote string     `json:"payment_note" validate:"max=500"`
}

type ReimbursementAttachmentDTO struct {
	ID           uuid.UUID `json:"id"`
	OriginalName string    `json:"original_name"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
}

type ReimbursementResponse struct {
	ID                 uuid.UUID                    `json:"id"`
	UserID             uuid.UUID                    `json:"user_id"`
	CategoryID         uuid.UUID                    `json:"category_id"`
	Title              string                       `json:"title"`
	Description        *string                      `json:"description,omitempty"`
	Amount             int64                        `json:"amount"`
	ApprovedAmount     *int64                       `json:"approved_amount"`
	ExpenseDate        string                       `json:"expense_date"`
	Status             models.ReimbursementStatus   `json:"status"`
	DuplicateSuspected bool                         `json:"duplicate_suspected"`
	ReviewNote         *string                      `json:"review_note,omitempty"`
	ReviewedAt         *time.Time                   `json:"reviewed_at,omitempty"`
	PaidAt             *time.Time                   `json:"paid_at,omitempty"`
	PaymentNote        *string                      `json:"payment_note,omitempty"`
	CancelReason       *models.CancelReason         `json:"cancel_reason,omitempty"`
	Attachments        []ReimbursementAttachmentDTO `json:"attachments,omitempty"`
	CreatedAt          time.Time                    `json:"created_at"`
}
