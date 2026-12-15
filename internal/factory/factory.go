package factory

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/khatabook"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/adapters"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/devices"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/ingest"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/jobs"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/resolution"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/schedules"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/config"
	"github.com/bhavikachhabra/mbison-hr-api/internal/crypto"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
	"github.com/bhavikachhabra/mbison-hr-api/internal/housekeeping"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/billing"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/employees"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/leave"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/notifications"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/onboarding"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/org"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/payroll"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/reports"
	"github.com/bhavikachhabra/mbison-hr-api/internal/obs"
)

type Factory struct {
	cfg       *config.Config
	log       *slog.Logger
	db        *db.Client
	cryptoMgr *crypto.Manager
	metrics   *obs.Metrics

	jwtVerifier      *auth.JWTVerifier
	sessionValidator auth.SessionValidator
	subChecker       *auth.HRSubscriptionChecker
	claimsHookHdlr   *auth.ClaimsHookHandler
	khatabookHdlr *khatabook.Handler
	auditSvc        *audit.Service
	auditHdlr       *audit.Handler
	notifSvc        *notifications.Service
	notifHdlr       *notifications.Handler
	pushWorker      *notifications.PushWorker
	onboardingHdlr  *onboarding.Handler
	billingSvc      *billing.Service
	billingHdlr     *billing.Handler
	expiryWorker    *billing.ExpiryWorker
	orgHdlr         *org.Handler
	empSvc          *employees.Service
	empHdlr         *employees.Handler
	empImportWorker *employees.ImportWorkerPool
	leaveHdlr       *leave.Handler
	devSvc          *devices.Service
	devHdlr         *devices.Handler
	ingestSvc       *ingest.Service
	kioskHdlr       *adapters.KioskHandler
	admsHdlr        *adapters.ADMSHandler
	batchImportHdlr *adapters.BatchAndImportHandler
	schedHdlr       *schedules.Handler
	resSvc          *resolution.Service
	resHdlr         *resolution.Handler
	attJobsSvc      *jobs.Service
	attJobsWorker   *jobs.WorkerPool
	attJobsHdlr     *jobs.Handler
	payrollEng      *payroll.Engine
	payrollWorker   *payroll.Worker
	payrollHdlr     *payroll.Handler
	reportsHdlr     *reports.Handler

	// Background housekeeping (2-year auto-retention) — started with the other
	// workers and stopped on Factory.Close().
	cleanupWorker *housekeeping.CleanupWorker

	routerOnce sync.Once
	router     chi.Router
	workerOnce sync.Once
	cancelFunc context.CancelFunc
}

func New(ctx context.Context) (*Factory, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	log := slog.Default()
	dbClient, err := db.NewClient(ctx, cfg.DB, log)
	if err != nil {
		return nil, fmt.Errorf("db client: %w", err)
	}
	cm, err := crypto.NewManager(
		cfg.Encryption.MasterKey,
		cfg.Encryption.HMACKey,
		uuid.MustParse(cfg.Encryption.KeyID),
	)
	if err != nil {
		dbClient.Close()
		return nil, fmt.Errorf("crypto manager: %w", err)
	}

	jwtVerifier, err := auth.NewJWTVerifier(cfg.JWT.Secret, cfg.JWT.AllowedIssuers)
	if err != nil {
		dbClient.Close()
		return nil, err
	}

	return &Factory{
		cfg:              cfg,
		log:              log,
		db:               dbClient,
		cryptoMgr:        cm,
		jwtVerifier:      jwtVerifier,
		sessionValidator: auth.NewHTTPSessionValidator(cfg.AuthService.BaseURL, cfg.AuthService.InternalSecret),
		subChecker:       auth.NewHRSubscriptionChecker(dbClient),
	}, nil
}

func (f *Factory) StartWorkers() {
	f.workerOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		f.cancelFunc = cancel

		eng := f.PayrollEngine()
		f.payrollWorker = payroll.NewWorker(f.db, eng, f.log, 4)
		eng.SetWakeup(f.payrollWorker.Wakeup)
		f.payrollWorker.Start(ctx)

		f.pushWorker = notifications.NewPushWorker(f.db, f.log)
		f.pushWorker.Start(ctx)

		empSvc := f.EmployeeService()
		f.empImportWorker = employees.NewImportWorkerPool(f.db, empSvc, f.log, 8)
		empSvc.SetImportWakeup(f.empImportWorker.Wakeup)
		f.empImportWorker.Start(ctx)

		attJobSvc := f.AttendanceJobsService()
		f.attJobsWorker = jobs.NewWorkerPool(f.db, attJobSvc, f.log, 6)
		attJobSvc.SetWakeup(f.attJobsWorker.Wakeup)
		f.attJobsWorker.Start(ctx)

		f.expiryWorker = billing.NewExpiryWorker(f.db, f.subChecker, f.log)
		f.expiryWorker.Start(ctx)

		// 2-year auto-retention housekeeping — purges attendance_events and
		// other aged records nightly. Runs in its own goroutine, independent of
		// the payroll / import / push workers.
		f.cleanupWorker = housekeeping.NewCleanupWorker(f.db, f.log)
		f.cleanupWorker.Start(ctx)
	})
}

func (f *Factory) Close() {
	if f.cancelFunc != nil {
		f.cancelFunc()
	}
	if f.payrollWorker != nil {
		f.payrollWorker.Stop()
	}
	if f.pushWorker != nil {
		f.pushWorker.Stop()
	}
	if f.empImportWorker != nil {
		f.empImportWorker.Stop()
	}
	if f.attJobsWorker != nil {
		f.attJobsWorker.Stop()
	}
	if f.expiryWorker != nil {
		f.expiryWorker.Stop()
	}
	if f.cleanupWorker != nil {
		f.cleanupWorker.Stop()
	}
	f.db.Close()
}

func (f *Factory) Health(ctx context.Context) error { return f.db.HealthCheck(ctx) }
func (f *Factory) Config() *config.Config         { return f.cfg }
func (f *Factory) Logger() *slog.Logger           { return f.log }
func (f *Factory) Metrics() *obs.Metrics {
	if f.metrics == nil {
		f.metrics = obs.NewMetrics(f.db)
	}
	return f.metrics
}

func (f *Factory) ClaimsHookHandler() *auth.ClaimsHookHandler {
	if f.claimsHookHdlr == nil {
		f.claimsHookHdlr = auth.NewClaimsHookHandler(f.db, f.cfg.AuthService.InternalSecret)
	}
	return f.claimsHookHdlr
}

func (f *Factory) AuditService() *audit.Service {
	if f.auditSvc == nil {
		svc := audit.NewService(f.db, audit.NewPostgresRepository())
		svc.SetLogger(f.log)
		f.auditSvc = svc
	}
	return f.auditSvc
}

func (f *Factory) AuditHandler() *audit.Handler {
	if f.auditHdlr == nil {
		f.auditHdlr = audit.NewHandler(f.AuditService())
	}
	return f.auditHdlr
}

func (f *Factory) NotificationsService() *notifications.Service {
	if f.notifSvc == nil {
		f.notifSvc = notifications.NewService(f.db, notifications.NewRepository(), f.log)
	}
	return f.notifSvc
}

func (f *Factory) NotificationsHandler() *notifications.Handler {
	if f.notifHdlr == nil {
		f.notifHdlr = notifications.NewHandler(f.NotificationsService())
	}
	return f.notifHdlr
}

func (f *Factory) OnboardingHandler() *onboarding.Handler {
	if f.onboardingHdlr == nil {
		f.onboardingHdlr = onboarding.NewHandler(onboarding.NewService(f.db, f.subChecker, f.AuditService()))
	}
	return f.onboardingHdlr
}

func (f *Factory) BillingService() *billing.Service {
	if f.billingSvc == nil {
		f.billingSvc = billing.NewService(
			f.db,
			f.AuditService(),
			f.subChecker,
			os.Getenv("RAZORPAY_KEY_ID"),
			os.Getenv("RAZORPAY_KEY_SECRET"),
			os.Getenv("RAZORPAY_WEBHOOK_SECRET"),
			f.log,
		)
	}
	return f.billingSvc
}
func (f *Factory) BillingHandler() *billing.Handler {
	if f.billingHdlr == nil {
		f.billingHdlr = billing.NewHandler(f.BillingService())
	}
	return f.billingHdlr
}

func (f *Factory) OrgHandler() *org.Handler {
	if f.orgHdlr == nil {
		f.orgHdlr = org.NewHandler(org.NewService(f.db, f.AuditService()))
	}
	return f.orgHdlr
}

func (f *Factory) EmployeeService() *employees.Service {
	if f.empSvc == nil {
		f.empSvc = employees.NewService(
			f.db,
			f.cryptoMgr,
			f.AuditService(),
			f.NotificationsService(),
			f.cfg.AuthService.BaseURL,
			f.cfg.AuthService.InternalSecret,
		)
	}
	return f.empSvc
}

func (f *Factory) EmployeeHandler() *employees.Handler {
	if f.empHdlr == nil {
		f.empHdlr = employees.NewHandler(f.EmployeeService())
	}
	return f.empHdlr
}

func (f *Factory) LeaveHandler() *leave.Handler {
	if f.leaveHdlr == nil {
		f.leaveHdlr = leave.NewHandler(leave.NewService(f.db, f.AuditService(), f.NotificationsService()))
	}
	return f.leaveHdlr
}

func (f *Factory) DeviceService() *devices.Service {
	if f.devSvc == nil {
		f.devSvc = devices.NewService(f.db, f.AuditService())
	}
	return f.devSvc
}

func (f *Factory) DeviceHandler() *devices.Handler {
	if f.devHdlr == nil {
		f.devHdlr = devices.NewHandler(f.DeviceService())
	}
	return f.devHdlr
}

func (f *Factory) IngestService() *ingest.Service {
	if f.ingestSvc == nil {
		f.ingestSvc = ingest.NewService(f.db)
	}
	return f.ingestSvc
}

func (f *Factory) KioskHandler() *adapters.KioskHandler {
	if f.kioskHdlr == nil {
		f.kioskHdlr = adapters.NewKioskHandler(f.db, f.IngestService(), f.DeviceService())
	}
	return f.kioskHdlr
}

func (f *Factory) ADMSHandler() *adapters.ADMSHandler {
	if f.admsHdlr == nil {
		f.admsHdlr = adapters.NewADMSHandler(f.DeviceService(), f.IngestService())
	}
	return f.admsHdlr
}

func (f *Factory) AttendanceJobsService() *jobs.Service {
	if f.attJobsSvc == nil {
		f.attJobsSvc = jobs.NewService(f.db, f.ResolutionService(), f.IngestService(), f.NotificationsService())
	}
	return f.attJobsSvc
}

func (f *Factory) AttendanceJobsHandler() *jobs.Handler {
	if f.attJobsHdlr == nil {
		f.attJobsHdlr = jobs.NewHandler(f.AttendanceJobsService())
	}
	return f.attJobsHdlr
}

func (f *Factory) BatchAndImportHandler() *adapters.BatchAndImportHandler {
	if f.batchImportHdlr == nil {
		f.batchImportHdlr = adapters.NewBatchAndImportHandler(f.IngestService(), f.DeviceService(), f.AttendanceJobsService())
	}
	return f.batchImportHdlr
}

func (f *Factory) SchedulesHandler() *schedules.Handler {
	if f.schedHdlr == nil {
		f.schedHdlr = schedules.NewHandler(schedules.NewService(f.db, f.AuditService()))
	}
	return f.schedHdlr
}

func (f *Factory) ResolutionService() *resolution.Service {
	if f.resSvc == nil {
		f.resSvc = resolution.NewService(f.db, f.IngestService(), f.AuditService())
	}
	return f.resSvc
}

func (f *Factory) ResolutionHandler() *resolution.Handler {
	if f.resHdlr == nil {
		f.resHdlr = resolution.NewHandler(f.ResolutionService(), f.IngestService(), f.db)
		jobSvc := f.AttendanceJobsService()
		f.resHdlr.SetResolveEnqueuer(func(
			ctx context.Context,
			actor auth.Actor,
			startDate, endDate string,
			finalize bool,
			allowedLocIDs []int64,
			allLocs bool,
			totalUnits int,
		) (any, error) {
			return jobSvc.EnqueueResolvePeriod(ctx, actor, startDate, endDate, finalize, allowedLocIDs, allLocs, totalUnits)
		})
	}
	return f.resHdlr
}
func (f *Factory) KhatabookHandler() *khatabook.Handler {
	if f.khatabookHdlr == nil {
		f.khatabookHdlr = khatabook.NewHandler(khatabook.NewService(f.db, f.AuditService()))
	}
	return f.khatabookHdlr
}
func (f *Factory) PayrollEngine() *payroll.Engine {
	if f.payrollEng == nil {
		bridge := payroll.NewAttendanceBridge(f.db, f.ResolutionService())
		f.payrollEng = payroll.NewEngine(f.db, bridge, f.AuditService(), f.NotificationsService())
	}
	return f.payrollEng
}

func (f *Factory) PayrollHandler() *payroll.Handler {
	if f.payrollHdlr == nil {
		f.payrollHdlr = payroll.NewHandler(f.PayrollEngine(), f.db, f.cryptoMgr)
	}
	return f.payrollHdlr
}

func (f *Factory) ReportsHandler() *reports.Handler {
	if f.reportsHdlr == nil {
		f.reportsHdlr = reports.NewHandler(reports.NewService(f.db))
	}
	return f.reportsHdlr
}

func (f *Factory) Router() chi.Router {
	f.routerOnce.Do(func() { f.router = buildRouter(f) })
	return f.router
}