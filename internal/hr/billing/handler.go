// internal/hr/billing/handler.go
package billing

import (
	"encoding/json"
	"io"
	"net/http"


	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
)

type Handler struct {
	*handler.Base
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{Base: &handler.Base{}, svc: svc} }

// ── HR Owner Self-Serve ──────────────────────────────────────────────────────

func (h *Handler) HROverview(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetCompanyOverview(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) HRListInvoices(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListInvoices(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) HRListPayments(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListPayments(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) HRPreviewCoupon(w http.ResponseWriter, r *http.Request) {
	var req PreviewCouponRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.PreviewCoupon(r.Context(), h.MustActor(r.Context()).CompanyID, req)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) HRCheckout(w http.ResponseWriter, r *http.Request) {
	var req CheckoutRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.CreateCheckout(r.Context(), actor.CompanyID, req, actor, h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

func (h *Handler) HRVerifyRazorpay(w http.ResponseWriter, r *http.Request) {
	var req VerifyRazorpayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.VerifyRazorpayPayment(r.Context(), actor.CompanyID, req, actor, h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

// ── Platform Admin Endpoints ─────────────────────────────────────────────────

func (h *Handler) PlatformListPlans(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListPlans(r.Context(), false)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) PlatformListCompanies(w http.ResponseWriter, r *http.Request) {
	limit := h.QueryInt(r, "limit", 30)
	offset := h.QueryInt(r, "offset", 0)
	items, total, err := h.svc.ListCompanies(r.Context(), h.QueryString(r, "search", ""), h.QueryString(r, "status", ""), limit, offset)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

func (h *Handler) PlatformGetCompany(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	res, err := h.svc.GetCompanyOverview(r.Context(), cid)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) PlatformExtendTrial(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	var req ExtendTrialRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		req.Days = 7
	}
	res, err := h.svc.ExtendTrial(r.Context(), cid, req.Days, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) PlatformRenew(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	var req struct {
		BillingCycle string `json:"billing_cycle"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	res, err := h.svc.RenewSubscription(r.Context(), cid, req.BillingCycle, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) PlatformCancel(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	var req CancelSubRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := h.svc.CancelSubscription(r.Context(), cid, req, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"canceled": true})
}

func (h *Handler) PlatformReactivate(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	if err := h.svc.ReactivateSubscription(r.Context(), cid, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"reactivated": true})
}

func (h *Handler) PlatformListCoupons(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListCoupons(r.Context())
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) PlatformCreateCoupon(w http.ResponseWriter, r *http.Request) {
	var req CreateCouponRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.CreateCoupon(r.Context(), req, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

func (h *Handler) PlatformUpdateCouponStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "couponID")
	if !ok {
		return
	}
	var req struct {
		IsActive bool `json:"is_active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	if err := h.svc.SetCouponActive(r.Context(), id, req.IsActive, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"updated": true})
}

func (h *Handler) PlatformListInvoices(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	items, err := h.svc.ListInvoices(r.Context(), cid)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) PlatformListPayments(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	items, err := h.svc.ListPayments(r.Context(), cid)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) PlatformRecordManualPayment(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	var req RecordManualPaymentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.RecordManualPayment(r.Context(), cid, req, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

func (h *Handler) RazorpayWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "failed to read body")
		return
	}
	status, err := h.svc.ProcessRazorpayWebhook(r.Context(), raw, r.Header.Get("X-Razorpay-Signature"), r.Header.Get("X-Razorpay-Event-Id"))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]string{"status": status})
}

func (h *Handler) PlatformProvisionCompany(w http.ResponseWriter, r *http.Request) {
	var req ProvisionCompanyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.ProvisionCompany(r.Context(), req, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}
func (h *Handler) PlatformListLocations(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	items, err := h.svc.ListCompanyLocations(r.Context(), cid)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) PlatformCreateLocation(w http.ResponseWriter, r *http.Request) {
	cid, ok := h.Int64Param(w, r, "companyID")
	if !ok {
		return
	}
	var req CreateHRLocationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.CreateCompanyLocation(r.Context(), cid, req, h.MustActor(r.Context()), h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}