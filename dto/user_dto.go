package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/utils"
)

type CreateUserRequest struct {
	Name       string      `json:"name" validate:"required,min=1,max=100"`
	Email      string      `json:"email" validate:"required,email,max=150"`
	Password   string      `json:"password" validate:"required,min=10,max=72"`
	Role       models.Role `json:"role" validate:"required,oneof=EMPLOYEE ADMIN"`
	Position   *string     `json:"position" validate:"omitempty,max=100"`
	Department *string     `json:"department" validate:"omitempty,max=100"`
	JoinDate   *string     `json:"join_date" validate:"omitempty,datetime=2006-01-02"`
}

type UpdateUserRequest struct {
	Name       *string      `json:"name" validate:"omitempty,min=1,max=100"`
	Role       *models.Role `json:"role" validate:"omitempty,oneof=EMPLOYEE ADMIN"`
	Position   *string      `json:"position" validate:"omitempty,max=100"`
	Department *string      `json:"department" validate:"omitempty,max=100"`
	JoinDate   *string      `json:"join_date" validate:"omitempty,datetime=2006-01-02"`
}

type SetUserStatusRequest struct {
	IsActive *bool `json:"is_active" validate:"required"`
}

type ResetPasswordRequest struct {
	NewPassword string `json:"new_password" validate:"required,min=10,max=72"`
}

type UserListQuery struct {
	Search string
	Role   *models.Role
	Active *bool
	Page   int
	Limit  int
}

type UserResponse struct {
	ID                 uuid.UUID   `json:"id"`
	Name               string      `json:"name"`
	Email              string      `json:"email"`
	Role               models.Role `json:"role"`
	Position           *string     `json:"position"`
	Department         *string     `json:"department"`
	JoinDate           *string     `json:"join_date,omitempty"`
	IsActive           bool        `json:"is_active"`
	MustChangePassword bool        `json:"must_change_password"`
	CreatedAt          time.Time   `json:"created_at"`
	UpdatedAt          time.Time   `json:"updated_at"`
}

func NewUserResponse(u *models.User) UserResponse {
	var join *string
	if u.JoinDate != nil {
		s := u.JoinDate.Format("2006-01-02")
		join = &s
	}
	return UserResponse{
		ID:                 u.ID,
		Name:               u.Name,
		Email:              u.Email,
		Role:               u.Role,
		Position:           u.Position,
		Department:         u.Department,
		JoinDate:           join,
		IsActive:           u.IsActive,
		MustChangePassword: u.MustChangePassword,
		CreatedAt:          utils.UTC(u.CreatedAt),
		UpdatedAt:          utils.UTC(u.UpdatedAt),
	}
}

func NewUserList(users []models.User) []UserResponse {
	out := make([]UserResponse, 0, len(users))
	for i := range users {
		out = append(out, NewUserResponse(&users[i]))
	}
	return out
}
