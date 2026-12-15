package billing

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type ExpiryWorker struct {
	db         *db.Client
	subChecker *auth.HRSubscriptionChecker
	log        *slog.Logger
	cancel     context.CancelFunc
	wg         sync.WaitGroup
}

func NewExpiryWorker(dbClient *db.Client, subChecker *auth.HRSubscriptionChecker, log *slog.Logger) *ExpiryWorker {
	if log == nil {
		log = slog.Default()
	}
	return &ExpiryWorker{db: dbClient, subChecker: subChecker, log: log}
}

func (w *ExpiryWorker) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	w.cancel = cancel

	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		w.tick(ctx)
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				w.tick(ctx)
			}
		}
	}()
	w.log.Info("hr billing expiry worker started", "interval", "5m")
}

func (w *ExpiryWorker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
}

func (w *ExpiryWorker) tick(ctx context.Context) {
	now := time.Now().UTC()
	// 1. Trialing -> Expired
	w.transitionBatch(ctx, `
		SELECT subscription_id, company_id FROM hr_subscriptions
		WHERE status = 'trialing' AND period_end < $1 LIMIT 500
	`, "trialing", "expired", "expired", nil, now)

	// 2. Scheduled Cancels -> Canceled / Expired
	w.transitionBatch(ctx, `
		SELECT subscription_id, company_id FROM hr_subscriptions
		WHERE status = 'active' AND cancel_at_period_end = true AND period_end < $1 LIMIT 500
	`, "active", "canceled", "expired", nil, now)

	// 3. Active -> Past Due (7-day grace period)
	grace := now.AddDate(0, 0, 7)
	w.transitionBatch(ctx, `
		SELECT subscription_id, company_id FROM hr_subscriptions
		WHERE status = 'active' AND cancel_at_period_end = false AND period_end < $1 LIMIT 500
	`, "active", "past_due", "past_due", &grace, now)

	// 4. Past Due -> Expired after grace period
	w.transitionBatch(ctx, `
		SELECT s.subscription_id, s.company_id FROM hr_subscriptions s
		JOIN hr_companies c ON c.company_id = s.company_id
		WHERE s.status = 'past_due' AND c.grace_period_ends_at < $1 LIMIT 500
	`, "past_due", "expired", "expired", nil, now)
}

func (w *ExpiryWorker) transitionBatch(ctx context.Context, query, fromSub, toSub, toCompany string, graceEnd *time.Time, now time.Time) {
	rows, err := w.db.DBTX().Query(ctx, query, now)
	if err != nil {
		return
	}
	type pair struct {
		sid uuid.UUID
		cid int64
	}
	var list []pair
	for rows.Next() {
		var p pair
		if rows.Scan(&p.sid, &p.cid) == nil {
			list = append(list, p)
		}
	}
	rows.Close()

	for _, p := range list {
		_ = w.db.WithTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `
				UPDATE hr_subscriptions SET status = $2, updated_at = now()
				WHERE subscription_id = $1 AND status = $3
			`, p.sid, toSub, fromSub)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			_, err = tx.Exec(ctx, `
				UPDATE hr_companies
				SET status = $2, subscription_status = $3, grace_period_ends_at = $4, updated_at = now()
				WHERE company_id = $1
			`, p.cid, toCompany, toSub, graceEnd)
			if err != nil {
				return err
			}
			_, _ = tx.Exec(ctx, `
				INSERT INTO hr_subscription_events (subscription_id, company_id, event_type, from_status, to_status, actor_type)
				VALUES ($1,$2,$3,$4,$5,'system')
			`, p.sid, p.cid, toSub, fromSub, toSub)
			return nil
		})
		if w.subChecker != nil {
			w.subChecker.Invalidate(p.cid)
		}
	}
}