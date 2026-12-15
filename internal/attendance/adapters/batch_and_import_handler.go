package adapters

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/devices"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/ingest"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/jobs"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

type BatchAndImportHandler struct {
	ingest  *ingest.Service
	devices *devices.Service
	jobs    *jobs.Service
}

func NewBatchAndImportHandler(ing *ingest.Service, dev *devices.Service, jobsSvc *jobs.Service) *BatchAndImportHandler {
	return &BatchAndImportHandler{ingest: ing, devices: dev, jobs: jobsSvc}
}

func (h *BatchAndImportHandler) RegisterDeviceRoutes(r chi.Router) {
	r.Post("/batch/ingest", h.batchIngest)
}

func (h *BatchAndImportHandler) RegisterAdminRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermAttendanceImport)).Post("/import", h.importFile)
}

// Method 4: Local PC Sync Agent (LAN 4370 / Hikvision / Local DB) & Offline Kiosk Batch
func (h *BatchAndImportHandler) batchIngest(w http.ResponseWriter, r *http.Request) {
	dc, ok := devices.DeviceFromContext(r.Context())
	if !ok {
		writeErr(w, apperr.Unauthorized("UNAUTHENTICATED", "device auth required"))
		return
	}
	var req struct {
		Events []devicePunchReq `json:"events"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Events) == 0 {
		writeErr(w, apperr.Validation("INVALID_BATCH", "events array required"))
		return
	}
	if len(req.Events) > 500 {
		writeErr(w, apperr.Validation("BATCH_TOO_LARGE", "max 500 events per batch"))
		return
	}

	synced, dupes := 0, 0
	var failures []map[string]any
	for idx, ev := range req.Events {
		t := time.Now().UTC()
		if ev.EventTime != nil {
			t = *ev.EventTime
		}
		res, err := h.ingest.Ingest(r.Context(), ingest.PunchInput{
			CompanyID:        dc.CompanyID,
			EmployeeID:       ev.EmployeeID,
			DeviceUserCode:   ev.DeviceUserCode,
			DeviceID:         &dc.DeviceID,
			WorkLocationID:   dc.WorkLocationID,
			SourceType:       dc.SourceType, // local_agent or android_kiosk
			VerificationMode: ev.VerificationMode,
			EventType:        ev.EventType,
			EventTime:        t,
			LivenessScore:    ev.LivenessScore,
			ClientEventID:    ev.ClientEventID,
			IPAddress:        r.RemoteAddr,
		})
		if err != nil {
			failures = append(failures, map[string]any{"index": idx, "code": ev.DeviceUserCode, "error": err.Error()})
			continue
		}
		if res.Duplicate {
			dupes++
		} else {
			synced++
		}
	}
	h.devices.TouchLastSeen(r.Context(), dc.DeviceID, r.RemoteAddr)
	writeOK(w, http.StatusOK, map[string]any{
		"total": len(req.Events), "synced": synced, "duplicates": dupes, "failed": len(failures), "failures": failures,
	})
}

// Method 5: Universal USB Pendrive (.dat / .txt / .csv) Importer
// Small files (<= 200 rows) run inline; large files (> 200 rows or ?async=true)
// enqueue onto hr_attendance_jobs and return 202 Accepted.
func (h *BatchAndImportHandler) importFile(w http.ResponseWriter, r *http.Request) {
	a := auth.MustFromContext(r.Context())
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, apperr.Validation("INVALID_MULTIPART", "upload a .dat or .csv file under 16MB"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, apperr.Validation("MISSING_FILE", "file field is required"))
		return
	}
	defer file.Close()

	tz := h.ingest.LocationTimezone(r.Context(), a.CompanyID, nil)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("IST", 5*3600+1800)
	}

	isCSV := strings.HasSuffix(strings.ToLower(header.Filename), ".csv")
	var parsed []jobs.FileImportRow
	var parseErrs []string
	total := 0

	if isCSV {
		cr := csv.NewReader(file)
		for {
			rec, rErr := cr.Read()
			if rErr == io.EOF {
				break
			}
			if rErr != nil || len(rec) < 2 {
				continue
			}
			code := strings.TrimSpace(rec[0])
			if strings.EqualFold(code, "biometric_code") || strings.EqualFold(code, "employee_code") {
				continue
			}
			total++
			ts, ok := parseFlexibleTime(strings.TrimSpace(rec[1]), loc)
			if !ok {
				parseErrs = append(parseErrs, "invalid time for "+code)
				continue
			}
			evType := "punch"
			if len(rec) >= 3 && strings.TrimSpace(rec[2]) != "" {
				evType = strings.TrimSpace(rec[2])
			}
			parsed = append(parsed, jobs.FileImportRow{Code: code, EventTime: ts, EventType: evType})
		}
	} else {
		sc := bufio.NewScanner(file)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			cols := strings.Split(line, "\t")
			if len(cols) < 2 {
				continue
			}
			total++
			code := strings.TrimSpace(cols[0])
			ts, ok := parseFlexibleTime(strings.TrimSpace(cols[1]), loc)
			if !ok {
				parseErrs = append(parseErrs, "invalid time for "+code)
				continue
			}
			parsed = append(parsed, jobs.FileImportRow{Code: code, EventTime: ts, EventType: "punch"})
		}
	}

	// Enqueue onto durable worker pool for large files (or explicit ?async=true)
	if h.jobs != nil && (len(parsed) > 200 || r.URL.Query().Get("async") == "true") && len(parsed) > 0 {
		job, jErr := h.jobs.EnqueueFileImport(r.Context(), a, header.Filename, tz, isCSV, parsed)
		if jErr != nil {
			writeErr(w, jErr)
			return
		}
		w.Header().Set("Location", fmt.Sprintf("/api/v1/attendance/jobs/%s", job.JobID))
		writeOK(w, http.StatusAccepted, map[string]any{
			"queued":        true,
			"job":           job,
			"parse_errors":  parseErrs,
			"poll_after_ms": 1000,
		})
		return
	}

	imported, dupes := 0, 0
	errs := append([]string{}, parseErrs...)
	for _, row := range parsed {
		res, iErr := h.ingest.Ingest(r.Context(), ingest.PunchInput{
			CompanyID: a.CompanyID, DeviceUserCode: row.Code, SourceType: "file_import",
			VerificationMode: "import", EventType: row.EventType, EventTime: row.EventTime, ActorUserID: &a.UserID,
		})
		if iErr != nil {
			errs = append(errs, row.Code+": "+iErr.Error())
		} else if res.Duplicate {
			dupes++
		} else {
			imported++
		}
	}

	writeOK(w, http.StatusOK, map[string]any{
		"total": total, "imported": imported, "duplicates": dupes, "failed": len(errs), "errors": errs,
	})
}

func parseFlexibleTime(raw string, loc *time.Location) (time.Time, bool) {
	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"02-01-2006 15:04:05",
		"02/01/2006 15:04:05",
	}
	for _, l := range layouts {
		if l == time.RFC3339 {
			if t, err := time.Parse(l, raw); err == nil {
				return t.UTC(), true
			}
		} else if t, err := time.ParseInLocation(l, raw, loc); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func writeOK(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
}

func writeErr(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(apperr.StatusOf(err))
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false, "error": map[string]any{"code": apperr.CodeOf(err), "message": apperr.MessageOf(err)},
	})
}