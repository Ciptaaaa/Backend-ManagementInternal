package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type User struct {
	ID                 uuid.UUID      `gorm:"type:uuid;primaryKey" json:"id"`
	Name               string         `gorm:"type:varchar(100);not null" json:"name"`
	Email              string         `gorm:"type:varchar(150);not null;uniqueIndex" json:"email"`
	PasswordHash       string         `gorm:"type:varchar(255);not null" json:"-"`
	Role               Role           `gorm:"type:varchar(20);not null" json:"role"`
	Position           *string        `gorm:"type:varchar(100)" json:"position"`
	Department         *string        `gorm:"type:varchar(100)" json:"department"`
	JoinDate           *time.Time     `gorm:"type:date" json:"join_date"`
	IsActive           bool           `gorm:"not null;default:true" json:"is_active"`
	MustChangePassword bool           `gorm:"not null;default:true" json:"must_change_password"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DeletedAt          gorm.DeletedAt `gorm:"index" json:"-"`
}

func (User) TableName() string { return "users" }
