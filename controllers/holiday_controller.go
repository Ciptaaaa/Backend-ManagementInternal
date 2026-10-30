package controllers

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/Ciptaaaa/Backend-ManagementInternal/dto"
	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/response"
)

type HolidayController struct {
	holidays *services.HolidayService
	loc      *time.Location
}

func NewHolidayController(h *services.HolidayService, loc *time.Location) *HolidayController {
	return &HolidayController{holidays: h, loc: loc}
}

// PublicList dipakai karyawan untuk melihat hari libur. Admin memakai endpoint
// yang sama dengan include_inactive=true.
func (h *HolidayController) List(c fiber.Ctx) error {
	years := h.parseYears(c)
	includeInactive := c.Query("include_inactive") == "true"
	if includeInactive {
		if actor, ok := middleware.GetAuthUser(c); !ok || actor.Role != string(models.RoleAdmin) {
			includeInactive = false
		}
	}

	rows, err := h.holidays.List(c.Context(), years, includeInactive)
	if err != nil {
		return err
	}
	out := make([]dto.HolidayResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, dto.HolidayResponse{
			ID: r.ID, Date: r.Date, Name: r.Name, Description: r.Description,
			Type: r.Type, Source: r.Source, IsActive: r.IsActive,
			IsOverridden: r.IsOverridden, OverrideNote: r.OverrideNote,
			LastSyncedAt: utcOrNil(r.LastSyncedAt),
		})
	}
	return c.JSON(response.Success(out))
}

func (h *HolidayController) parseYears(c fiber.Ctx) []int {
	current := h.locNow().Year()
	raw := c.Query("year")
	if raw == "" {
		return []int{current, current + 1}
	}
	y, err := strconv.Atoi(raw)
	if err != nil || y < 1900 || y > 2200 {
		return []int{current, current + 1}
	}
	return []int{y}
}

func (h *HolidayController) locNow() time.Time {
	return time.Now().In(h.loc)
}

// AdminSync memicu sinkronisasi manual. Ini satu-satunya jalur selain job
// terjadwal yang memanggil provider (memakai kredit API).
func (h *HolidayController) AdminSync(c fiber.Ctx) error {
	year := h.locNow().Year()
	if raw := c.Query("year"); raw != "" {
		y, err := strconv.Atoi(raw)
		if err != nil || y < 1900 || y > 2200 {
			return apperror.Validation([]apperror.FieldError{{
				Field: "year", Message: "tahun tidak valid",
			}})
		}
		year = y
	}

	res, err := h.holidays.Sync(c.Context(), year)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(dto.SyncHolidayResponse{
		Year: res.Year, Status: res.Status, ItemsReceived: res.ItemsReceived,
		ItemsUpserted: res.ItemsUpserted, NeedsRecalculation: res.NeedsRecalculation,
		Message: res.Message,
	}))
}

func (h *HolidayController) AdminCreate(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	var req dto.CreateHolidayRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	date, err := time.ParseInLocation("2006-01-02", req.Date, h.loc)
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "date", Message: "format harus YYYY-MM-DD"}})
	}

	v, err := h.holidays.Create(c.Context(), services.CreateHolidayInput{
		Date: date, Name: req.Name, Description: req.Description,
		Type: models.HolidayType(req.Type), ActorID: actor.ID,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(response.Success(h.mapOne(v)))
}

func (h *HolidayController) AdminUpdate(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.UpdateHolidayRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}

	in := services.UpdateHolidayInput{
		ID: id, Name: req.Name, IsActive: req.IsActive,
		OverrideNote: req.OverrideNote, ActorID: actor.ID,
	}
	if req.Type != nil {
		t := models.HolidayType(*req.Type)
		in.Type = &t
	}

	v, err := h.holidays.Update(c.Context(), in)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapOne(v)))
}

func (h *HolidayController) AdminDelete(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.holidays.Delete(c.Context(), id, actor.ID); err != nil {
		return err
	}
	return c.JSON(response.Success(map[string]string{"message": "Hari libur dihapus"}))
}

func (h *HolidayController) AdminSyncLogs(c fiber.Ctx) error {
	var yearPtr *int
	if raw := c.Query("year"); raw != "" {
		y, err := strconv.Atoi(raw)
		if err == nil {
			yearPtr = &y
		}
	}
	limit, _ := strconv.Atoi(c.Query("limit"))

	logs, err := h.holidays.SyncLogs(c.Context(), yearPtr, limit)
	if err != nil {
		return err
	}
	out := make([]dto.SyncLogResponse, 0, len(logs))
	for _, l := range logs {
		out = append(out, dto.SyncLogResponse{
			ID: l.ID, Year: l.Year, Status: string(l.Status), Provider: l.Provider,
			ItemsReceived: l.ItemsReceived, ItemsUpserted: l.ItemsUpserted,
			Error: l.Error, NeedsRecalculation: l.NeedsRecalculation,
			CreatedAt: utils.UTC(l.CreatedAt),
		})
	}
	return c.JSON(response.Success(out))
}

func (h *HolidayController) mapOne(v *services.HolidayView) dto.HolidayResponse {
	return dto.HolidayResponse{
		ID: v.ID, Date: v.Date, Name: v.Name, Description: v.Description,
		Type: v.Type, Source: v.Source, IsActive: v.IsActive,
		IsOverridden: v.IsOverridden, OverrideNote: v.OverrideNote,
		LastSyncedAt: utcOrNil(v.LastSyncedAt),
	}
}

type MarkYearReadyRequest struct {
	Year int    `json:"year" validate:"required,min=1900,max=2200"`
	Note string `json:"note" validate:"max=500"`
}

// AdminMarkYearReady menandai tahun siap dipakai tanpa sinkronisasi.
// Wajib untuk instalasi HOLIDAY_PROVIDER=none, karena tanpa ini semua
// pengajuan cuti ditolak HOLIDAYS_NOT_LOADED.
func (h *HolidayController) AdminMarkYearReady(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	var req MarkYearReadyRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	if err := h.holidays.MarkYearReady(c.Context(), services.MarkYearReadyInput{
		Year: req.Year, ActorID: actor.ID, Note: req.Note,
	}); err != nil {
		return err
	}
	return c.JSON(response.Success(map[string]any{
		"year": req.Year, "ready": true,
		"message": "Tahun ditandai siap; pengajuan cuti untuk tahun ini sekarang diterima",
	}))
}

// AdminUnmarkYearReady membatalkan penandaan tahun siap.
func (h *HolidayController) AdminUnmarkYearReady(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	year, err := strconv.Atoi(c.Params("year"))
	if err != nil || year < 1900 || year > 2200 {
		return apperror.Validation([]apperror.FieldError{{
			Field: "year", Message: "tahun tidak valid",
		}})
	}
	if err := h.holidays.UnmarkYearReady(c.Context(), year, actor.ID); err != nil {
		return err
	}
	return c.JSON(response.Success(map[string]any{"year": year, "ready": false}))
}
