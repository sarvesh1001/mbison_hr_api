package audit

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
)

type Handler struct {
	*handler.Base
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{Base: &handler.Base{}, svc: svc}
}

// List handles GET /api/v1/hr/audit (tenant-scoped for company users).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	q := r.URL.Query()

	f := ListFilter{
		Search:     strings.TrimSpace(q.Get("search")),
		Action:     strings.TrimSpace(q.Get("action")),
		EntityType: strings.TrimSpace(q.Get("entity_type")),
		EntityID:   strings.TrimSpace(q.Get("entity_id")),
		Limit:      50,
	}
	if len(f.Search) > 200 {
		h.Fail(w, apperr.Validation("INVALID_SEARCH", "search must not exceed 200 characters"))
		return
	}

	if actor.IsPlatformAdmin {
		if v := q.Get("company_id"); v != "" {
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				h.Fail(w, apperr.Validation("INVALID_COMPANY_ID", "company_id must be an integer"))
				return
			}
			f.CompanyID = &id
		}
	} else {
		cid := actor.CompanyID
		f.CompanyID = &cid
	}

	if v := q.Get("user_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			h.Fail(w, apperr.Validation("INVALID_USER_ID", "user_id must be a UUID"))
			return
		}
		f.CompanyUserID = &id
	}
	if v := q.Get("from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			h.Fail(w, apperr.Validation("INVALID_FROM", "from must be RFC3339"))
			return
		}
		f.FromTime = &t
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			h.Fail(w, apperr.Validation("INVALID_TO", "to must be RFC3339"))
			return
		}
		f.ToTime = &t
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			h.Fail(w, apperr.Validation("INVALID_LIMIT", "limit must be 1-200"))
			return
		}
		f.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			h.Fail(w, apperr.Validation("INVALID_OFFSET", "offset must be >= 0"))
			return
		}
		f.Offset = n
	}

	logs, total, err := h.svc.List(r.Context(), f)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]any{
		"items":  logs,
		"total":  total,
		"limit":  f.Limit,
		"offset": f.Offset,
	})
}

// GetByID handles GET /api/v1/hr/audit/{id}.
func (h *Handler) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := h.Int64Param(w, r, "id")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	var companyScope *int64
	if !actor.IsPlatformAdmin {
		cid := actor.CompanyID
		companyScope = &cid
	}
	logRow, err := h.svc.GetByID(r.Context(), companyScope, id)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, logRow)
}