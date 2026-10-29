package response

import (
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

type APIResponse struct {
	Success   bool          `json:"success"`
	Data      any           `json:"data,omitempty"`
	Meta      *Meta         `json:"meta,omitempty"`
	Error     *ErrorPayload `json:"error,omitempty"`
	RequestID string        `json:"request_id,omitempty"`
}

type Meta struct {
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	Total      int64 `json:"total"`
	TotalPages int   `json:"total_pages"`
}

type ErrorPayload struct {
	Code    string                `json:"code"`
	Message string                `json:"message"`
	Details []apperror.FieldError `json:"details,omitempty"`
}

func Success(data any) APIResponse {
	return APIResponse{Success: true, Data: data}
}

func Paginated(data any, meta Meta) APIResponse {
	return APIResponse{Success: true, Data: data, Meta: &meta}
}

func Error(err *apperror.AppError, requestID string) APIResponse {
	return APIResponse{
		Success: false,
		Error: &ErrorPayload{
			Code:    err.Code,
			Message: err.Message,
			Details: err.Details,
		},
		RequestID: requestID,
	}
}

func NewMeta(page, limit int, total int64) Meta {
	totalPages := 0
	if limit > 0 {
		totalPages = int((total + int64(limit) - 1) / int64(limit))
	}
	return Meta{Page: page, Limit: limit, Total: total, TotalPages: totalPages}
}
