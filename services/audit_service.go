package services

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
	"github.com/Ciptaaaa/Backend-ManagementInternal/repository"
)

type AuditService struct {
	repo  repository.AuditLogRepository
	clock Clock
}

func NewAuditService(repo repository.AuditLogRepository, clock Clock) *AuditService {
	return &AuditService{repo: repo, clock: clock}
}

type AuditInput struct {
	ActorID    *uuid.UUID
	Action     models.AuditAction
	EntityType string
	EntityID   *uuid.UUID
	Metadata   any
	IP         string
}

func (s *AuditService) Record(ctx context.Context, in AuditInput) error {
	meta, err := repository.MarshalMetadata(in.Metadata)
	if err != nil {
		return err
	}
	log := &models.AuditLog{
		ID:         uuid.New(),
		ActorID:    in.ActorID,
		Action:     in.Action,
		EntityType: in.EntityType,
		EntityID:   in.EntityID,
		Metadata:   meta,
		IP:         in.IP,
		CreatedAt:  s.clock.Now(),
	}
	if err := s.repo.Create(ctx, log); err != nil {
		return fmt.Errorf("record audit: %w", err)
	}
	return nil
}
