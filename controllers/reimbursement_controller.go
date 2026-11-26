package controllers

import (
	"strconv"
	"strings"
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

type ReimbursementController struct {
	reimb *services.ReimbursementService
	loc   *time.Location
}

func NewReimbursementController(reimb *services.ReimbursementService, loc *time.Location) *ReimbursementController {
	return &ReimbursementController{reimb: reimb, loc: loc}
}

func (h *ReimbursementController) ListCategories(c fiber.Ctx) error {
	rows, err := h.reimb.ListActiveCategories(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(response.Success(mapCategoryList(rows)))
}

func (h *ReimbursementController) AdminListCategories(c fiber.Ctx) error {
	rows, err := h.reimb.ListAllCategories(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(response.Success(mapCategoryList(rows)))
}

func (h *ReimbursementController) AdminCreateCategory(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	var req dto.CreateReimbursementCategoryRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	cat, err := h.reimb.CreateCategory(c.Context(), services.CreateCategoryInput{
		AdminID:   actor.ID,
		Code:      req.Code,
		Name:      req.Name,
		MaxAmount: req.MaxAmount,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(response.Success(mapCategory(cat)))
}

func (h *ReimbursementController) AdminUpdateCategory(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.UpdateReimbursementCategoryRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	cat, err := h.reimb.UpdateCategory(c.Context(), services.UpdateCategoryInput{
		AdminID:   actor.ID,
		ID:        id,
		Name:      req.Name,
		MaxAmount: req.MaxAmount,
		ClearMax:  req.ClearMax,
		IsActive:  req.IsActive,
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(mapCategory(cat)))
}

func (h *ReimbursementController) Submit(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	form, err := c.MultipartForm()
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Gunakan multipart/form-data"}})
	}

	catID, err := uuid.Parse(firstForm(form.Value["category_id"]))
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "category_id", Message: "category_id tidak valid"}})
	}
	amount, err := strconv.ParseInt(strings.TrimSpace(firstForm(form.Value["amount"])), 10, 64)
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "amount", Message: "amount harus angka bulat"}})
	}
	var desc *string
	if rawDesc := strings.TrimSpace(firstForm(form.Value["description"])); rawDesc != "" {
		desc = &rawDesc
	}
	req := dto.SubmitReimbursementRequest{
		CategoryID:  catID,
		Title:       strings.TrimSpace(firstForm(form.Value["title"])),
		Description: desc,
		Amount:      amount,
		ExpenseDate: strings.TrimSpace(firstForm(form.Value["expense_date"])),
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	expenseDate, err := time.ParseInLocation("2006-01-02", req.ExpenseDate, h.loc)
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "expense_date", Message: "format tanggal harus YYYY-MM-DD"}})
	}

	headers := form.File["attachments"]
	if len(headers) == 0 {
		headers = form.File["attachments[]"]
	}
	if len(headers) == 0 {
		return apperror.Validation([]apperror.FieldError{{Field: "attachments", Message: "Minimal 1 lampiran struk wajib diunggah"}})
	}
	if len(headers) > MaxUploadFiles {
		return apperror.Unprocessable(apperror.CodeFileTooMany, "Maksimal 5 lampiran per pengajuan")
	}
	files := make([]services.FileUpload, 0, len(headers))
	for _, fh := range headers {
		f, err := readUpload(fh)
		if err != nil {
			return err
		}
		files = append(files, *f)
	}

	item, atts, err := h.reimb.Submit(c.Context(), services.SubmitReimbursementInput{
		UserID:      actor.ID,
		CategoryID:  req.CategoryID,
		Title:       req.Title,
		Description: req.Description,
		Amount:      req.Amount,
		ExpenseDate: expenseDate,
		Files:       files,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(response.Success(h.mapReimbursement(item, atts)))
}

func (h *ReimbursementController) ListMine(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	q, err := h.parseListQuery(c, false)
	if err != nil {
		return err
	}
	rows, total, err := h.reimb.ListMine(c.Context(), actor.ID, q)
	if err != nil {
		return err
	}
	return c.JSON(response.Paginated(h.mapReimbursementList(rows), response.NewMeta(q.Page, q.Limit, total)))
}

func (h *ReimbursementController) AdminList(c fiber.Ctx) error {
	q, err := h.parseListQuery(c, true)
	if err != nil {
		return err
	}
	rows, total, err := h.reimb.ListAll(c.Context(), q)
	if err != nil {
		return err
	}
	return c.JSON(response.Paginated(h.mapReimbursementList(rows), response.NewMeta(q.Page, q.Limit, total)))
}

func (h *ReimbursementController) Get(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	item, atts, err := h.reimb.GetDetail(c.Context(), actor.ID, models.Role(actor.Role), id)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapReimbursement(item, atts)))
}

func (h *ReimbursementController) DownloadAttachment(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	attID, err := parseUUIDParam(c, "attachmentId")
	if err != nil {
		return err
	}
	stream, err := h.reimb.DownloadAttachment(c.Context(), actor.ID, models.Role(actor.Role), id, attID)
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

func (h *ReimbursementController) CancelMine(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	item, err := h.reimb.CancelMine(c.Context(), actor.ID, id)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapReimbursement(item, nil)))
}

func (h *ReimbursementController) AdminApprove(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.ApproveReimbursementRequest
	if len(c.Body()) > 0 {
		if err := c.Bind().JSON(&req); err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
		}
		if err := utils.Validate(&req); err != nil {
			return err
		}
	}
	item, err := h.reimb.Approve(c.Context(), services.ApproveReimbursementInput{
		AdminID:        actor.ID,
		ID:             id,
		ApprovedAmount: req.ApprovedAmount,
		Note:           req.Note,
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapReimbursement(item, nil)))
}

func (h *ReimbursementController) AdminReject(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.RejectReimbursementRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	item, err := h.reimb.Reject(c.Context(), actor.ID, id, req.Note)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapReimbursement(item, nil)))
}

func (h *ReimbursementController) AdminCancel(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.AdminCancelReimbursementRequest
	if err := c.Bind().JSON(&req); err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
	}
	if err := utils.Validate(&req); err != nil {
		return err
	}
	item, err := h.reimb.AdminCancel(c.Context(), actor.ID, id, req.Reason)
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapReimbursement(item, nil)))
}

func (h *ReimbursementController) AdminMarkPaid(c fiber.Ctx) error {
	actor, ok := middleware.GetAuthUser(c)
	if !ok {
		return apperror.Unauthorized("")
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req dto.MarkPaidReimbursementRequest
	if len(c.Body()) > 0 {
		if err := c.Bind().JSON(&req); err != nil {
			return apperror.Validation([]apperror.FieldError{{Field: "body", Message: "Format JSON tidak valid"}})
		}
		if err := utils.Validate(&req); err != nil {
			return err
		}
	}
	item, err := h.reimb.MarkPaid(c.Context(), services.MarkPaidInput{
		AdminID:     actor.ID,
		ID:          id,
		PaidAt:      req.PaidAt,
		PaymentNote: req.PaymentNote,
	})
	if err != nil {
		return err
	}
	return c.JSON(response.Success(h.mapReimbursement(item, nil)))
}

func (h *ReimbursementController) parseListQuery(c fiber.Ctx, admin bool) (dto.ReimbursementListQuery, error) {
	lq := utils.NewListQuery(c.Query("page"), c.Query("limit"))
	q := dto.ReimbursementListQuery{Page: lq.Page, Limit: lq.Limit}
	if raw := c.Query("status"); raw != "" {
		st := models.ReimbursementStatus(strings.ToUpper(raw))
		q.Status = &st
	}
	if raw := c.Query("category_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return q, apperror.Validation([]apperror.FieldError{{Field: "category_id", Message: "category_id tidak valid"}})
		}
		q.CategoryID = &id
	}
	if admin {
		if raw := c.Query("user_id"); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return q, apperror.Validation([]apperror.FieldError{{Field: "user_id", Message: "user_id tidak valid"}})
			}
			q.UserID = &id
		}
		if raw := c.Query("duplicate_suspected"); raw == "true" {
			t := true
			q.Duplicate = &t
		}
	}
	return q, nil
}

func mapCategory(c *models.ReimbursementCategory) dto.ReimbursementCategoryResponse {
	return dto.ReimbursementCategoryResponse{
		ID:        c.ID,
		Code:      c.Code,
		Name:      c.Name,
		MaxAmount: c.MaxAmount,
		IsActive:  c.IsActive,
	}
}

func mapCategoryList(rows []models.ReimbursementCategory) []dto.ReimbursementCategoryResponse {
	out := make([]dto.ReimbursementCategoryResponse, 0, len(rows))
	for i := range rows {
		out = append(out, mapCategory(&rows[i]))
	}
	return out
}

func (h *ReimbursementController) mapReimbursementList(rows []models.Reimbursement) []dto.ReimbursementResponse {
	out := make([]dto.ReimbursementResponse, 0, len(rows))
	for i := range rows {
		out = append(out, h.mapReimbursement(&rows[i], nil))
	}
	return out
}

func (h *ReimbursementController) mapReimbursement(item *models.Reimbursement, atts []models.ReimbursementAttachment) dto.ReimbursementResponse {
	resp := dto.ReimbursementResponse{
		ID:                 item.ID,
		UserID:             item.UserID,
		CategoryID:         item.CategoryID,
		Title:              item.Title,
		Description:        item.Description,
		Amount:             item.Amount,
		ApprovedAmount:     item.ApprovedAmount,
		ExpenseDate:        item.ExpenseDate.In(h.loc).Format("2006-01-02"),
		Status:             item.Status,
		DuplicateSuspected: item.DuplicateSuspected,
		ReviewNote:         item.ReviewNote,
		ReviewedAt:         utcOrNil(item.ReviewedAt),
		PaidAt:             utcOrNil(item.PaidAt),
		PaymentNote:        item.PaymentNote,
		CancelReason:       item.CancelReason,
		CreatedAt:          utils.UTC(item.CreatedAt),
	}
	if len(atts) > 0 {
		resp.Attachments = make([]dto.ReimbursementAttachmentDTO, 0, len(atts))
		for _, a := range atts {
			resp.Attachments = append(resp.Attachments, dto.ReimbursementAttachmentDTO{
				ID:           a.ID,
				OriginalName: a.OriginalName,
				MimeType:     a.MimeType,
				SizeBytes:    a.SizeBytes,
				CreatedAt:    utils.UTC(a.CreatedAt),
			})
		}
	}
	return resp
}
