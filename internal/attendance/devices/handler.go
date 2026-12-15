package devices

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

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
	res, err := h.svc.ListDevices(r.Context(), actor)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterDeviceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.RegisterDevice(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/attendance/devices/%s", res.DeviceID), res)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	deviceID := chi.URLParam(r, "deviceID")
	var req UpdateDeviceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.UpdateDevice(r.Context(), actor, deviceID, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) IssueToken(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	tok, err := h.svc.IssueToken(r.Context(), actor, chi.URLParam(r, "deviceID"), RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", map[string]string{"device_token": tok})
}

func (h *Handler) RevokeTokens(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	n, err := h.svc.RevokeTokens(r.Context(), actor, chi.URLParam(r, "deviceID"), RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]int64{"revoked_count": n})
}