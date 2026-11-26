package models

type Role string

const (
	RoleEmployee Role = "EMPLOYEE"
	RoleAdmin    Role = "ADMIN"
)

func (r Role) IsValid() bool {
	return r == RoleEmployee || r == RoleAdmin
}

type RevokeReason string

const (
	RevokeRotated         RevokeReason = "ROTATED"
	RevokeLogout          RevokeReason = "LOGOUT"
	RevokeReuseDetected   RevokeReason = "REUSE_DETECTED"
	RevokeUserDeactivated RevokeReason = "USER_DEACTIVATED"
)

type AuditAction string

const (
	AuditUserCreated          AuditAction = "USER_CREATED"
	AuditUserUpdated          AuditAction = "USER_UPDATED"
	AuditUserDeactivated      AuditAction = "USER_DEACTIVATED"
	AuditUserReactivated      AuditAction = "USER_REACTIVATED"
	AuditUserRoleChanged      AuditAction = "USER_ROLE_CHANGED"
	AuditPasswordResetByAdmin AuditAction = "PASSWORD_RESET_BY_ADMIN"
	AuditPasswordChanged      AuditAction = "PASSWORD_CHANGED"
	AuditLoginFailedRepeated  AuditAction = "LOGIN_FAILED_REPEATED"
	AuditAccountLocked        AuditAction = "ACCOUNT_LOCKED"
	AuditRefreshReuse         AuditAction = "REFRESH_TOKEN_REUSE"
	AuditRefreshGraceHit      AuditAction = "REFRESH_TOKEN_GRACE_HIT"
	AuditSessionRevoked       AuditAction = "SESSION_REVOKED"

	AuditHolidayCreated AuditAction = "HOLIDAY_CREATED"
	AuditHolidayUpdated AuditAction = "HOLIDAY_UPDATED"
	AuditHolidayDeleted AuditAction = "HOLIDAY_DELETED"
	AuditHolidaySynced  AuditAction = "HOLIDAY_SYNCED"
	// MarkYearReady dipakai instalasi tanpa provider atau input manual penuh.
	AuditHolidayYearReady   AuditAction = "HOLIDAY_YEAR_MARKED_READY"
	AuditHolidayYearUnready AuditAction = "HOLIDAY_YEAR_UNMARKED_READY"

	AuditLeaveSubmitted           AuditAction = "LEAVE_SUBMITTED"
	AuditLeaveApproved            AuditAction = "LEAVE_APPROVED"
	AuditLeaveRejected            AuditAction = "LEAVE_REJECTED"
	AuditLeaveCancelledByOwner    AuditAction = "LEAVE_CANCELLED_BY_OWNER"
	AuditLeaveCancelledByAdmin    AuditAction = "LEAVE_CANCELLED_BY_ADMIN"
	AuditLeaveCancelledOnDeactive AuditAction = "LEAVE_CANCELLED_ON_DEACTIVATION"
	AuditLeaveRecalculated        AuditAction = "LEAVE_RECALCULATED"
	AuditCertificateAdded         AuditAction = "CERTIFICATE_ADDED"
	AuditCertificateReplaced      AuditAction = "CERTIFICATE_REPLACED"
	AuditCertificateReviewed      AuditAction = "CERTIFICATE_REVIEWED"
	AuditCertificatePurged        AuditAction = "CERTIFICATE_PURGED"
	AuditAttachmentDeleteFailed   AuditAction = "ATTACHMENT_DELETE_FAILED"
	AuditLeaveQuotaAdjusted       AuditAction = "LEAVE_QUOTA_ADJUSTED"
	AuditNegativeBalanceConfirmed AuditAction = "NEGATIVE_BALANCE_CONFIRMED"

	AuditReimbursementSubmitted        AuditAction = "REIMBURSEMENT_SUBMITTED"
	AuditReimbursementApproved         AuditAction = "REIMBURSEMENT_APPROVED"
	AuditReimbursementRejected         AuditAction = "REIMBURSEMENT_REJECTED"
	AuditReimbursementCancelledByOwner AuditAction = "REIMBURSEMENT_CANCELLED_BY_OWNER"
	AuditReimbursementCancelledByAdmin AuditAction = "REIMBURSEMENT_CANCELLED_BY_ADMIN"
	AuditReimbursementCancelledOnDeact AuditAction = "REIMBURSEMENT_CANCELLED_ON_DEACTIVATION"
	AuditReimbursementPaid             AuditAction = "REIMBURSEMENT_PAID"
	AuditReimbursementCategoryCreated  AuditAction = "REIMBURSEMENT_CATEGORY_CREATED"
	AuditReimbursementCategoryUpdated  AuditAction = "REIMBURSEMENT_CATEGORY_UPDATED"
)

type ReimbursementStatus string

const (
	ReimbStatusPending   ReimbursementStatus = "PENDING"
	ReimbStatusApproved  ReimbursementStatus = "APPROVED"
	ReimbStatusRejected  ReimbursementStatus = "REJECTED"
	ReimbStatusCancelled ReimbursementStatus = "CANCELLED"
	ReimbStatusPaid      ReimbursementStatus = "PAID"
)

type NotificationKind string

const (
	NotifLeaveSubmitted       NotificationKind = "LEAVE_SUBMITTED"
	NotifLeaveDecided         NotificationKind = "LEAVE_DECIDED"
	NotifCertificateInvalid   NotificationKind = "CERTIFICATE_INVALID"
	NotifCertificateReminder  NotificationKind = "CERTIFICATE_REMINDER"
	NotifReimbursementSubmit  NotificationKind = "REIMBURSEMENT_SUBMITTED"
	NotifReimbursementDecided NotificationKind = "REIMBURSEMENT_DECIDED"
	NotifSessionRevoked       NotificationKind = "SESSION_REVOKED"
)

type NotificationStatus string

const (
	NotifStatusPending NotificationStatus = "PENDING"
	NotifStatusSent    NotificationStatus = "SENT"
	NotifStatusFailed  NotificationStatus = "FAILED"
)

type RequestStatus string

const (
	StatusPending   RequestStatus = "PENDING"
	StatusApproved  RequestStatus = "APPROVED"
	StatusRejected  RequestStatus = "REJECTED"
	StatusCancelled RequestStatus = "CANCELLED"
)

func (s RequestStatus) IsActive() bool {
	return s == StatusPending || s == StatusApproved
}

type CancelReason string

const (
	CancelByEmployee       CancelReason = "EMPLOYEE_CANCELLED"
	CancelByAdmin          CancelReason = "ADMIN_CANCELLED"
	CancelUserDeactivated  CancelReason = "USER_DEACTIVATED"
	CancelEmployeeInactive CancelReason = "EMPLOYEE_INACTIVE"
)

type CertificateReviewStatus string

const (
	CertificatePendingReview CertificateReviewStatus = "PENDING_REVIEW"
	CertificateValid         CertificateReviewStatus = "VALID"
	CertificateInvalid       CertificateReviewStatus = "INVALID"
)
