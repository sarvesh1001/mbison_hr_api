package employees

import (
	"context"
	"log/slog"
	stdsync "sync"
	"time"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type ImportWorkerPool struct {
	db         *db.Client
	repo       *Repository
	svc        *Service
	log        *slog.Logger
	numWorkers int
	wakeup     chan struct{}
	cancel     context.CancelFunc
	wg         stdsync.WaitGroup
}

func NewImportWorkerPool(dbClient *db.Client, svc *Service, log *slog.Logger, numWorkers int) *ImportWorkerPool {
	if numWorkers <= 0 {
		numWorkers = 8
	}
	if log == nil {
		log = slog.Default()
	}
	return &ImportWorkerPool{
		db:         dbClient,
		repo:       svc.repo,
		svc:        svc,
		log:        log,
		numWorkers: numWorkers,
		wakeup:     make(chan struct{}, numWorkers),
	}
}

func (p *ImportWorkerPool) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	p.cancel = cancel

	if n, err := p.repo.RecoverStaleImportJobs(ctx, p.db.DBTX()); err == nil && n > 0 {
		p.log.Info("recovered stale employee import jobs", "count", n)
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
				if n, err := p.repo.RecoverStaleImportJobs(ctx, p.db.DBTX()); err == nil && n > 0 {
					p.log.Warn("recovered stale employee import jobs", "count", n)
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
	p.log.Info("employee import worker pool started", "workers", p.numWorkers)
}

func (p *ImportWorkerPool) Wakeup() {
	for range p.numWorkers {
		select {
		case p.wakeup <- struct{}{}:
		default:
			return
		}
	}
}

func (p *ImportWorkerPool) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
	p.log.Info("employee import worker pool stopped")
}

func (p *ImportWorkerPool) runWorker(ctx context.Context, workerID int) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		for {
			if ctx.Err() != nil {
				return
			}
			job, err := p.repo.ClaimNextImportJob(ctx, p.db)
			if err != nil {
				if ctx.Err() == nil {
					p.log.Error("employee import worker claim failed", "worker", workerID, "err", err)
				}
				break
			}
			if job == nil {
				break
			}
			p.svc.ProcessClaimedImportJob(ctx, job)
		}

		select {
		case <-ctx.Done():
			return
		case <-p.wakeup:
		case <-ticker.C:
		}
	}
}