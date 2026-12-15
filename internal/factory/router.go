package factory

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/idempotency"
	"github.com/bhavikachhabra/mbison-hr-api/internal/obs"
)

func buildRouter(f *Factory) chi.Router {
	r := chi.NewRouter()
	m := f.Metrics()

	r.Use(corsMiddleware(f.Config().CORSOrigins, f.Config().IsProduction()))
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(m.Middleware)
	r.Use(obs.RequestLogger(f.Logger()))
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))
	r.Use(idempotency.Middleware)

	r.Handle("/metrics", obs.MetricsAuth(f.Config().MetricsToken, m.Handler()))
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "mbison-hr-api"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if err := f.Health(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
	})

	// Method 3: Wall Biometric ADMS Cloud Push (/iclock/cdata, /iclock/getrequest)
	f.ADMSHandler().RegisterRoutes(r)

	// Public Razorpay Webhook
	f.BillingHandler().RegisterWebhookRoutes(r)

	// Internal hook called by mbison-auth when a user logs into HR PWA
	r.Post("/internal/auth/claims", f.ClaimsHookHandler().ResolveClaims)

	r.Route("/api/v1", func(r chi.Router) {
		// Platform Admin HR Billing & Cross-Company Audit Console
		r.Route("/platform/hr", func(r chi.Router) {
			r.Use(auth.RequireAuth(f.jwtVerifier, f.sessionValidator))
			r.Use(auth.RequirePlatformAdmin)

			f.BillingHandler().RegisterPlatformRoutes(r)
			r.Get("/audit", f.AuditHandler().List)
			r.Get("/audit/{id}", f.AuditHandler().GetByID)
		})

		// Onboarding & Access Check (allowed even before HR subscription exists)
		r.Route("/hr", func(r chi.Router) {
			r.Use(auth.RequireAuth(f.jwtVerifier, f.sessionValidator))
			r.Use(auth.RequireCompanyUser)
			r.Use(auth.RequireDeviceMatch)

			f.OnboardingHandler().RegisterRoutes(r)
			f.NotificationsHandler().RegisterRoutes(r)
			r.Route("/khatabook", func(r chi.Router) {
				f.KhatabookHandler().RegisterRoutes(r)
			})
			// Billing stays accessible even if trial expired so owner can pay ₹600/mo!
			r.Route("/billing", func(r chi.Router) {
				f.BillingHandler().RegisterHRRoutes(r)
			})

			// Active HR Subscription required for all business operations
			r.Group(func(r chi.Router) {
				r.Use(f.subChecker.RequireUsableSubscription)
				f.OrgHandler().RegisterRoutes(r)
				f.EmployeeHandler().RegisterRoutes(r)
				f.LeaveHandler().RegisterRoutes(r)
				f.AuditHandler().RegisterRoutes(r)
				f.ReportsHandler().RegisterRoutes(r)
				r.Route("/payroll", func(r chi.Router) {
					f.PayrollHandler().RegisterRoutes(r)
				})
			})
		})

		// Attendance Admin & Employee Self-Punch
		r.Route("/attendance", func(r chi.Router) {
			r.Use(auth.RequireAuth(f.jwtVerifier, f.sessionValidator))
			r.Use(auth.RequireCompanyUser)
			r.Use(auth.RequireDeviceMatch)
			r.Use(f.subChecker.RequireUsableSubscription)

			f.DeviceHandler().RegisterAdminRoutes(r)
			f.KioskHandler().RegisterUserRoutes(r)
			f.BatchAndImportHandler().RegisterAdminRoutes(r)
			f.SchedulesHandler().RegisterRoutes(r)
			f.ResolutionHandler().RegisterRoutes(r)
			f.AttendanceJobsHandler().RegisterRoutes(r)
		})

		// Methods 1, 2 & 4: Android Kiosk, USB OTG Fingerprint & Local PC Sync Agent
		r.Route("/attendance-device", func(r chi.Router) {
			r.Use(f.DeviceService().AuthenticateDevice)
			f.KioskHandler().RegisterDeviceRoutes(r)
			f.BatchAndImportHandler().RegisterDeviceRoutes(r)
		})
	})

	return r
}

func corsMiddleware(allowed []string, isProd bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" {
				w.Header().Add("Vary", "Origin")
				ok := !isProd && len(allowed) == 0
				for _, a := range allowed {
					if strings.TrimSpace(a) == origin {
						ok = true
						break
					}
				}
				if ok {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-Device-ID, X-Company-ID, X-Device-Token, X-Idempotency-Key")
				}
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}