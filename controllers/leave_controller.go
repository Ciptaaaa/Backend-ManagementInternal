package controllers

import (
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/dto"
	"github.com/Ciptaaaa/Backend-ManagementInternal/middleware"
	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/apperror"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils/response"
)

type LeaveController struct {
	leave *services.LeaveService
	loc   *time.Location
}

func NewLeaveController(leave *services.LeaveService, loc *time.Location) *LeaveController {
	return &LeaveController{leave: leave, loc: loc}
}

func (h *LeaveController) ListTypes(c fiber.Ctx) error {
	types, err := h.leave.ListLeaveTypes(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(response.Success(types))
}

func (h *LeaveController) MyBalance(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	year := time.Now().In(h.loc).Year()
	if raw := c.Query("year"); raw != "" {
		parsed, err := time.Parse("2006", raw)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "year", Message: "format tahun tidak valid"}})
		}
		year = parsed.Year()
	}
	balances, err := h.leave.BalanceForUser(c.Context(), actor.ID, year)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(balances))
}

func (h *LeaveController) Preview(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	var req dto.PreviewLeaveRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	start, err := h.parseDate(req.StartDate, "start_date")
	if err != nil {
		return err
	}
	end, err := h.parseDate(req.EndDate, "end_date")
	if err != nil {
		return err
	}

	res, err := h.leave.Preview(c.Context(), services.PreviewInput{
		UserID:         actor.ID,
		LeaveTypeID:    req.LeaveTypeID,
		StartDate:      start,
		EndDate:        end,
		HasCertificate: req.HasCertificate,
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(res))
}

func (h *LeaveController) Submit(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}

	var req dto.SubmitLeaveRequest
	form, err := c.MultipartForm()
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Gunakan multipart/form-data"}})
	}
	req.LeaveTypeID, err = uuid.Parse(firstForm(form.Value["leave_type_id"]))
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "leave_type_id", Message: "leave_type_id tidak valid"}})
	}
	req.StartDate = firstForm(form.Value["start_date"])
	req.EndDate = firstForm(form.Value["end_date"])
	req.Reason = firstForm(form.Value["reason"])
	if err := utils.Validate(&req); err != nil {
		return err
	}
	start, err := h.parseDate(req.StartDate, "start_date")
	if err != nil {
		return err
	}
	end, err := h.parseDate(req.EndDate, "end_date")
	if err != nil {
		return err
	}

	input := services.SubmitInput{
		UserID:      actor.ID,
		LeaveTypeID: req.LeaveTypeID,
		StartDate:   start,
		EndDate:     end,
		Reason:      req.Reason,
	}

	files := form.File["certificates"]
	if len(files) > 1 {
		return apperror.Unprocessable("FILE_TOO_MANY", "Maksimal satu surat dokter per pengajuan")
	}
	if len(files) == 1 {
		upload, err := readUpload(files[0])
		if err != nil {
			return err
		}
		input.Certificate = upload
	}

	lr, err := h.leave.Submit(c.Context(), input)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(response.Success(h.mapLeave(lr, false)))
}

func (h *LeaveController) UpsertCertificate(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	leaveID, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	form, err := c.MultipartForm()
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Gunakan multipart/form-data"}})
	}
	files := form.File["certificate"]
	if len(files) == 0 {
		files = form.File["certificates"]
	}
	if len(files) != 1 {
		return apperror.Validation([]apperror.FieldError{{Field: "certificate", Message: "Satu file surat wajib dikirim"}})
	}
	upload, err := readUpload(files[0])
	if err != nil {
		return err
	}
	att, err := h.leave.UpsertCertificate(c.Context(), actor.ID, leaveID, *upload)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(dto.CertificateDTO{
		ID:           att.ID,
		OriginalName: att.OriginalName,
		MimeType:     att.MimeType,
		SizeBytes:    att.SizeBytes,
		ReviewStatus: string(att.ReviewStatus),
		ReviewNote:   att.ReviewNote,
		ReviewedAt:   att.ReviewedAt,
		CreatedAt:    utils.UTC(att.CreatedAt),
	}))
}

func (h *LeaveController) ListMine(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	q := utils.NewListQuery(c.Query("page"), c.Query("limit"))
	query := dto.LeaveListQuery{Page: q.Page, Limit: q.Limit}
	if raw := c.Query("status"); raw != "" {
		status := models.RequestStatus(raw)
		query.Status = &status
	}
	rows, total, err := h.leave.ListMine(c.Context(), actor.ID, query)
	if err != nil {
		return err
	}
	return c.JSON(response.Paginated(h.mapLeaveList(rows, false), response.NewMeta(q.Page, q.Limit, total)))
}

func (h *LeaveController) AdminList(c fiber.Ctx) error {
	q := utils.NewListQuery(c.Query("page"), c.Query("limit"))
	query := dto.LeaveListQuery{Page: q.Page, Limit: q.Limit}
	if raw := c.Query("status"); raw != "" {
		status := models.RequestStatus(raw)
		query.Status = &status
	}
	if raw := c.Query("user_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "user_id", Message: "user_id tidak valid"}})
		}
		query.UserID = &id
	}
	if c.Query("certificate_pending") == "true" {
		query.CertPending = true
	}
	if raw := c.Query("duplicate_suspected"); raw == "true" || raw == "false" {
		flag := raw == "true"
		query.DuplicateSuspect = &flag
	}
	rows, total, err := h.leave.ListAll(c.Context(), query)
	if err != nil {
		return err
	}
	return c.JSON(response.Paginated(h.mapLeaveList(rows, true), response.NewMeta(q.Page, q.Limit, total)))
}

func (h *LeaveController) Get(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	role := models.Role(actor.Role)
	lr, attachments, err := h.leave.Detail(c.Context(), actor.ID, role, id)
	if err != nil {
		return err
	}

	isAdmin := role == models.RoleAdmin
	conflicts, err := h.leave.Conflicts(c.Context(), lr, isAdmin)
	if err != nil {
		return err
	}

	resp := h.mapLeave(lr, isAdmin)
	resp.ConflictsCount = len(conflicts)
	if isAdmin {
		for _, cf := range conflicts {
			resp.Conflicts = append(resp.Conflicts, dto.LeaveConflictDTO{Name: cf.Name})
		}
	}
	for _, att := range attachments {
		resp.Certificates = append(resp.Certificates, dto.CertificateDTO{
			ID:           att.ID,
			OriginalName: att.OriginalName,
			MimeType:     att.MimeType,
			SizeBytes:    att.SizeBytes,
			ReviewStatus: string(att.ReviewStatus),
			ReviewNote:   att.ReviewNote,
			ReviewedAt:   att.ReviewedAt,
			CreatedAt:    utils.UTC(att.CreatedAt),
		})
	}
	return c.JSON(response.Success(resp))
}

func (h *LeaveController) CancelMine(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	lr, err := h.leave.CancelByOwner(c.Context(), services.CancelInput{
		ActorID: actor.ID,
		LeaveID: id,
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapLeave(lr, false)))
}

func (h *LeaveController) AdminApprove(c fiber.Ctx) error {
	return h.decide(c, true)
}

func (h *LeaveController) AdminReject(c fiber.Ctx) error {
	return h.decide(c, false)
}

func (h *LeaveController) decide(c fiber.Ctx, approve bool) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.DecideLeaveRequest
	if len(c.Body()) > 0 {
		if err := c.Bind().JSON(&req); err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
		}
	}
	in := services.DecideInput{
		AdminID: actor.ID, LeaveID: id, Note: req.Note,
		ConfirmNegativeBalance: req.ConfirmNegativeBalance,
	}

	var lr *models.LeaveRequest
	if approve {
		lr, err = h.leave.Approve(c.Context(), in)
	} else {
		lr, err = h.leave.Reject(c.Context(), in)
	}
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapLeave(lr, true)))
}

func (h *LeaveController) AdminCancel(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.AdminCancelLeaveRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	lr, err := h.leave.CancelByAdmin(c.Context(), services.AdminCancelInput{
		AdminID: actor.ID, LeaveID: id, Reason: req.Reason,
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapLeave(lr, true)))
}

func (h *LeaveController) AdminReviewCertificate(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	leaveID, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	attachmentID, err := parseUUIDParam(c, "attachmentId")
	if err != nil {
		return err
	}
	var req dto.ReviewCertificateRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	res, err := h.leave.ReviewCertificate(c.Context(), services.ReviewCertificateInput{
		AdminID:                actor.ID,
		LeaveID:                leaveID,
		AttachmentID:           attachmentID,
		Status:                 models.CertificateReviewStatus(req.Status),
		Note:                   req.Note,
		ConfirmNegativeBalance: req.ConfirmNegativeBalance,
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(res))
}

func (h *LeaveController) DownloadCertificate(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	leaveID, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	attachmentID, err := parseUUIDParam(c, "attachmentId")
	if err != nil {
		return err
	}
	stream, err := h.leave.DownloadCertificate(c.Context(), actor.ID, models.Role(actor.Role), leaveID, attachmentID)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, stream.MimeType)
	c.Set(fiber.HeaderContentDisposition, "inline")
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	if stream.Size > 0 {
		return c.SendStream(stream.Body, int(stream.Size))
	}
	return c.SendStream(stream.Body)
}

func (h *LeaveController) AdminRecalculate(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	var req dto.RecalculateLeaveRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	res, err := h.leave.Recalculate(c.Context(), services.RecalculateInput{
		AdminID:                actor.ID,
		Year:                   req.Year,
		UserID:                 req.UserID,
		ConfirmNegativeBalance: req.ConfirmNegativeBalance,
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(res))
}

func (h *LeaveController) mapLeaveList(rows []models.LeaveRequest, admin bool) []dto.LeaveRequestResponse {
	out := make([]dto.LeaveRequestResponse, 0, len(rows))
	for i := range rows {
		out = append(out, h.mapLeave(&rows[i], admin))
	}
	return out
}

// mapLeave menyusun DTO sesuai peran: nama rekan hanya diberikan ke admin.
func (h *LeaveController) mapLeave(lr *models.LeaveRequest, admin bool) dto.LeaveRequestResponse {
	resp := dto.LeaveRequestResponse{
		ID:               lr.ID,
		UserID:           lr.UserID,
		LeaveTypeID:      lr.LeaveTypeID,
		LeaveYear:        lr.LeaveYear,
		StartDate:        lr.StartDate.In(h.loc).Format("2006-01-02"),
		EndDate:          lr.EndDate.In(h.loc).Format("2006-01-02"),
		TotalDays:        lr.TotalDays,
		DeductedDays:     lr.DeductedDays,
		CertificateDueAt: utcOrNil(lr.CertificateDueAt),
		DuplicateSuspect: lr.DuplicateSuspected,
		Reason:           lr.Reason,
		Status:           lr.Status,
		ReviewNote:       lr.ReviewNote,
		ReviewedAt:       utcOrNil(lr.ReviewedAt),
		CancelReason:     lr.CancelReason,
		CreatedAt:        utils.UTC(lr.CreatedAt),
	}
	return resp
}

func utcOrNil(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func (h *LeaveController) parseDate(raw, field string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02", raw, h.loc)
	if err != nil {
		return time.Time{}, apperror.Validation([]apperror.FieldError{{
			Field: field, Message: "format tanggal harus YYYY-MM-DD",
		}})
	}
	return t, nil
}
