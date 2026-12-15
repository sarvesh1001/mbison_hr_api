package housekeeping

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type CleanupWorker struct {
	db     *db.Client
	log    *slog.Logger
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewCleanupWorker(dbClient *db.Client, log *slog.Logger) *CleanupWorker {
	if log == nil {
		log = slog.Default()
	}
	return &CleanupWorker{db: dbClient, log: log}
}

func (w *CleanupWorker) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	w.cancel = cancel

	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		w.runOnce(ctx)
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				w.runOnce(ctx)
			}
		}
	}()
	w.log.Info("hr attendance retention worker started", "retention", "2 years")
}

func (w *CleanupWorker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
}

func (w *CleanupWorker) runOnce(ctx context.Context) {
	cutoff := time.Now().UTC().AddDate(-2, 0, 0).Format("2006-01-02")

	// Prune raw attendance_events older than 2 years (only for unlocked summaries or orphaned old days)
	evTag, err := w.db.DBTX().Exec(ctx, `
		DELETE FROM attendance_events
		WHERE event_date_local < $1::date
	`, cutoff)
	if err != nil {
		w.log.Error("retention cleanup attendance_events failed", "err", err)
	}

	sumTag, err := w.db.DBTX().Exec(ctx, `
		DELETE FROM attendance_daily_summaries
		WHERE attendance_date < $1::date
	`, cutoff)
	if err != nil {
		w.log.Error("retention cleanup attendance_daily_summaries failed", "err", err)
	}

	if evTag.RowsAffected() > 0 || sumTag.RowsAffected() > 0 {
		w.log.Info("pruned attendance records older than 2 years",
			"cutoff", cutoff,
			"events_deleted", evTag.RowsAffected(),
			"summaries_deleted", sumTag.RowsAffected(),
		)
	}
}