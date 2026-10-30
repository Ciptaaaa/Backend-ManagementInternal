package middleware

import (
	"github.com/gofiber/fiber/v3"

	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
)

// MaxAuthBodyBytes adalah batas body untuk endpoint autentikasi. BodyLimit
// global dinaikkan agar multipart lampiran tertampung, sehingga endpoint JSON
// kecil seperti login perlu batas sendiri: tanpa ini penyerang tanpa
// autentikasi bisa mengirim body berukuran besar berulang kali untuk
// menghabiskan memori dan bandwidth.
const MaxAuthBodyBytes = 64 * 1024

// BodyLimit menolak request yang Content-Length atau body sebenarnya melebihi
// batas. Dua pemeriksaan dipakai karena klien bisa mengirim chunked tanpa
// Content-Length.
func BodyLimit(maxBytes int64) fiber.Handler {
	return func(c fiber.Ctx) error {
		if size := int64(c.Request().Header.ContentLength()); size > maxBytes {
			return apperror.New(apperror.CodeFileTooLarge,
				"Ukuran request melebihi batas", fiber.StatusRequestEntityTooLarge)
		}
		if int64(len(c.Body())) > maxBytes {
			return apperror.New(apperror.CodeFileTooLarge,
				"Ukuran request melebihi batas", fiber.StatusRequestEntityTooLarge)
		}
		return c.Next()
	}
}
