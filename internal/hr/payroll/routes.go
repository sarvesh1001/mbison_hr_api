package payroll

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/components", h.ListComponents)
	r.With(auth.RequirePermission(auth.PermPayrollComponentManage)).Post("/components", h.CreateComponent)

	// Salary structures (explicit per-employee overrides)
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/salary-structures", h.ListSalaries)
	r.With(auth.RequirePermission(auth.PermPayrollSalaryManage)).Post("/salary-structures", h.SetSalary)
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/salary-structures/unassigned", h.ListUnassigned)

	// Salary templates (hierarchical defaults; priority: designation > department > company)
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/salary-templates", h.ListTemplates)
	r.With(auth.RequirePermission(auth.PermPayrollSalaryManage)).Post("/salary-templates", h.UpsertTemplate)
	r.With(auth.RequirePermission(auth.PermPayrollSalaryManage)).Delete("/salary-templates/{templateID}", h.DeleteTemplate)

	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/rules", h.ListRules)
	r.With(auth.RequirePermission(auth.PermPayrollComponentManage)).Post("/rules", h.CreateRule)
	r.With(auth.RequirePermission(auth.PermPayrollComponentManage)).Delete("/rules/{ruleID}", h.DeleteRule)

	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/fines", h.ListFines)
	r.With(auth.RequirePermission(auth.PermPayrollLoanFineManage)).Post("/fines", h.CreateFine)
	r.With(auth.RequirePermission(auth.PermPayrollLoanFineManage)).Delete("/fines/{fineID}", h.DeleteFine)

	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/loans", h.ListLoans)
	r.With(auth.RequirePermission(auth.PermPayrollLoanFineManage)).Post("/loans", h.CreateLoan)

	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/runs", h.ListRuns)
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/runs/{runID}", h.GetRun)
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/runs/{runID}/items", h.ListRunItems)
	r.With(auth.RequirePermission(auth.PermPayrollRun)).Post("/runs", h.CreateRun)
	r.With(auth.RequirePermission(auth.PermPayrollRun)).Post("/runs/{runID}/execute", h.ExecuteRun)
	r.With(auth.RequirePermission(auth.PermPayrollRun)).Delete("/runs/{runID}", h.DeleteRun)
	r.With(auth.RequirePermission(auth.PermPayrollApprove)).Post("/runs/{runID}/approve", h.ApproveRun)
	r.With(auth.RequirePermission(auth.PermPayrollPay)).Post("/runs/{runID}/mark-paid", h.MarkPaid)
	r.With(auth.RequirePermission(auth.PermPayrollRun)).Post("/runs/{runID}/cancel", h.CancelRun)

	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/runs/{runID}/payslips/{employeeID}/pdf", h.PayslipPDF)
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/runs/{runID}/exports/pf-ecr", h.ExportPFECR)
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/runs/{runID}/exports/esi", h.ExportESICSV)
	r.With(auth.RequirePermission(auth.PermPayrollPay)).Get("/runs/{runID}/exports/bank-neft", h.ExportBankNEFTCSV)
}