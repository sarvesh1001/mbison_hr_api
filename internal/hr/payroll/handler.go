package payroll

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/crypto"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
)

type Handler struct {
	*handler.Base
	engine    *Engine
	db        *db.Client
	cryptoMgr *crypto.Manager
}

func NewHandler(engine *Engine, dbClient *db.Client, cm *crypto.Manager) *Handler {
	return &Handler{Base: &handler.Base{}, engine: engine, db: dbClient, cryptoMgr: cm}
}

func (h *Handler) ListComponents(w http.ResponseWriter, r *http.Request) {
	items, err := h.engine.ListComponents(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) CreateComponent(w http.ResponseWriter, r *http.Request) {
	var req CreateComponentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.engine.CreateComponent(r.Context(), h.MustActor(r.Context()), req, metaFrom(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

func (h *Handler) ListSalaries(w http.ResponseWriter, r *http.Request) {
	items, err := h.engine.ListSalaryStructures(r.Context(), h.MustActor(r.Context()))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) SetSalary(w http.ResponseWriter, r *http.Request) {
	var req SetSalaryStructureRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	id, err := h.engine.SetSalaryStructure(r.Context(), h.MustActor(r.Context()), req, metaFrom(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", map[string]any{"salary_id": id})
}

// ── Salary Templates ────────────────────────────────────────────────────────

func (h *Handler) ListTemplates(w http.ResponseWriter, r *http.Request) {
	items, err := h.engine.ListTemplates(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) UpsertTemplate(w http.ResponseWriter, r *http.Request) {
	var req UpsertSalaryTemplateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.engine.UpsertTemplate(r.Context(), h.MustActor(r.Context()), req, metaFrom(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

func (h *Handler) DeleteTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "templateID")
	if !ok {
		return
	}
	if err := h.engine.DeleteTemplate(r.Context(), h.MustActor(r.Context()), id, metaFrom(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"deleted": true})
}

func (h *Handler) ListUnassigned(w http.ResponseWriter, r *http.Request) {
	items, err := h.engine.ListUnassignedEmployees(r.Context(), h.MustActor(r.Context()))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

// ── Rules, Fines, Loans ─────────────────────────────────────────────────────

func (h *Handler) ListRules(w http.ResponseWriter, r *http.Request) {
	items, err := h.engine.ListAttendanceRules(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) CreateRule(w http.ResponseWriter, r *http.Request) {
	var req CreateAttendanceRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.engine.CreateAttendanceRule(r.Context(), h.MustActor(r.Context()), req, metaFrom(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

func (h *Handler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "ruleID")
	if !ok {
		return
	}
	if err := h.engine.DeleteAttendanceRule(r.Context(), h.MustActor(r.Context()), id, metaFrom(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"deleted": true})
}

func (h *Handler) ListFines(w http.ResponseWriter, r *http.Request) {
	items, err := h.engine.ListFines(r.Context(), h.MustActor(r.Context()))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) CreateFine(w http.ResponseWriter, r *http.Request) {
	var req CreateFineRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.engine.CreateFine(r.Context(), h.MustActor(r.Context()), req, metaFrom(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

func (h *Handler) DeleteFine(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "fineID")
	if !ok {
		return
	}
	if err := h.engine.DeleteFine(r.Context(), h.MustActor(r.Context()), id, metaFrom(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"deleted": true})
}

func (h *Handler) ListLoans(w http.ResponseWriter, r *http.Request) {
	items, err := h.engine.ListLoans(r.Context(), h.MustActor(r.Context()))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) CreateLoan(w http.ResponseWriter, r *http.Request) {
	var req CreateLoanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.engine.CreateLoan(r.Context(), h.MustActor(r.Context()), req, metaFrom(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

// ── Runs ────────────────────────────────────────────────────────────────────

func (h *Handler) ListRuns(w http.ResponseWriter, r *http.Request) {
	items, err := h.engine.ListRuns(r.Context(), h.MustActor(r.Context()), h.QueryInt(r, "limit", 30))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) GetRun(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	res, err := h.engine.GetRun(r.Context(), h.MustActor(r.Context()), runID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) ListRunItems(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	items, err := h.engine.ListRunItems(r.Context(), h.MustActor(r.Context()), runID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) CreateRun(w http.ResponseWriter, r *http.Request) {
	var req CreateRunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.engine.CreateRun(r.Context(), actor, req, metaFrom(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/hr/payroll/runs/%s", res.RunID), res)
}

func (h *Handler) ExecuteRun(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	if err := h.engine.ExecuteRun(r.Context(), h.MustActor(r.Context()), runID, metaFrom(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.WriteJSON(w, http.StatusAccepted, map[string]any{"success": true, "data": map[string]string{"status": "executing"}})
}

// DeleteRun hard-deletes a draft/failed/calculated/cancelled payroll run and
// releases fines/loan EMIs it had reserved. Approved/paid runs are immutable.
func (h *Handler) DeleteRun(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	if err := h.engine.DeleteRun(r.Context(), h.MustActor(r.Context()), runID, metaFrom(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"deleted": true})
}

func (h *Handler) ApproveRun(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	if err := h.engine.ApproveRun(r.Context(), h.MustActor(r.Context()), runID, metaFrom(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]string{"status": "approved"})
}

func (h *Handler) MarkPaid(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	if err := h.engine.MarkPaid(r.Context(), h.MustActor(r.Context()), runID, metaFrom(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]string{"status": "paid"})
}

func (h *Handler) CancelRun(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	if err := h.engine.CancelRun(r.Context(), h.MustActor(r.Context()), runID, metaFrom(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]string{"status": "cancelled"})
}

func (h *Handler) PayslipPDF(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	empID, ok := h.UUIDParam(w, r, "employeeID")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	allowed, err := h.engine.CanAccessEmployeePayslip(r.Context(), actor, empID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	if !allowed {
		h.Fail(w, ErrForbiddenPayslipAccess)
		return
	}

	pdfBytes, err := GeneratePayslipPDF(r.Context(), h.db, actor.CompanyID, runID, empID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", "inline; filename=payslip.pdf")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdfBytes)
}

// ── Statutory & Bank Compliance Exports ──────────────────────────────────────

func (h *Handler) ExportPFECR(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	data, filename, err := ExportPFECR(r.Context(), h.db, h.MustActor(r.Context()), runID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) ExportESICSV(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	data, filename, err := ExportESICSV(r.Context(), h.db, h.MustActor(r.Context()), runID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) ExportBankNEFTCSV(w http.ResponseWriter, r *http.Request) {
	runID, ok := h.UUIDParam(w, r, "runID")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	data, filename, err := ExportBankNEFTCSV(r.Context(), h.db, h.cryptoMgr, actor, runID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	if h.engine.audit != nil {
		_ = h.engine.audit.LogStandalone(r.Context(), audit.Entry{
			Action:     "hr.payroll.export_bank_neft",
			EntityType: "payroll_run",
			EntityID:   runID.String(),
			CompanyID:  &actor.CompanyID,
			Actor:      actor,
			DeviceID:   actor.DeviceID,
			IPAddress:  audit.ExtractIP(r),
			UserAgent:  r.UserAgent(),
		})
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func metaFrom(r *http.Request) RequestMeta {
	return RequestMeta{IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent()}
}