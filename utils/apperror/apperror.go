package apperror

import "net/http"

type AppError struct {
	Code       string       `json:"code"`
	Message    string       `json:"message"`
	HTTPStatus int          `json:"-"`
	Details    []FieldError `json:"details,omitempty"`
}

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e *AppError) Error() string {
	return e.Code + ": " + e.Message
}

func New(code, message string, status int) *AppError {
	return &AppError{Code: code, Message: message, HTTPStatus: status}
}

func (e *AppError) WithDetails(details []FieldError) *AppError {
	clone := *e
	clone.Details = details
	return &clone
}

func Validation(details []FieldError) *AppError {
	return &AppError{
		Code:       CodeValidationError,
		Message:    "Input tidak valid",
		HTTPStatus: http.StatusUnprocessableEntity,
		Details:    details,
	}
}

func Internal(err error) *AppError {
	e := New(CodeInternalError, "Terjadi kesalahan pada server", http.StatusInternalServerError)
	return e
}
