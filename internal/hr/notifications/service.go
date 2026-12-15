package notifications

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Service struct {
	db   *db.Client
	repo *Repository
	log  *slog.Logger
}

func NewService(dbClient *db.Client, repo *Repository, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{db: dbClient, repo: repo, log: log}
}

func (s *Service) NotifyUserInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	recipientUserID uuid.UUID,
	notifType, title, body string,
	payloadObj any,
) error {
	if recipientUserID == uuid.Nil {
		return nil
	}
	active, err := s.repo.IsUserActiveInCompany(ctx, tx, companyID, recipientUserID)
	if err != nil || !active {
		return err
	}
	var payload []byte
	if payloadObj != nil {
		payload, _ = json.Marshal(payloadObj)
	}
	_, err = s.repo.CreateNotificationWithDeliveries(
		ctx, tx, companyID, &recipientUserID, notifType, title, body, payload,
	)
	return err
}

func (s *Service) NotifyUsersWithPermissionInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	workLocationID *int64,
	permNames []string,
	notifType, title, body string,
	payloadObj any,
) error {
	recipients, err := s.repo.FindRecipientUsersByPermission(ctx, tx, companyID, workLocationID, permNames)
	if err != nil || len(recipients) == 0 {
		return err
	}
	var payload []byte
	if payloadObj != nil {
		payload, _ = json.Marshal(payloadObj)
	}
	for _, uid := range recipients {
		u := uid
		if _, err := s.repo.CreateNotificationWithDeliveries(
			ctx, tx, companyID, &u, notifType, title, body, payload,
		); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) List(ctx context.Context, actor auth.Actor, f ListFilter) (*ListResponse, error) {
	items, unread, total, err := s.repo.ListNotifications(ctx, s.db.ReadDBTX(), actor.CompanyID, actor.UserID, f)
	if err != nil {
		return nil, err
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 200 {
		f.Limit = 200
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	return &ListResponse{
		Items:       items,
		UnreadCount: unread,
		Total:       total,
		Limit:       f.Limit,
		Offset:      f.Offset,
		HasNext:     int64(f.Offset+f.Limit) < total,
		HasPrevious: f.Offset > 0,
	}, nil
}

func (s *Service) UnreadCount(ctx context.Context, actor auth.Actor) (int64, error) {
	return s.repo.CountUnread(ctx, s.db.ReadDBTX(), actor.CompanyID, actor.UserID)
}

func (s *Service) MarkRead(ctx context.Context, actor auth.Actor, id uuid.UUID) (*Notification, error) {
	return s.repo.MarkRead(ctx, s.db.DBTX(), actor.CompanyID, actor.UserID, id)
}

func (s *Service) MarkAllRead(ctx context.Context, actor auth.Actor) (int64, error) {
	return s.repo.MarkAllRead(ctx, s.db.DBTX(), actor.CompanyID, actor.UserID)
}

func (s *Service) RegisterPushToken(ctx context.Context, actor auth.Actor, req RegisterPushTokenRequest) error {
	token := strings.TrimSpace(req.PushToken)
	if token == "" {
		return ErrMissingPushToken
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if deviceID == "" {
		deviceID = strings.TrimSpace(actor.DeviceID)
	}
	if deviceID == "" {
		return ErrMissingDeviceID
	}
	return s.repo.RegisterPushToken(ctx, s.db.DBTX(), actor.CompanyID, actor.UserID, deviceID, token)
}