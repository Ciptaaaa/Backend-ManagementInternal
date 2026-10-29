package apperror

const (
	CodeValidationError  = "VALIDATION_ERROR"
	CodeUnauthorized     = "UNAUTHORIZED"
	CodeInvalidCreds     = "INVALID_CREDENTIALS"
	CodeAccountLocked    = "ACCOUNT_LOCKED"
	CodeForbidden        = "FORBIDDEN"
	CodeNotFound         = "NOT_FOUND"
	CodeConflict         = "CONFLICT"
	CodeRateLimited      = "RATE_LIMITED"
	CodeInternalError    = "INTERNAL_ERROR"
	CodeServiceUnavail   = "SERVICE_UNAVAILABLE"
	CodeStorageError     = "STORAGE_ERROR"
	CodeFileTooLarge     = "FILE_TOO_LARGE"
	CodeFileTooMany      = "FILE_TOO_MANY"
	CodeUnsupportedType  = "UNSUPPORTED_FILE_TYPE"
	CodeImageTooSmall    = "IMAGE_TOO_SMALL"
	CodeImageTooLarge    = "IMAGE_TOO_LARGE"
	CodeLastAdminProtect = "LAST_ADMIN_PROTECTION"
	CodeInvalidStatus    = "INVALID_STATUS_TRANSITION"
	CodeMustChangePass   = "MUST_CHANGE_PASSWORD"
	CodeRefreshReuse     = "REFRESH_TOKEN_REUSE"
)

func Unauthorized(msg string) *AppError {
	if msg == "" {
		msg = "Sesi tidak valid atau telah berakhir"
	}
	return New(CodeUnauthorized, msg, 401)
}

func Forbidden(msg string) *AppError {
	if msg == "" {
		msg = "Anda tidak memiliki akses"
	}
	return New(CodeForbidden, msg, 403)
}

func NotFound(msg string) *AppError {
	if msg == "" {
		msg = "Data tidak ditemukan"
	}
	return New(CodeNotFound, msg, 404)
}

func Conflict(code, msg string) *AppError {
	return New(code, msg, 409)
}

func Unprocessable(code, msg string) *AppError {
	return New(code, msg, 422)
}
