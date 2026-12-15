// internal/hr/reports/handler.go
package reports

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"

	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
)

type Handler struct {
	*handler.Base
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{Base: &handler.Base{}, svc: svc} }

func (h *Handler) TodayDashboard(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	res, err := h.svc.GetTodayDashboard(r.Context(), actor, h.QueryString(r, "date", ""))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) DailyMIS(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	var locID *int64
	if n := h.QueryInt(r, "work_location_id", 0); n > 0 {
		v := int64(n)
		locID = &v
	}
	f := DailyFilter{
		Date:           h.QueryString(r, "date", ""),
		DepartmentID:   h.QueryUUIDPtr(r, "department_id"),
		WorkLocationID: locID,
		Status:         h.QueryString(r, "status", ""),
	}
	items, err := h.svc.GetDailyMIS(r.Context(), actor, f)
	if err != nil {
		h.Fail(w, err)
		return
	}
	if h.QueryString(r, "format", "") == "csv" {
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		_ = cw.Write([]string{"Employee Code", "Biometric ID", "Name", "Department", "Location", "Status", "Worked (min)", "Expected (min)", "Late (min)", "OT (min)", "Payable", "Source"})
		for _, it := range items {
			_ = cw.Write([]string{
				it.EmployeeCode, strVal(it.BiometricCode), it.FullName, strVal(it.DepartmentName), strVal(it.LocationName),
				it.Status, fmt.Sprint(it.WorkedMinutes), fmt.Sprint(it.ExpectedMinutes),
				fmt.Sprint(it.LateMinutes), fmt.Sprint(it.OvertimeMinutes), fmt.Sprintf("%.2f", it.PayableFraction), it.Source,
			})
		}
		cw.Flush()
		writeCSV(w, "daily_attendance_mis.csv", buf.Bytes())
		return
	}
	h.Success(w, items)
}

func (h *Handler) MonthlyMuster(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	var locID *int64
	if n := h.QueryInt(r, "work_location_id", 0); n > 0 {
		v := int64(n)
		locID = &v
	}
	f := MusterFilter{
		Month:          h.QueryString(r, "month", ""),
		DepartmentID:   h.QueryUUIDPtr(r, "department_id"),
		WorkLocationID: locID,
	}
	res, err := h.svc.GetMonthlyMuster(r.Context(), actor, f)
	if err != nil {
		h.Fail(w, err)
		return
	}
	if h.QueryString(r, "format", "") == "csv" {
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		header := []string{"Code", "Name", "Department", "Designation"}
		for d := 1; d <= res.DaysInMonth; d++ {
			header = append(header, fmt.Sprintf("D%02d", d))
		}
		header = append(header, "Present", "Late", "HalfDay", "Absent", "Leave", "Exempt", "PayableDays", "WorkedHrs", "OT_Hrs")
		_ = cw.Write(header)
		for _, row := range res.Rows {
			rec := []string{row.EmployeeCode, row.FullName, strVal(row.DepartmentName), strVal(row.DesignationName)}
			rec = append(rec, row.DailyCodes...)
			rec = append(rec,
				fmt.Sprint(row.PresentDays), fmt.Sprint(row.LateDays), fmt.Sprint(row.HalfDays),
				fmt.Sprint(row.AbsentDays), fmt.Sprint(row.LeaveDays), fmt.Sprint(row.ExemptDays),
				fmt.Sprintf("%.2f", row.PayableDays), fmt.Sprintf("%.1f", row.WorkedHours), fmt.Sprintf("%.1f", row.OvertimeHours),
			)
			_ = cw.Write(rec)
		}
		cw.Flush()
		writeCSV(w, fmt.Sprintf("muster_%s.csv", res.Month), buf.Bytes())
		return
	}
	h.Success(w, res)
}

func (h *Handler) EmployeePersonReport(w http.ResponseWriter, r *http.Request) {
	empID, ok := h.UUIDParam(w, r, "employeeID")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.GetEmployeePersonReport(r.Context(), actor, empID, h.QueryString(r, "month", ""))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) PayrollMIS(w http.ResponseWriter, r *http.Request) {
	runID := h.QueryUUIDPtr(r, "run_id")
	if runID == nil {
		h.FailMsg(w, http.StatusBadRequest, "MISSING_RUN_ID", "run_id query param is required")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.GetPayrollMIS(r.Context(), actor, *runID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	if h.QueryString(r, "format", "") == "csv" {
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		_ = cw.Write([]string{"Code", "Employee Name", "Department", "Total Days", "Payable Days", "Unpaid Days", "Gross (INR)", "Deductions (INR)", "Net Pay (INR)"})
		for _, row := range res.Rows {
			_ = cw.Write([]string{
				row.EmployeeCode, row.EmployeeName, row.DepartmentName,
				fmt.Sprintf("%.1f", row.TotalDays), fmt.Sprintf("%.2f", row.PayableDays), fmt.Sprintf("%.2f", row.UnpaidDays),
				fmt.Sprintf("%.2f", row.GrossAmount), fmt.Sprintf("%.2f", row.Deductions), fmt.Sprintf("%.2f", row.NetAmount),
			})
		}
		cw.Flush()
		writeCSV(w, fmt.Sprintf("payroll_%s_%s.csv", res.Run.PeriodStart, res.Run.PeriodEnd), buf.Bytes())
		return
	}
	h.Success(w, res)
}

func writeCSV(w http.ResponseWriter, filename string, data []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}