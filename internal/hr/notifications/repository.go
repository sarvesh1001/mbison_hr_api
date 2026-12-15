package notifications

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

func (r *Repository) IsUserActiveInCompany(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM hr_users
			WHERE company_id = $1 AND user_id = $2 AND is_active = true
		)
	`, companyID, userID).Scan(&ok)
	return ok, err
}

func (r *Repository) FindRecipientUsersByPermission(
	ctx context.Context,
	q db.DBTX,
	companyID int64,
	workLocationID *int64,
	permNames []string,
) ([]uuid.UUID, error) {
	if len(permNames) == 0 {
		return nil, nil
	}
	where := []string{
		"hu.company_id = $1",
		"hu.is_active = true",
		"hp.permission_name = ANY($2::text[])",
	}
	args := []any{companyID, permNames}
	if workLocationID != nil && *workLocationID > 0 {
		where = append(where, `(
			hu.location_access_scope = 'all'
			OR (hu.location_access_scope = 'primary' AND hu.primary_location_id = $3)
			OR (hu.location_access_scope = 'selected' AND EXISTS (
				SELECT 1 FROM hr_user_location_access hula
				WHERE hula.company_id = hu.company_id
				  AND hula.user_id = hu.user_id
				  AND hula.location_id = $3
			))
		)`)
		args = append(args, *workLocationID)
	}

	rows, err := q.Query(ctx, `
		SELECT DISTINCT hu.user_id
		FROM hr_users hu
		JOIN hr_role_permissions hrp ON hrp.role_id = hu.role_id
		JOIN hr_permissions hp ON hp.permission_id = hrp.permission_id
		WHERE `+strings.Join(where, " AND "), args...)
	if err != nil {
		return nil, fmt.Errorf("find hr recipients by permission: %w", err)
	}
	defer rows.Close()

	var out []uuid.UUID
	for rows.Next() {
		var uid uuid.UUID
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		out = append(out, uid)
	}
	return out, rows.Err()
}

func (r *Repository) CreateNotificationWithDeliveries(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	recipientUserID *uuid.UUID,
	notifType, title, body string,
	payload []byte,
) (*Notification, error) {
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	if len(title) > 255 {
		title = title[:255]
	}

	var n Notification
	err := tx.QueryRow(ctx, `
		INSERT INTO notifications (company_id, recipient_user_id, type, title, body, payload)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb)
		RETURNING id, company_id, recipient_user_id, type, title, body, payload, is_read, read_at, created_at
	`, companyID, recipientUserID, notifType, title, body, payload).Scan(
		&n.ID, &n.CompanyID, &n.RecipientUserID, &n.Type, &n.Title, &n.Body,
		&n.Payload, &n.IsRead, &n.ReadAt, &n.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("insert notification: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO notification_deliveries (notification_id, channel, status, sent_at)
		VALUES ($1, $2, $3, now())
	`, n.ID, ChannelInApp, DeliverySent); err != nil {
		return nil, fmt.Errorf("insert in_app delivery: %w", err)
	}

	if recipientUserID != nil {
		var hasPushToken bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM hr_user_push_tokens
				WHERE company_id = $1
				  AND user_id = $2
				  AND is_active = true
				  AND push_token <> ''
			)
		`, companyID, *recipientUserID).Scan(&hasPushToken); err != nil {
			return nil, fmt.Errorf("check push token: %w", err)
		}
		if hasPushToken {
			if _, err := tx.Exec(ctx, `
				INSERT INTO notification_deliveries (notification_id, channel, status)
				VALUES ($1, $2, $3)
			`, n.ID, ChannelPush, DeliveryPending); err != nil {
				return nil, fmt.Errorf("insert push delivery: %w", err)
			}
		}
	}

	return &n, nil
}

func (r *Repository) ListNotifications(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID, f ListFilter) ([]*Notification, int64, int64, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 200 {
		f.Limit = 200
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	unreadCount, err := r.CountUnread(ctx, q, companyID, userID)
	if err != nil {
		return nil, 0, 0, err
	}

	where := []string{"company_id = $1", "recipient_user_id = $2"}
	args := []any{companyID, userID}
	idx := 3
	if f.UnreadOnly {
		where = append(where, "is_read = false")
	}
	if f.Type != "" {
		where = append(where, fmt.Sprintf("type = $%d", idx))
		args = append(args, f.Type)
		idx++
	}
	whereSQL := strings.Join(where, " AND ")

	var total int64
	if err := q.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, 0, fmt.Errorf("count notifications: %w", err)
	}
	if total == 0 {
		return []*Notification{}, unreadCount, 0, nil
	}

	listSQL := fmt.Sprintf(`
		SELECT id, company_id, recipient_user_id, type, title, body, payload, is_read, read_at, created_at
		FROM notifications
		WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, whereSQL, idx, idx+1)
	args = append(args, f.Limit, f.Offset)

	rows, err := q.Query(ctx, listSQL, args...)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("list notifications: %w", err)
	}
	defer rows.Close()

	out := make([]*Notification, 0, f.Limit)
	for rows.Next() {
		var n Notification
		if err := rows.Scan(
			&n.ID, &n.CompanyID, &n.RecipientUserID, &n.Type, &n.Title, &n.Body,
			&n.Payload, &n.IsRead, &n.ReadAt, &n.CreatedAt,
		); err != nil {
			return nil, 0, 0, fmt.Errorf("scan notification: %w", err)
		}
		out = append(out, &n)
	}
	return out, unreadCount, total, rows.Err()
}

func (r *Repository) CountUnread(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `
		SELECT count(*)
		FROM notifications
		WHERE company_id = $1 AND recipient_user_id = $2 AND is_read = false
	`, companyID, userID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count unread notifications: %w", err)
	}
	return n, nil
}

func (r *Repository) MarkRead(ctx context.Context, q db.DBTX, companyID int64, userID, notificationID uuid.UUID) (*Notification, error) {
	var n Notification
	err := q.QueryRow(ctx, `
		UPDATE notifications
		SET is_read = true,
		    read_at = COALESCE(read_at, now())
		WHERE company_id = $1 AND recipient_user_id = $2 AND id = $3
		RETURNING id, company_id, recipient_user_id, type, title, body, payload, is_read, read_at, created_at
	`, companyID, userID, notificationID).Scan(
		&n.ID, &n.CompanyID, &n.RecipientUserID, &n.Type, &n.Title, &n.Body,
		&n.Payload, &n.IsRead, &n.ReadAt, &n.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotificationNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mark notification read: %w", err)
	}
	return &n, nil
}

func (r *Repository) MarkAllRead(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (int64, error) {
	tag, err := q.Exec(ctx, `
		UPDATE notifications
		SET is_read = true,
		    read_at = now()
		WHERE company_id = $1 AND recipient_user_id = $2 AND is_read = false
	`, companyID, userID)
	if err != nil {
		return 0, fmt.Errorf("mark all notifications read: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (r *Repository) RegisterPushToken(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID, deviceID, pushToken string) error {
	_, err := q.Exec(ctx, `
		INSERT INTO hr_user_push_tokens (company_id, user_id, device_id, push_token, is_active, updated_at)
		VALUES ($1, $2, $3, $4, true, now())
		ON CONFLICT (company_id, user_id, device_id) DO UPDATE SET
			push_token = EXCLUDED.push_token,
			is_active  = true,
			updated_at = now()
	`, companyID, userID, deviceID, pushToken)
	if err != nil {
		return fmt.Errorf("register hr push token: %w", err)
	}
	return nil
}