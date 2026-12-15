package payroll

import (
	"context"
	"log/slog"
	stdsync "sync"
	"time"

	"github.com/google/uuid"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Worker struct {
	db         *db.Client
	engine     *Engine
	log        *slog.Logger
	numWorkers int
	wakeup     chan struct{}
	cancel     context.CancelFunc
	wg         stdsync.WaitGroup
}

func NewWorker(dbClient *db.Client, engine *Engine, log *slog.Logger, numWorkers int) *Worker {
	if numWorkers <= 0 {
		numWorkers = 4
	}
	if log == nil {
		log = slog.Default()
	}
	return &Worker{
		db:         dbClient,
		engine:     engine,
		log:        log,
		numWorkers: numWorkers,
		wakeup:     make(chan struct{}, numWorkers),
	}
}

func (w *Worker) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	p := w
	p.cancel = cancel

	if n, err := p.recoverStale(ctx); err == nil && n > 0 {
		p.log.Info("recovered stale payroll employee jobs", "count", n)
	}

	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		ticker := time.NewTicker(2 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if n, err := p.recoverStale(ctx); err == nil && n > 0 {
					p.log.Warn("recovered stale payroll employee jobs", "count", n)
					p.Wakeup()
				}
			}
		}
	}()

	for i := range p.numWorkers {
		workerID := i + 1
		p.wg.Add(1)
		go func(id int) {
			defer p.wg.Done()
			p.runWorker(ctx, id)
		}(workerID)
	}
	p.log.Info("payroll worker pool started", "workers", p.numWorkers)
}

func (w *Worker) Wakeup() {
	for range w.numWorkers {
		select {
		case w.wakeup <- struct{}{}:
		default:
			return
		}
	}
}

func (w *Worker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
	w.log.Info("payroll worker pool stopped")
}

func (w *Worker) recoverStale(ctx context.Context) (int64, error) {
	tag, err := w.db.DBTX().Exec(ctx, `
		UPDATE payroll_employee_jobs
		SET status = 'pending', updated_at = now()
		WHERE status = 'processing' AND updated_at < now() - INTERVAL '3 minutes'
	`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (w *Worker) runWorker(ctx context.Context, _ int) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		for {
			if ctx.Err() != nil {
				return
			}
			if !w.processOne(ctx) {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-w.wakeup:
		case <-ticker.C:
		}
	}
}

func (w *Worker) processOne(ctx context.Context) bool {
	var jobID, runID, empID uuid.UUID
	err := w.db.DBTX().QueryRow(ctx, `
		UPDATE payroll_employee_jobs
		SET status = 'processing', attempts = attempts + 1, updated_at = now()
		WHERE job_id = (
			SELECT job_id FROM payroll_employee_jobs
			WHERE status = 'pending'
			ORDER BY created_at ASC LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING job_id, run_id, employee_id
	`).Scan(&jobID, &runID, &empID)
	if err != nil {
		return false
	}

	if pErr := w.engine.ProcessEmployee(ctx, runID, empID); pErr != nil {
		w.log.Error("payroll employee job failed", "job_id", jobID, "err", pErr)
		_, _ = w.db.DBTX().Exec(ctx, `
			UPDATE payroll_employee_jobs SET status = 'failed', error_message = $2, updated_at = now() WHERE job_id = $1
		`, jobID, pErr.Error())
		_, _ = w.db.DBTX().Exec(ctx, `
			UPDATE payroll_runs SET failed_count = failed_count + 1, updated_at = now() WHERE run_id = $1
		`, runID)
	} else {
		_, _ = w.db.DBTX().Exec(ctx, `
			UPDATE payroll_employee_jobs SET status = 'completed', updated_at = now() WHERE job_id = $1
		`, jobID)
	}

	var remaining int
	_ = w.db.DBTX().QueryRow(ctx, `
		SELECT COUNT(*) FROM payroll_employee_jobs WHERE run_id = $1 AND status IN ('pending', 'processing')
	`, runID).Scan(&remaining)
	if remaining == 0 {
		tag, _ := w.db.DBTX().Exec(ctx, `
			UPDATE payroll_runs
			SET status = CASE WHEN processed_count = 0 AND failed_count > 0 THEN 'failed' ELSE 'calculated' END,
			    updated_at = now()
			WHERE run_id = $1 AND status = 'executing'
		`, runID)
		if tag.RowsAffected() > 0 {
			w.engine.NotifyRunCalculated(ctx, runID)
		}
	}
	return true
}