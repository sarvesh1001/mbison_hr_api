package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	stdsync "sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/ingest"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/resolution"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/notifications"
)

const (
	JobTypeResolvePeriod = "resolve_period"
	JobTypeFileImport    = "file_import"

	StatusQueued     = "queued"
	StatusProcessing = "processing"
	StatusCompleted  = "completed"
	StatusPartial    = "partial"
	StatusFailed     = "failed"
)

type AttendanceJob struct {
	JobID          uuid.UUID       `json:"job_id"`
	CompanyID      int64           `json:"company_id"`
	RequestedBy    uuid.UUID       `json:"requested_by"`
	JobType        string          `json:"job_type"`
	Status         string          `json:"status"`
	TotalUnits     int             `json:"total_units"`
	ProcessedUnits int             `json:"processed_units"`
	FailedUnits    int             `json:"failed_units"`
	ResultSummary  json.RawMessage `json:"result_summary"`
	ErrorMessage   *string         `json:"error_message,omitempty"`
	StartedAt      *time.Time      `json:"started_at,omitempty"`
	CompletedAt    *time.Time      `json:"completed_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type ResolvePeriodPayload struct {
	StartDate          string  `json:"start_date"`
	EndDate            string  `json:"end_date"`
	Finalize           bool    `json:"finalize"`
	AllowedLocationIDs []int64 `json:"allowed_location_ids,omitempty"`
	AllLocations       *bool   `json:"all_locations,omitempty"`
}

type FileImportRow struct {
	Code      string    `json:"code"`
	EventTime time.Time `json:"event_time"`
	EventType string    `json:"event_type"`
}

type FileImportPayload struct {
	Filename string          `json:"filename"`
	Timezone string          `json:"timezone"`
	IsCSV    bool            `json:"is_csv"`
	Rows     []FileImportRow `json:"rows"`
}

type claimedJob struct {
	JobID       uuid.UUID
	CompanyID   int64
	RequestedBy uuid.UUID
	JobType     string
	TotalUnits  int
	Payload     []byte
}

// ── Service ──────────────────────────────────────────────────────────────────

type Service struct {
	db     *db.Client
	res    *resolution.Service
	ingest *ingest.Service
	notif  *notifications.Service
	wakeup func()
}

func NewService(dbClient *db.Client, res *resolution.Service, ing *ingest.Service, notifSvc *notifications.Service) *Service {
	return &Service{
		db:     dbClient,
		res:    res,
		ingest: ing,
		notif:  notifSvc,
	}
}

func (s *Service) SetWakeup(fn func()) {
	s.wakeup = fn
}

func (s *Service) EnqueueResolvePeriod(
	ctx context.Context,
	actor auth.Actor,
	startDate, endDate string,
	finalize bool,
	allowedLocIDs []int64,
	allLocs bool,
	totalUnits int,
) (*AttendanceJob, error) {
	all := allLocs
	payloadBytes, err := json.Marshal(ResolvePeriodPayload{
		StartDate:          startDate,
		EndDate:            endDate,
		Finalize:           finalize,
		AllowedLocationIDs: allowedLocIDs,
		AllLocations:       &all,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return s.insertJob(ctx, actor.CompanyID, actor.UserID, JobTypeResolvePeriod, totalUnits, payloadBytes)
}

func (s *Service) EnqueueFileImport(
	ctx context.Context,
	actor auth.Actor,
	filename, timezone string,
	isCSV bool,
	rows []FileImportRow,
) (*AttendanceJob, error) {
	payloadBytes, err := json.Marshal(FileImportPayload{
		Filename: filename,
		Timezone: timezone,
		IsCSV:    isCSV,
		Rows:     rows,
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return s.insertJob(ctx, actor.CompanyID, actor.UserID, JobTypeFileImport, len(rows), payloadBytes)
}

func (s *Service) insertJob(
	ctx context.Context,
	companyID int64,
	requestedBy uuid.UUID,
	jobType string,
	totalUnits int,
	payloadBytes []byte,
) (*AttendanceJob, error) {
	row := s.db.DBTX().QueryRow(ctx, `
		INSERT INTO hr_attendance_jobs (
			company_id, requested_by, job_type, status, total_units, payload
		) VALUES ($1, $2, $3, 'queued', $4, $5::jsonb)
		RETURNING job_id, company_id, requested_by, job_type, status,
		          total_units, processed_units, failed_units, result_summary,
		          error_message, started_at, completed_at, created_at, updated_at
	`, companyID, requestedBy, jobType, totalUnits, payloadBytes)
	job, err := scanJob(row)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if s.wakeup != nil {
		s.wakeup()
	}
	return job, nil
}

func (s *Service) GetJob(ctx context.Context, companyID int64, jobID uuid.UUID) (*AttendanceJob, error) {
	row := s.db.ReadDBTX().QueryRow(ctx, `
		SELECT job_id, company_id, requested_by, job_type, status,
		       total_units, processed_units, failed_units, result_summary,
		       error_message, started_at, completed_at, created_at, updated_at
		FROM hr_attendance_jobs
		WHERE company_id = $1 AND job_id = $2
	`, companyID, jobID)
	job, err := scanJob(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("ATTENDANCE_JOB_NOT_FOUND", "attendance job not found")
	}
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return job, nil
}

func (s *Service) ListJobs(ctx context.Context, companyID int64, limit int) ([]*AttendanceJob, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.db.ReadDBTX().Query(ctx, `
		SELECT job_id, company_id, requested_by, job_type, status,
		       total_units, processed_units, failed_units, result_summary,
		       error_message, started_at, completed_at, created_at, updated_at
		FROM hr_attendance_jobs
		WHERE company_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, companyID, limit)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()

	out := []*AttendanceJob{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Service) processClaimedJob(ctx context.Context, job *claimedJob) {
	switch job.JobType {
	case JobTypeResolvePeriod:
		s.processResolvePeriod(ctx, job)
	case JobTypeFileImport:
		s.processFileImport(ctx, job)
	default:
		s.finalizeJob(ctx, job.JobID, StatusFailed, 0, job.TotalUnits, map[string]any{}, "unknown job_type: "+job.JobType)
	}
}

func (s *Service) processResolvePeriod(ctx context.Context, job *claimedJob) {
	var p ResolvePeriodPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		s.finalizeJob(ctx, job.JobID, StatusFailed, 0, job.TotalUnits, map[string]any{}, "invalid job payload")
		return
	}
	sd, err1 := time.Parse("2006-01-02", p.StartDate)
	ed, err2 := time.Parse("2006-01-02", p.EndDate)
	if err1 != nil || err2 != nil || ed.Before(sd) {
		s.finalizeJob(ctx, job.JobID, StatusFailed, 0, job.TotalUnits, map[string]any{}, "invalid date range")
		return
	}

	allLocs := true
	if p.AllLocations != nil {
		allLocs = *p.AllLocations
	}

	query := `SELECT employee_id FROM hr_employees WHERE company_id = $1 AND is_active = true`
	args := []any{job.CompanyID}
	if !allLocs {
		if len(p.AllowedLocationIDs) == 0 {
			s.finalizeJob(ctx, job.JobID, StatusCompleted, 0, 0, map[string]any{"resolved_summaries": 0}, "")
			return
		}
		query += ` AND work_location_id = ANY($2::bigint[])`
		args = append(args, p.AllowedLocationIDs)
	}

	rows, err := s.db.ReadDBTX().Query(ctx, query, args...)
	if err != nil {
		s.finalizeJob(ctx, job.JobID, StatusFailed, 0, job.TotalUnits, map[string]any{}, err.Error())
		return
	}
	var empIDs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			empIDs = append(empIDs, id)
		}
	}
	rows.Close()

	processed, failed := 0, 0
	for _, eid := range empIDs {
		for d := sd; !d.After(ed); d = d.AddDate(0, 0, 1) {
			if ctx.Err() != nil {
				return
			}
			if _, err := s.res.ResolveEmployeeDay(ctx, job.CompanyID, eid, d, p.Finalize); err != nil {
				failed++
			} else {
				processed++
			}
			if (processed+failed)%25 == 0 {
				s.updateProgress(ctx, job.JobID, processed, failed)
			}
		}
	}

	status := StatusCompleted
	if failed > 0 {
		if processed == 0 {
			status = StatusFailed
		} else {
			status = StatusPartial
		}
	}
	summary := map[string]any{
		"start_date":         p.StartDate,
		"end_date":           p.EndDate,
		"finalize":           p.Finalize,
		"resolved_summaries": processed,
		"failed_units":       failed,
	}
	s.finalizeJob(ctx, job.JobID, status, processed, failed, summary, "")
	s.notifyCompletion(ctx, job.CompanyID, job.RequestedBy, job.JobID,
		fmt.Sprintf("Attendance resolution %s", status),
		fmt.Sprintf("Period %s to %s: %d resolved, %d failed.", p.StartDate, p.EndDate, processed, failed),
		summary,
	)
}

func (s *Service) processFileImport(ctx context.Context, job *claimedJob) {
	var p FileImportPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		s.finalizeJob(ctx, job.JobID, StatusFailed, 0, job.TotalUnits, map[string]any{}, "invalid job payload")
		return
	}

	imported, dupes, failed := 0, 0, 0
	var errs []string

	for i, row := range p.Rows {
		if ctx.Err() != nil {
			return
		}
		evType := strings.TrimSpace(row.EventType)
		if evType == "" {
			evType = "punch"
		}
		res, iErr := s.ingest.Ingest(ctx, ingest.PunchInput{
			CompanyID:        job.CompanyID,
			DeviceUserCode:   row.Code,
			SourceType:       "file_import",
			VerificationMode: "import",
			EventType:        evType,
			EventTime:        row.EventTime,
			ActorUserID:      &job.RequestedBy,
		})
		if iErr != nil {
			failed++
			if len(errs) < 100 {
				errs = append(errs, row.Code+": "+iErr.Error())
			}
		} else if res.Duplicate {
			dupes++
		} else {
			imported++
		}

		if (i+1)%25 == 0 {
			s.updateProgress(ctx, job.JobID, imported+dupes, failed)
		}
	}

	processed := imported + dupes
	status := StatusCompleted
	if failed > 0 {
		if processed == 0 {
			status = StatusFailed
		} else {
			status = StatusPartial
		}
	}
	summary := map[string]any{
		"filename":   p.Filename,
		"total":      len(p.Rows),
		"imported":   imported,
		"duplicates": dupes,
		"failed":     failed,
		"errors":     errs,
	}
	s.finalizeJob(ctx, job.JobID, status, processed, failed, summary, "")
	s.notifyCompletion(ctx, job.CompanyID, job.RequestedBy, job.JobID,
		fmt.Sprintf("Attendance file import %s", status),
		fmt.Sprintf("%s: %d imported, %d duplicates, %d failed.", p.Filename, imported, dupes, failed),
		summary,
	)
}

func (s *Service) updateProgress(ctx context.Context, jobID uuid.UUID, processed, failed int) {
	_, _ = s.db.DBTX().Exec(ctx, `
		UPDATE hr_attendance_jobs
		SET processed_units = $2, failed_units = $3, updated_at = now()
		WHERE job_id = $1
	`, jobID, processed, failed)
}

func (s *Service) finalizeJob(ctx context.Context, jobID uuid.UUID, status string, processed, failed int, summary map[string]any, errMsg string) {
	sumBytes, _ := json.Marshal(summary)
	var errPtr *string
	if strings.TrimSpace(errMsg) != "" {
		errPtr = &errMsg
	}
	_, _ = s.db.DBTX().Exec(ctx, `
		UPDATE hr_attendance_jobs
		SET status          = $2,
		    processed_units = $3,
		    failed_units    = $4,
		    result_summary  = $5::jsonb,
		    error_message   = $6,
		    completed_at    = now(),
		    updated_at      = now()
		WHERE job_id = $1
	`, jobID, status, processed, failed, sumBytes, errPtr)
}

func (s *Service) notifyCompletion(ctx context.Context, companyID int64, userID, jobID uuid.UUID, title, body string, summary map[string]any) {
	if s.notif == nil {
		return
	}
	_ = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		return s.notif.NotifyUserInTx(
			ctx, tx, companyID, userID,
			notifications.TypeImportResult,
			title, body,
			map[string]any{"job_id": jobID, "summary": summary},
		)
	})
}

func scanJob(row interface{ Scan(...any) error }) (*AttendanceJob, error) {
	var j AttendanceJob
	err := row.Scan(
		&j.JobID, &j.CompanyID, &j.RequestedBy, &j.JobType, &j.Status,
		&j.TotalUnits, &j.ProcessedUnits, &j.FailedUnits, &j.ResultSummary,
		&j.ErrorMessage, &j.StartedAt, &j.CompletedAt, &j.CreatedAt, &j.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// ── Bounded WorkerPool ───────────────────────────────────────────────────────

type WorkerPool struct {
	db         *db.Client
	svc        *Service
	log        *slog.Logger
	numWorkers int
	wakeup     chan struct{}
	cancel     context.CancelFunc
	wg         stdsync.WaitGroup
}

func NewWorkerPool(dbClient *db.Client, svc *Service, log *slog.Logger, numWorkers int) *WorkerPool {
	if numWorkers <= 0 {
		numWorkers = 6
	}
	if log == nil {
		log = slog.Default()
	}
	return &WorkerPool{
		db:         dbClient,
		svc:        svc,
		log:        log,
		numWorkers: numWorkers,
		wakeup:     make(chan struct{}, numWorkers),
	}
}

func (p *WorkerPool) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	p.cancel = cancel

	if n, err := p.recoverStaleJobs(ctx); err == nil && n > 0 {
		p.log.Info("recovered stale attendance jobs", "count", n)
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
				if n, err := p.recoverStaleJobs(ctx); err == nil && n > 0 {
					p.log.Warn("recovered stale attendance jobs", "count", n)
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
	p.log.Info("attendance job worker pool started", "workers", p.numWorkers)
}

func (p *WorkerPool) Wakeup() {
	for range p.numWorkers {
		select {
		case p.wakeup <- struct{}{}:
		default:
			return
		}
	}
}

func (p *WorkerPool) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
	p.log.Info("attendance job worker pool stopped")
}

func (p *WorkerPool) runWorker(ctx context.Context, workerID int) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		for {
			if ctx.Err() != nil {
				return
			}
			job, err := p.claimNextJob(ctx)
			if err != nil {
				if ctx.Err() == nil {
					p.log.Error("attendance job worker claim failed", "worker", workerID, "err", err)
				}
				break
			}
			if job == nil {
				break
			}
			p.svc.processClaimedJob(ctx, job)
		}

		select {
		case <-ctx.Done():
			return
		case <-p.wakeup:
		case <-ticker.C:
		}
	}
}

func (p *WorkerPool) recoverStaleJobs(ctx context.Context) (int64, error) {
	tag, err := p.db.DBTX().Exec(ctx, `
		UPDATE hr_attendance_jobs
		SET status = 'queued', updated_at = now()
		WHERE status = 'processing'
		  AND updated_at < now() - INTERVAL '5 minutes'
	`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// claimNextJob uses pg_try_advisory_xact_lock(company_id) + FOR UPDATE SKIP LOCKED
// so 100 companies running ResolvePeriod or large file imports concurrently
// never overload Postgres or serialize against each other.
func (p *WorkerPool) claimNextJob(ctx context.Context) (*claimedJob, error) {
	var claimed *claimedJob
	err := p.db.WithTx(ctx, func(tx pgx.Tx) error {
		var c claimedJob
		err := tx.QueryRow(ctx, `
			WITH candidate AS (
				SELECT j.job_id
				FROM hr_attendance_jobs j
				WHERE j.status = 'queued'
				  AND pg_try_advisory_xact_lock(j.company_id)
				  AND NOT EXISTS (
				      SELECT 1 FROM hr_attendance_jobs p
				      WHERE p.company_id = j.company_id
				        AND p.status = 'processing'
				  )
				ORDER BY j.created_at ASC
				LIMIT 1
				FOR UPDATE OF j SKIP LOCKED
			)
			UPDATE hr_attendance_jobs j
			SET status     = 'processing',
			    started_at = COALESCE(j.started_at, now()),
			    updated_at = now()
			FROM candidate
			WHERE j.job_id = candidate.job_id
			RETURNING j.job_id, j.company_id, j.requested_by, j.job_type, j.total_units, j.payload
		`).Scan(&c.JobID, &c.CompanyID, &c.RequestedBy, &c.JobType, &c.TotalUnits, &c.Payload)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		claimed = &c
		return nil
	})
	return claimed, err
}

// ── HTTP Handler & Routes (Job Polling) ──────────────────────────────────────

type Handler struct {
	*handler.Base
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{Base: &handler.Base{}, svc: svc}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermAttendanceView)).Get("/jobs", h.ListJobs)
	r.With(auth.RequirePermission(auth.PermAttendanceView)).Get("/jobs/{jobID}", h.GetJob)
}

func (h *Handler) ListJobs(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	limit := h.QueryInt(r, "limit", 20)
	items, err := h.svc.ListJobs(r.Context(), actor.CompanyID, limit)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) GetJob(w http.ResponseWriter, r *http.Request) {
	jobID, ok := h.UUIDParam(w, r, "jobID")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	job, err := h.svc.GetJob(r.Context(), actor.CompanyID, jobID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, job)
}