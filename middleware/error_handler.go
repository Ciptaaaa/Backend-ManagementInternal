package middleware

import (
	"log/slog"

	"github.com/gofiber/fiber/v3"

	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/response"
)

// ErrorHandler menerjemahkan error menjadi response JSON. Error tak dikenal
// di-log lengkap (dengan request_id); client hanya menerima pesan generik.
func ErrorHandler(log *slog.Logger) fiber.ErrorHandler {
	return func(c fiber.Ctx, err error) error {
		requestID := GetRequestID(c)

		appErr, ok := err.(*apperror.AppError)
		if !ok {
			if fiberErr, isFiber := err.(*fiber.Error); isFiber {
				appErr = apperror.New(
					statusToCode(fiberErr.Code),
					fiberErr.Message,
					fiberErr.Code,
				)
			} else {
				log.Error("unhandled error",
					"request_id", requestID,
					"method", c.Method(),
					"path", c.Path(),
					"error", err.Error(),
				)
				appErr = apperror.Internal(err)
			}
		}

		switch {
		case appErr.HTTPStatus >= 500:
			log.Error("server_error",
				"request_id", requestID,
				"code", appErr.Code,
				"path", c.Path(),
			)
		case appErr.HTTPStatus >= 400 && appErr.Code != apperror.CodeValidationError:
			log.Warn("business_error",
				"request_id", requestID,
				"code", appErr.Code,
				"path", c.Path(),
			)
		}

		return c.Status(appErr.HTTPStatus).JSON(response.Error(appErr, requestID))
	}
}

func statusToCode(status int) string {
	switch status {
	case fiber.StatusBadRequest:
		return apperror.CodeValidationError
	case fiber.StatusUnauthorized:
		return apperror.CodeUnauthorized
	case fiber.StatusForbidden:
		return apperror.CodeForbidden
	case fiber.StatusNotFound:
		return apperror.CodeNotFound
	case fiber.StatusConflict:
		return apperror.CodeConflict
	case fiber.StatusRequestEntityTooLarge:
		return apperror.CodeFileTooLarge
	default:
		return apperror.CodeInternalError
	}
}
