package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Observer interface {
	OnAuditLogged(action, entityType string)
}

type Service struct {
	db   *db.Client
	repo Repository
	log  *slog.Logger
	obs  Observer
}

func NewService(dbClient *db.Client, repo Repository) *Service {
	return &Service{
		db:   dbClient,
		repo: repo,
		log:  slog.Default(),
	}
}

func (s *Service) SetLogger(logger *slog.Logger) {
	if s != nil && logger != nil {
		s.log = logger
	}
}

func (s *Service) SetObserver(observer Observer) {
	if s != nil {
		s.obs = observer
	}
}

type Entry struct {
	Action     string
	EntityType string
	EntityID   string
	CompanyID  *int64
	Actor      auth.Actor
	Before     []byte
	After      []byte
	DeviceID   string
	IPAddress  string
	UserAgent  string
}

func (s *Service) Log(ctx context.Context, tx pgx.Tx, e Entry) error {
	if s == nil {
		return fmt.Errorf("audit: nil service")
	}
	if e.Action == "" || e.EntityType == "" {
		return fmt.Errorf("audit: action and entity_type required")
	}

	cid := e.CompanyID
	if cid == nil && e.Actor.CompanyID > 0 {
		c := e.Actor.CompanyID
		cid = &c
	}

	devID := e.DeviceID
	if devID == "" {
		devID = e.Actor.DeviceID
	}

	row := &Log{
		CompanyID:  cid,
		Action:     e.Action,
		EntityType: e.EntityType,
	}
	if e.EntityID != "" {
		row.EntityID = &e.EntityID
	}
	if devID != "" {
		row.DeviceID = &devID
	}
	if e.IPAddress != "" {
		row.IPAddress = &e.IPAddress
	}
	if e.UserAgent != "" {
		row.UserAgent = &e.UserAgent
	}
	if len(e.Before) > 0 {
		rm := json.RawMessage(e.Before)
		row.BeforeJSON = &rm
	}
	if len(e.After) > 0 {
		rm := json.RawMessage(e.After)
		row.AfterJSON = &rm
	}

	var (
		actorKind string
		actorID   uuid.UUID
	)
	if e.Actor.IsPlatformAdmin {
		id := e.Actor.AdminID
		row.PlatformAdminID = &id
		actorKind = "platform_admin"
		actorID = id
	} else if e.Actor.UserID != uuid.Nil {
		id := e.Actor.UserID
		row.CompanyUserID = &id
		actorKind = "company_user"
		actorID = id
	} else {
		return fmt.Errorf("audit: missing actor id")
	}

	if err := s.repo.Insert(ctx, tx, row); err != nil {
		return err
	}

	if s.obs != nil {
		s.obs.OnAuditLogged(e.Action, e.EntityType)
	}

	logger := s.log
	if logger == nil {
		logger = slog.Default()
	}
	attrs := []any{
		"action", e.Action,
		"entity_type", e.EntityType,
		"actor_kind", actorKind,
		"actor_id", actorID.String(),
	}
	if e.EntityID != "" {
		attrs = append(attrs, "entity_id", e.EntityID)
	}
	if cid != nil {
		attrs = append(attrs, "company_id", *cid)
	}
	if devID != "" {
		attrs = append(attrs, "device_id", devID)
	}
	if e.IPAddress != "" {
		attrs = append(attrs, "ip_address", e.IPAddress)
	}
	logger.InfoContext(ctx, "audit_event", attrs...)
	return nil
}

func (s *Service) LogStandalone(ctx context.Context, e Entry) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("audit: database client is nil")
	}
	return s.db.WithTx(ctx, func(tx pgx.Tx) error {
		return s.Log(ctx, tx, e)
	})
}

func (s *Service) GetByID(ctx context.Context, companyID *int64, id int64) (*Log, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("audit: database client is nil")
	}
	return s.repo.GetByID(ctx, s.db.ReadDBTX(), companyID, id)
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]*Log, int64, error) {
	if s == nil || s.db == nil {
		return nil, 0, fmt.Errorf("audit: database client is nil")
	}
	return s.repo.List(ctx, s.db.ReadDBTX(), f)
}