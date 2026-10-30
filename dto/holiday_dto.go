package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

type CreateHolidayRequest struct {
	Date        string `json:"date" validate:"required,datetime=2006-01-02"`
	Name        string `json:"name" validate:"required,min=2,max=200"`
	Description string `json:"description" validate:"max=1000"`
	Type        string `json:"type" validate:"required,oneof=NATIONAL COLLECTIVE_LEAVE"`
}

type UpdateHolidayRequest struct {
	Name         *string `json:"name" validate:"omitempty,min=2,max=200"`
	Type         *string `json:"type" validate:"omitempty,oneof=NATIONAL COLLECTIVE_LEAVE"`
	IsActive     *bool   `json:"is_active"`
	OverrideNote *string `json:"override_note" validate:"omitempty,max=500"`
}

type HolidayResponse struct {
	ID           uuid.UUID            `json:"id"`
	Date         string               `json:"date"`
	Name         string               `json:"name"`
	Description  string               `json:"description"`
	Type         models.HolidayType   `json:"type"`
	Source       models.HolidaySource `json:"source"`
	IsActive     bool                 `json:"is_active"`
	IsOverridden bool                 `json:"is_overridden"`
	OverrideNote *string              `json:"override_note"`
	LastSyncedAt *time.Time           `json:"last_synced_at"`
}

type SyncHolidayResponse struct {
	Year               int    `json:"year"`
	Status             string `json:"status"`
	ItemsReceived      int    `json:"items_received"`
	ItemsUpserted      int    `json:"items_upserted"`
	NeedsRecalculation bool   `json:"needs_recalculation"`
	Message            string `json:"message,omitempty"`
}

type SyncLogResponse struct {
	ID                 uuid.UUID `json:"id"`
	Year               int       `json:"year"`
	Status             string    `json:"status"`
	Provider           string    `json:"provider"`
	ItemsReceived      int       `json:"items_received"`
	ItemsUpserted      int       `json:"items_upserted"`
	Error              *string   `json:"error"`
	NeedsRecalculation bool      `json:"needs_recalculation"`
	CreatedAt          time.Time `json:"created_at"`
}
