// internal/hr/payroll/payslip_pdf.go
package payroll

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

func GeneratePayslipPDF(ctx context.Context, dbClient *db.Client, companyID int64, runID, empID uuid.UUID) ([]byte, error) {
	var (
		companyName, empName, empCode string
		start, end                    time.Time
		payable, total, gross, ded, net float64
		itemID                        uuid.UUID
	)
	err := dbClient.ReadDBTX().QueryRow(ctx, `
		SELECT c.name, e.full_name, e.employee_code, r.period_start, r.period_end,
		       pi.item_id, pi.payable_days, pi.total_days, pi.gross_amount, pi.deductions, pi.net_amount
		FROM payroll_items pi
		JOIN payroll_runs r ON r.run_id = pi.run_id
		JOIN hr_companies c ON c.company_id = pi.company_id
		JOIN hr_employees e ON e.employee_id = pi.employee_id
		WHERE pi.company_id = $1 AND pi.run_id = $2 AND pi.employee_id = $3
	`, companyID, runID, empID).Scan(
		&companyName, &empName, &empCode, &start, &end,
		&itemID, &payable, &total, &gross, &ded, &net,
	)
	if err != nil {
		return nil, apperr.NotFound("PAYSLIP_NOT_FOUND", "payslip not found")
	}

	rows, err := dbClient.ReadDBTX().Query(ctx, `
		SELECT component_code, component_type, amount FROM payroll_ledger WHERE item_id = $1 ORDER BY component_type, component_code
	`, itemID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	pdf.SetFont("Arial", "B", 16)
	pdf.Cell(190, 10, companyName)
	pdf.Ln(8)
	pdf.SetFont("Arial", "", 11)
	pdf.Cell(190, 7, fmt.Sprintf("Payslip: %s to %s", start.Format("02 Jan 2006"), end.Format("02 Jan 2006")))
	pdf.Ln(10)
	pdf.Cell(95, 7, "Employee: "+empName)
	pdf.Cell(95, 7, "Code: "+empCode)
	pdf.Ln(6)
	pdf.Cell(95, 7, fmt.Sprintf("Payable Days: %.1f / %.0f", payable, total))
	pdf.Ln(10)

	pdf.SetFont("Arial", "B", 10)
	pdf.Cell(90, 8, "Component")
	pdf.Cell(50, 8, "Type")
	pdf.Cell(50, 8, "Amount (INR)")
	pdf.Ln(8)
	pdf.SetFont("Arial", "", 10)
	for rows.Next() {
		var code, ctype string
		var amt float64
		if rows.Scan(&code, &ctype, &amt) == nil {
			pdf.Cell(90, 7, code)
			pdf.Cell(50, 7, ctype)
			pdf.Cell(50, 7, fmt.Sprintf("%.2f", amt))
			pdf.Ln(7)
		}
	}
	pdf.Ln(6)
	pdf.SetFont("Arial", "B", 11)
	pdf.Cell(190, 8, fmt.Sprintf("Gross: INR %.2f   |   Deductions: INR %.2f   |   Net Pay: INR %.2f", gross, ded, net))

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, apperr.Internal(err)
	}
	return buf.Bytes(), nil
}