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
)
