package employees

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
)

type Handler struct {
	*handler.Base
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{Base: &handler.Base{}, svc: svc}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	activeOnly := false
	if b := h.QueryBoolPtr(r, "active_only"); b != nil {
		activeOnly = *b
	}
	var locID *int64
	if n := h.QueryInt(r, "work_location_id", 0); n > 0 {
		v := int64(n)
		locID = &v
	}
	f := ListFilter{
		Search:         h.QueryString(r, "q", ""),
		ActiveOnly:     activeOnly,
		WorkLocationID: locID,
		DepartmentID:   h.QueryUUIDPtr(r, "department_id"),
		Status:         h.QueryString(r, "status", ""),
	}
	res, err := h.svc.List(r.Context(), actor, f)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.GetByID(r.Context(), actor, id)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req CreateEmployeeInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.Create(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/hr/employees/%s", res.EmployeeID), res)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req UpdateEmployeeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.Update(r.Context(), actor, id, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) Exit(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req ExitEmployeeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.Exit(r.Context(), actor, id, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

// BulkCreate accepts CSV upload (multipart), JSON with `csv` string, or JSON with `rows[]`,
// enqueues an async import job, and returns 202 Accepted with the job descriptor.
func (h *Handler) BulkCreate(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	var rows []CreateEmployeeInput

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			h.FailMsg(w, http.StatusBadRequest, "INVALID_MULTIPART", "failed to parse upload")
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			h.FailMsg(w, http.StatusBadRequest, "MISSING_FILE", "CSV file is required")
			return
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, 4<<20))
		if err != nil {
			h.FailMsg(w, http.StatusBadRequest, "READ_FAILED", "failed to read CSV file")
			return
		}
		parsed, err := ParseBulkCSV(string(raw))
		if err != nil {
			h.Fail(w, err)
			return
		}
		rows = parsed
	} else {
		var req struct {
			CSV  string                `json:"csv"`
			Rows []CreateEmployeeInput `json:"rows"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
			return
		}
		if strings.TrimSpace(req.CSV) != "" {
			parsed, err := ParseBulkCSV(req.CSV)
			if err != nil {
				h.Fail(w, err)
				return
			}
			rows = parsed
		} else {
			rows = req.Rows
		}
	}

	if len(rows) == 0 {
		h.FailMsg(w, http.StatusBadRequest, "EMPTY_IMPORT", "no employee rows to import")
		return
	}

	resp, err := h.svc.EnqueueBulkImport(r.Context(), actor, rows, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}

	w.Header().Set("Location", fmt.Sprintf("/api/v1/hr/employees/bulk/%s", resp.Job.JobID))
	h.WriteJSON(w, http.StatusAccepted, map[string]any{"success": true, "data": resp})
}

func (h *Handler) GetImportJob(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	job, err := h.svc.GetImportJob(r.Context(), actor.CompanyID, id)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, job)
}

func (h *Handler) ListImportJobs(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	limit := h.QueryInt(r, "limit", 20)
	items, err := h.svc.ListImportJobs(r.Context(), actor.CompanyID, limit)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}