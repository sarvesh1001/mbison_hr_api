package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/notifications"
)

type Engine struct {
	db       *db.Client
	repo     *Repository
	bridge   AttendanceBridge
	audit    *audit.Service
	notif    *notifications.Service
	wakeupFn func()
}

func NewEngine(dbClient *db.Client, bridge AttendanceBridge, auditSvc *audit.Service, notifSvc *notifications.Service) *Engine {
	return &Engine{
		db:     dbClient,
		repo:   NewRepository(),
		bridge: bridge,
		audit:  auditSvc,
		notif:  notifSvc,
	}
}

func (e *Engine) SetWakeup(fn func()) {
	e.wakeupFn = fn
}

func (e *Engine) SeedDefaultComponents(ctx context.Context, companyID int64) error {
	defaults := [][]any{
		{"BASIC", "earning", "Basic Salary", true, true},
		{"HRA", "earning", "House Rent Allowance", true, true},
		{"OT_PAY", "earning", "Overtime Pay", true, true},
		{"LATE_DED", "deduction", "Late Arrival Deduction", false, true},
		{"ABSENT_DED", "deduction", "Absent Deduction", false, true},
		{"FINE", "deduction", "Employee Fine", false, true},
		{"LOAN_EMI", "deduction", "Loan EMI Recovery", false, true},
		{"PF_EMP", "deduction", "Provident Fund (Employee)", false, true},
		{"PF_ER", "employer_contribution", "Provident Fund (Employer)", false, true},
		{"ESI_EMP", "deduction", "ESI (Employee)", false, true},
		{"ESI_ER", "employer_contribution", "ESI (Employer)", false, true},
		{"PT", "deduction", "Professional Tax", false, true},
		{"TDS", "deduction", "Income Tax (TDS)", false, true},
	}
	for _, d := range defaults {
		_, _ = e.db.DBTX().Exec(ctx, `
			INSERT INTO payroll_components (company_id, component_code, component_type, description, is_taxable, is_system)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (company_id, component_code) DO NOTHING
		`, companyID, d[0], d[1], d[2], d[3], d[4])
	}
	return nil
}

func (e *Engine) ListComponents(ctx context.Context, companyID int64) ([]PayrollComponent, error) {
	_ = e.SeedDefaultComponents(ctx, companyID)
	items, err := e.repo.ListComponents(ctx, e.db.ReadDBTX(), companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (e *Engine) CreateComponent(ctx context.Context, actor auth.Actor, req CreateComponentRequest, meta RequestMeta) (*PayrollComponent, error) {
	code := strings.ToUpper(strings.TrimSpace(req.ComponentCode))
	ctype := strings.TrimSpace(req.ComponentType)
	desc := strings.TrimSpace(req.Description)
	if code == "" || desc == "" || (ctype != "earning" && ctype != "deduction" && ctype != "employer_contribution") {
		return nil, ErrInvalidRuleInput
	}
	var c PayrollComponent
	err := e.db.WithTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO payroll_components (company_id, component_code, component_type, description, is_taxable)
			VALUES ($1,$2,$3,$4,$5)
			RETURNING component_id, company_id, component_code, component_type, description, is_taxable, is_system, is_active
		`, actor.CompanyID, code, ctype, desc, req.IsTaxable).Scan(
			&c.ComponentID, &c.CompanyID, &c.ComponentCode, &c.ComponentType, &c.Description, &c.IsTaxable, &c.IsSystem, &c.IsActive,
		)
		if err != nil {
			return apperr.Conflict("COMPONENT_EXISTS", err.Error())
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.component_create", EntityType: "payroll_component", EntityID: c.ComponentID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(c),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (e *Engine) ListSalaryStructures(ctx context.Context, actor auth.Actor) ([]SalaryStructure, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, e.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []SalaryStructure{}, nil
	}
	items, err := e.repo.ListSalaryStructures(ctx, e.db.ReadDBTX(), actor.CompanyID, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

// SetSalaryStructure creates an explicit employee salary structure.
//
// If Components are provided and MonthlyGross is zero, MonthlyGross is
// automatically derived from the sum of the component amounts. Conversely, if
// only MonthlyGross is provided, it is auto-split into BASIC (50%) + HRA (50%).
func (e *Engine) SetSalaryStructure(ctx context.Context, actor auth.Actor, req SetSalaryStructureRequest, meta RequestMeta) (uuid.UUID, error) {
	if req.EmployeeID == uuid.Nil || req.MonthlyGross < 0 || req.MonthlyTDS < 0 {
		return uuid.Nil, ErrInvalidSalaryInput
	}

	// Auto-compute gross from components when the caller supplied component
	// amounts directly (e.g. BASIC=15000, HRA=6000, CONV=4000 → gross=25000).
	if req.MonthlyGross == 0 && len(req.Components) > 0 {
		var sum float64
		for _, c := range req.Components {
			sum += c.Amount
		}
		req.MonthlyGross = sum
	}

	// Auto-split into BASIC + HRA if only a gross amount was provided.
	comps := req.Components
	if len(comps) == 0 && req.MonthlyGross > 0 {
		half := math.Round(req.MonthlyGross * 0.5)
		comps = []SalaryComponent{
			{Code: "BASIC", Amount: half},
			{Code: "HRA", Amount: req.MonthlyGross - half},
		}
	}

	if req.MonthlyGross <= 0 {
		return uuid.Nil, ErrInvalidSalaryInput
	}

	effFrom := strings.TrimSpace(req.EffectiveFrom)
	if effFrom == "" {
		effFrom = time.Now().UTC().Format("2006-01-02")
	}
	raw, _ := json.Marshal(comps)

	var id uuid.UUID
	err := e.db.WithTx(ctx, func(tx pgx.Tx) error {
		ok, err := e.repo.ValidateActiveEmployee(ctx, tx, actor.CompanyID, req.EmployeeID)
		if err != nil {
			return apperr.Internal(err)
		}
		if !ok {
			return ErrEmployeeNotFound
		}
		locID, err := e.repo.GetEmployeeLocationID(ctx, tx, actor.CompanyID, req.EmployeeID)
		if err != nil {
			return err
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, locID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}

		err = tx.QueryRow(ctx, `
			INSERT INTO employee_salary_structures (
				company_id, employee_id, effective_from, monthly_gross, components,
				pf_enabled, esi_enabled, pt_enabled, tds_enabled, monthly_tds
			) VALUES ($1,$2,$3::date,$4,$5,$6,$7,$8,$9,$10) RETURNING salary_id
		`, actor.CompanyID, req.EmployeeID, effFrom, req.MonthlyGross, raw,
			req.PFEnabled, req.ESIEnabled, req.PTEnabled, req.TDSEnabled, req.MonthlyTDS).Scan(&id)
		if err != nil {
			return apperr.Internal(err)
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.salary_set", EntityType: "employee_salary_structure", EntityID: id.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(req),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	return id, err
}

// ── Salary templates (hierarchical defaults) ────────────────────────────────

func (e *Engine) ListTemplates(ctx context.Context, companyID int64) ([]SalaryTemplate, error) {
	items, err := e.repo.ListSalaryTemplates(ctx, e.db.ReadDBTX(), companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

// UpsertTemplate creates (or replaces) the active salary template for a given
// scope. There is at most one active template per scope key:
//   - company:     exactly one
//   - department:  one per department_id
//   - designation: one per designation_id
//
// The previous active template for the same scope is deactivated atomically.
//
// If Components are provided and MonthlyGross is zero, MonthlyGross is derived
// from the sum of the component amounts; if only MonthlyGross is provided, it
// is auto-split into BASIC + HRA.
func (e *Engine) UpsertTemplate(ctx context.Context, actor auth.Actor, req UpsertSalaryTemplateRequest, meta RequestMeta) (*SalaryTemplate, error) {
	scope := strings.ToLower(strings.TrimSpace(req.ScopeType))
	if scope != "company" && scope != "department" && scope != "designation" {
		return nil, ErrInvalidTemplateInput
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, ErrInvalidTemplateInput
	}
	switch scope {
	case "department":
		if req.DepartmentID == nil || *req.DepartmentID == uuid.Nil {
			return nil, ErrInvalidTemplateInput
		}
	case "designation":
		if req.DesignationID == nil || *req.DesignationID == uuid.Nil {
			return nil, ErrInvalidTemplateInput
		}
	}

	gross := req.MonthlyGross
	comps := req.Components
	if gross == 0 && len(comps) > 0 {
		var sum float64
		for _, c := range comps {
			sum += c.Amount
		}
		gross = sum
	}
	if gross > 0 && len(comps) == 0 {
		half := math.Round(gross * 0.5)
		comps = []SalaryComponent{
			{Code: "BASIC", Amount: half},
			{Code: "HRA", Amount: gross - half},
		}
	}
	if gross <= 0 {
		return nil, ErrInvalidSalaryInput
	}
	compJSON, _ := json.Marshal(comps)

	var out SalaryTemplate
	err := e.db.WithTx(ctx, func(tx pgx.Tx) error {
		// Deactivate the previous active template for the same scope key.
		var deactErr error
		switch scope {
		case "company":
			_, deactErr = tx.Exec(ctx, `
				UPDATE hr_salary_templates SET is_active = false
				WHERE company_id = $1 AND scope_type = 'company' AND is_active = true
			`, actor.CompanyID)
		case "department":
			_, deactErr = tx.Exec(ctx, `
				UPDATE hr_salary_templates SET is_active = false
				WHERE company_id = $1 AND scope_type = 'department' AND department_id = $2 AND is_active = true
			`, actor.CompanyID, *req.DepartmentID)
		case "designation":
			_, deactErr = tx.Exec(ctx, `
				UPDATE hr_salary_templates SET is_active = false
				WHERE company_id = $1 AND scope_type = 'designation' AND designation_id = $2 AND is_active = true
			`, actor.CompanyID, *req.DesignationID)
		}
		if deactErr != nil {
			return apperr.Internal(deactErr)
		}

		var rawComps []byte
		err := tx.QueryRow(ctx, `
			INSERT INTO hr_salary_templates (
				company_id, scope_type, department_id, designation_id, name,
				monthly_gross, components, pf_enabled, esi_enabled, pt_enabled, is_active
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,true)
			RETURNING template_id, company_id, scope_type, department_id, designation_id, name,
			          monthly_gross, components, pf_enabled, esi_enabled, pt_enabled, is_active, created_at
		`, actor.CompanyID, scope, req.DepartmentID, req.DesignationID, name, gross, compJSON,
			req.PFEnabled, req.ESIEnabled, req.PTEnabled).Scan(
			&out.TemplateID, &out.CompanyID, &out.ScopeType, &out.DepartmentID, &out.DesignationID,
			&out.Name, &out.MonthlyGross, &rawComps, &out.PFEnabled, &out.ESIEnabled, &out.PTEnabled,
			&out.IsActive, &out.CreatedAt,
		)
		if err != nil {
			return apperr.Internal(err)
		}
		_ = json.Unmarshal(rawComps, &out.Components)

		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.template_upsert", EntityType: "salary_template", EntityID: out.TemplateID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(out),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (e *Engine) DeleteTemplate(ctx context.Context, actor auth.Actor, templateID uuid.UUID, meta RequestMeta) error {
	return e.db.WithTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			DELETE FROM hr_salary_templates WHERE company_id = $1 AND template_id = $2
		`, actor.CompanyID, templateID)
		if err != nil {
			return apperr.Internal(err)
		}
		if tag.RowsAffected() == 0 {
			return ErrTemplateNotFound
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.template_delete", EntityType: "salary_template", EntityID: templateID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}

// ListUnassignedEmployees returns active employees with neither an explicit
// salary structure nor a matching template — HR needs to configure them.
func (e *Engine) ListUnassignedEmployees(ctx context.Context, actor auth.Actor) ([]UnassignedSalaryEmployee, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, e.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []UnassignedSalaryEmployee{}, nil
	}
	items, err := e.repo.ListUnassignedEmployees(ctx, e.db.ReadDBTX(), actor.CompanyID, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (e *Engine) ListAttendanceRules(ctx context.Context, companyID int64) ([]AttendanceRule, error) {
	items, err := e.repo.ListAttendanceRules(ctx, e.db.ReadDBTX(), companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (e *Engine) CreateAttendanceRule(ctx context.Context, actor auth.Actor, req CreateAttendanceRuleRequest, meta RequestMeta) (*AttendanceRule, error) {
	if (req.RuleType != "overtime" && req.RuleType != "late" && req.RuleType != "absent") ||
		strings.TrimSpace(req.ComponentCode) == "" ||
		(req.CalculationType != "multiplier" && req.CalculationType != "percentage" && req.CalculationType != "flat") ||
		(req.BasedOn != "daily" && req.BasedOn != "hourly") {
		return nil, ErrInvalidRuleInput
	}
	var out AttendanceRule
	err := e.db.WithTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO payroll_attendance_rules (
				company_id, rule_type, component_code, calculation_type, based_on, threshold_mins, value
			) VALUES ($1,$2,$3,$4,$5,$6,$7)
			RETURNING rule_id, company_id, rule_type, component_code, calculation_type, based_on, threshold_mins, value, is_active
		`, actor.CompanyID, req.RuleType, strings.ToUpper(strings.TrimSpace(req.ComponentCode)),
			req.CalculationType, req.BasedOn, req.ThresholdMins, req.Value,
		).Scan(&out.RuleID, &out.CompanyID, &out.RuleType, &out.ComponentCode, &out.CalculationType, &out.BasedOn, &out.ThresholdMins, &out.Value, &out.IsActive)
		if err != nil {
			return apperr.Internal(err)
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.rule_create", EntityType: "payroll_attendance_rule", EntityID: out.RuleID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(out),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (e *Engine) DeleteAttendanceRule(ctx context.Context, actor auth.Actor, ruleID uuid.UUID, meta RequestMeta) error {
	return e.db.WithTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE payroll_attendance_rules SET is_active = false WHERE company_id = $1 AND rule_id = $2`, actor.CompanyID, ruleID)
		if err != nil {
			return apperr.Internal(err)
		}
		if tag.RowsAffected() == 0 {
			return ErrRuleNotFound
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.rule_delete", EntityType: "payroll_attendance_rule", EntityID: ruleID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}

func (e *Engine) ListFines(ctx context.Context, actor auth.Actor) ([]EmployeeFine, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, e.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []EmployeeFine{}, nil
	}
	items, err := e.repo.ListFines(ctx, e.db.ReadDBTX(), actor.CompanyID, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (e *Engine) CreateFine(ctx context.Context, actor auth.Actor, req CreateFineRequest, meta RequestMeta) (*EmployeeFine, error) {
	if req.EmployeeID == uuid.Nil || req.Amount <= 0 || strings.TrimSpace(req.FineDate) == "" {
		return nil, ErrInvalidFineInput
	}
	if _, err := time.Parse("2006-01-02", req.FineDate); err != nil {
		return nil, ErrInvalidFineInput
	}
	code := strings.ToUpper(strings.TrimSpace(req.ComponentCode))
	if code == "" {
		code = "FINE"
	}
	var fineID uuid.UUID
	err := e.db.WithTx(ctx, func(tx pgx.Tx) error {
		ok, err := e.repo.ValidateActiveEmployee(ctx, tx, actor.CompanyID, req.EmployeeID)
		if err != nil {
			return apperr.Internal(err)
		}
		if !ok {
			return ErrEmployeeNotFound
		}
		locID, err := e.repo.GetEmployeeLocationID(ctx, tx, actor.CompanyID, req.EmployeeID)
		if err != nil {
			return err
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, locID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}

		var reasonPtr *string
		if r := strings.TrimSpace(req.Reason); r != "" {
			reasonPtr = &r
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO employee_fines (company_id, employee_id, fine_date, amount, reason, component_code)
			VALUES ($1,$2,$3::date,$4,$5,$6) RETURNING fine_id
		`, actor.CompanyID, req.EmployeeID, req.FineDate, req.Amount, reasonPtr, code).Scan(&fineID)
		if err != nil {
			return apperr.Internal(err)
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.fine_create", EntityType: "employee_fine", EntityID: fineID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(req),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &EmployeeFine{FineID: fineID, CompanyID: actor.CompanyID, EmployeeID: req.EmployeeID, FineDate: req.FineDate, Amount: req.Amount, ComponentCode: code}, nil
}

func (e *Engine) DeleteFine(ctx context.Context, actor auth.Actor, fineID uuid.UUID, meta RequestMeta) error {
	return e.db.WithTx(ctx, func(tx pgx.Tx) error {
		var locID *int64
		err := tx.QueryRow(ctx, `
			SELECT e.work_location_id
			FROM employee_fines f
			JOIN hr_employees e ON e.employee_id = f.employee_id
			WHERE f.company_id = $1 AND f.fine_id = $2 AND f.is_processed = false
			FOR UPDATE OF f
		`, actor.CompanyID, fineID).Scan(&locID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrFineNotFound
		}
		if err != nil {
			return apperr.Internal(err)
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, locID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}

		tag, err := tx.Exec(ctx, `DELETE FROM employee_fines WHERE company_id = $1 AND fine_id = $2 AND is_processed = false`, actor.CompanyID, fineID)
		if err != nil {
			return apperr.Internal(err)
		}
		if tag.RowsAffected() == 0 {
			return ErrFineNotFound
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.fine_delete", EntityType: "employee_fine", EntityID: fineID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}

func (e *Engine) ListLoans(ctx context.Context, actor auth.Actor) ([]EmployeeLoan, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, e.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []EmployeeLoan{}, nil
	}
	items, err := e.repo.ListLoans(ctx, e.db.ReadDBTX(), actor.CompanyID, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (e *Engine) CreateLoan(ctx context.Context, actor auth.Actor, req CreateLoanRequest, meta RequestMeta) (*EmployeeLoan, error) {
	if req.EmployeeID == uuid.Nil || req.Principal <= 0 || req.EMIAmount <= 0 || req.TotalEMIs < 1 {
		return nil, ErrInvalidLoanInput
	}
	firstDue := time.Now().UTC()
	if strings.TrimSpace(req.FirstDueDate) != "" {
		t, err := time.Parse("2006-01-02", req.FirstDueDate)
		if err != nil {
			return nil, ErrInvalidLoanInput
		}
		firstDue = t
	}
	code := strings.ToUpper(strings.TrimSpace(req.ComponentCode))
	if code == "" {
		code = "LOAN_EMI"
	}

	var loanID uuid.UUID
	err := e.db.WithTx(ctx, func(tx pgx.Tx) error {
		ok, err := e.repo.ValidateActiveEmployee(ctx, tx, actor.CompanyID, req.EmployeeID)
		if err != nil {
			return apperr.Internal(err)
		}
		if !ok {
			return ErrEmployeeNotFound
		}
		locID, err := e.repo.GetEmployeeLocationID(ctx, tx, actor.CompanyID, req.EmployeeID)
		if err != nil {
			return err
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, locID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}

		err = tx.QueryRow(ctx, `
			INSERT INTO employee_loans (company_id, employee_id, principal, emi_amount, total_emis, component_code)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING loan_id
		`, actor.CompanyID, req.EmployeeID, req.Principal, req.EMIAmount, req.TotalEMIs, code).Scan(&loanID)
		if err != nil {
			return apperr.Internal(err)
		}

		for i := range req.TotalEMIs {
			due := firstDue.AddDate(0, i, 0)
			if _, err := tx.Exec(ctx, `
				INSERT INTO loan_emis (loan_id, company_id, employee_id, due_date, amount)
				VALUES ($1,$2,$3,$4::date,$5)
			`, loanID, actor.CompanyID, req.EmployeeID, due.Format("2006-01-02"), req.EMIAmount); err != nil {
				return apperr.Internal(err)
			}
		}

		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.loan_create", EntityType: "employee_loan", EntityID: loanID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(req),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &EmployeeLoan{
		LoanID: loanID, CompanyID: actor.CompanyID, EmployeeID: req.EmployeeID,
		Principal: req.Principal, EMIAmount: req.EMIAmount, TotalEMIs: req.TotalEMIs,
		ComponentCode: code, Status: "active",
	}, nil
}

// ── Payroll Runs ─────────────────────────────────────────────────────────────

func (e *Engine) ListRuns(ctx context.Context, actor auth.Actor, limit int) ([]PayrollRun, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, e.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []PayrollRun{}, nil
	}
	items, err := e.repo.ListRuns(ctx, e.db.ReadDBTX(), actor.CompanyID, limit, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (e *Engine) GetRun(ctx context.Context, actor auth.Actor, runID uuid.UUID) (*PayrollRun, error) {
	run, err := e.repo.GetRun(ctx, e.db.ReadDBTX(), actor.CompanyID, runID)
	if err != nil {
		return nil, err
	}
	if ok, err := auth.CanAccessLocation(ctx, e.db.ReadDBTX(), actor, run.WorkLocationID); err != nil {
		return nil, apperr.Internal(err)
	} else if !ok {
		return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this payroll run's location")
	}
	return run, nil
}

func (e *Engine) ListRunItems(ctx context.Context, actor auth.Actor, runID uuid.UUID) ([]PayrollItem, error) {
	if _, err := e.GetRun(ctx, actor, runID); err != nil {
		return nil, err
	}
	ids, all, err := auth.AllowedLocationIDs(ctx, e.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []PayrollItem{}, nil
	}
	items, err := e.repo.ListRunItems(ctx, e.db.ReadDBTX(), actor.CompanyID, runID, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (e *Engine) CreateRun(ctx context.Context, actor auth.Actor, req CreateRunRequest, meta RequestMeta) (*PayrollRun, error) {
	sd, err1 := time.Parse("2006-01-02", req.PeriodStart)
	ed, err2 := time.Parse("2006-01-02", req.PeriodEnd)
	if err1 != nil || err2 != nil || ed.Before(sd) {
		return nil, ErrInvalidPeriod
	}
	_ = e.SeedDefaultComponents(ctx, actor.CompanyID)

	ids, all, err := auth.AllowedLocationIDs(ctx, e.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	locID := req.WorkLocationID
	if !all {
		if locID == nil {
			if len(ids) == 1 {
				v := ids[0]
				locID = &v
			} else {
				return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "work_location_id is required for location-scoped payroll runs")
			}
		} else if !slices.Contains(ids, *locID) {
			return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this work location")
		}
	}
	if locID != nil {
		ok, err := e.repo.ValidateLocationInCompany(ctx, e.db.ReadDBTX(), actor.CompanyID, *locID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		if !ok {
			return nil, apperr.Validation("INVALID_LOCATION", "work_location_id not found or inactive")
		}
	}

	var locked bool
	_ = e.db.ReadDBTX().QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM payroll_period_locks WHERE company_id = $1 AND period_start <= $3 AND period_end >= $2)
	`, actor.CompanyID, sd, ed).Scan(&locked)
	if locked {
		return nil, ErrPeriodLocked
	}
	if locID != nil {
		var locLocked bool
		_ = e.db.ReadDBTX().QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM payroll_runs
				WHERE company_id = $1 AND work_location_id = $4
				  AND status IN ('approved', 'paid')
				  AND period_start <= $3 AND period_end >= $2
			)
		`, actor.CompanyID, sd, ed, *locID).Scan(&locLocked)
		if locLocked {
			return nil, ErrPeriodLocked
		}
	}

	var run *PayrollRun
	err = e.db.WithTx(ctx, func(tx pgx.Tx) error {
		var runID uuid.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO payroll_runs (company_id, work_location_id, period_start, period_end, status, created_by)
			VALUES ($1, $2, $3, $4, 'draft', $5) RETURNING run_id
		`, actor.CompanyID, locID, sd, ed, actor.UserID).Scan(&runID)
		if err != nil {
			return apperr.Internal(err)
		}
		run, err = e.repo.GetRun(ctx, tx, actor.CompanyID, runID)
		if err != nil {
			return apperr.Internal(err)
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.run_create", EntityType: "payroll_run", EntityID: run.RunID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(run),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	return run, err
}

func (e *Engine) ExecuteRun(ctx context.Context, actor auth.Actor, runID uuid.UUID, meta RequestMeta) error {
	err := e.db.WithTx(ctx, func(tx pgx.Tx) error {
		var status string
		var start, end time.Time
		var workLocID *int64
		err := tx.QueryRow(ctx, `
			SELECT status, period_start, period_end, work_location_id FROM payroll_runs
			WHERE company_id = $1 AND run_id = $2 FOR UPDATE
		`, actor.CompanyID, runID).Scan(&status, &start, &end, &workLocID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRunNotFound
		}
		if err != nil {
			return apperr.Internal(err)
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, workLocID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this payroll run's location")
		}
		if status != "draft" && status != "failed" && status != "calculated" {
			return ErrInvalidState
		}

		// Clean previous draft calculation if re-running
		_, _ = tx.Exec(ctx, `UPDATE employee_fines SET is_processed = false, payroll_run_id = NULL WHERE payroll_run_id = $1`, runID)
		_, _ = tx.Exec(ctx, `UPDATE loan_emis SET status = 'pending', payroll_run_id = NULL, paid_at = NULL WHERE payroll_run_id = $1`, runID)
		_, _ = tx.Exec(ctx, `DELETE FROM payroll_items WHERE run_id = $1`, runID)
		_, _ = tx.Exec(ctx, `DELETE FROM payroll_employee_jobs WHERE run_id = $1`, runID)

		// Eligible = active employee (optionally scoped to run's work_location_id)
		// who has EITHER an explicit salary structure overlapping the period
		// OR a matching active salary template (designation > department > company).
		locFilter := ""
		qArgs := []any{actor.CompanyID, end, start}
		if workLocID != nil {
			locFilter = " AND e.work_location_id = $4"
			qArgs = append(qArgs, *workLocID)
		}
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT e.employee_id
			FROM hr_employees e
			WHERE e.company_id = $1 AND e.is_active = true`+locFilter+`
			  AND (
			      EXISTS (
			          SELECT 1 FROM employee_salary_structures ess
			          WHERE ess.company_id = e.company_id AND ess.employee_id = e.employee_id
			            AND ess.effective_from <= $2
			            AND (ess.effective_to IS NULL OR ess.effective_to >= $3)
			      )
			      OR EXISTS (
			          SELECT 1 FROM hr_salary_templates st
			          WHERE st.company_id = e.company_id AND st.is_active = true
			            AND (
			                (st.scope_type = 'designation' AND st.designation_id = e.designation_id) OR
			                (st.scope_type = 'department'  AND st.department_id  = e.department_id) OR
			                (st.scope_type = 'company')
			            )
			      )
			  )
		`, qArgs...)
		if err != nil {
			return apperr.Internal(err)
		}
		var empIDs []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err == nil {
				empIDs = append(empIDs, id)
			}
		}
		rows.Close()
		if len(empIDs) == 0 {
			return ErrNoEligibleEmployees
		}

		for _, eid := range empIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO payroll_employee_jobs (run_id, company_id, employee_id, status)
				VALUES ($1, $2, $3, 'pending')
			`, runID, actor.CompanyID, eid); err != nil {
				return apperr.Internal(err)
			}
		}

		_, err = tx.Exec(ctx, `
			UPDATE payroll_runs
			SET status = 'executing', total_employees = $2, processed_count = 0, failed_count = 0,
			    total_gross = 0, total_deduction = 0, total_net = 0, updated_at = now()
			WHERE run_id = $1
		`, runID, len(empIDs))
		if err != nil {
			return apperr.Internal(err)
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.run_execute", EntityType: "payroll_run", EntityID: runID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				After:     audit.JSONOf(map[string]int{"total_employees": len(empIDs)}),
				DeviceID:  actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err == nil && e.wakeupFn != nil {
		e.wakeupFn()
	}
	return err
}

// DeleteRun hard-deletes a draft/failed/calculated/cancelled run and releases
// any fines and loan EMIs it had reserved. Approved/paid runs are immutable.
func (e *Engine) DeleteRun(ctx context.Context, actor auth.Actor, runID uuid.UUID, meta RequestMeta) error {
	return e.db.WithTx(ctx, func(tx pgx.Tx) error {
		var status string
		var workLocID *int64
		err := tx.QueryRow(ctx, `
			SELECT status, work_location_id FROM payroll_runs WHERE company_id = $1 AND run_id = $2 FOR UPDATE
		`, actor.CompanyID, runID).Scan(&status, &workLocID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRunNotFound
		}
		if err != nil {
			return apperr.Internal(err)
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, workLocID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this payroll run's location")
		}
		if status == "approved" || status == "paid" {
			return apperr.Conflict("CANNOT_DELETE_FINALIZED_RUN", "cannot delete an approved or paid payroll run")
		}

		// Release fines and loan EMIs linked to this draft/calculated run.
		if _, err := tx.Exec(ctx, `UPDATE employee_fines SET is_processed = false, payroll_run_id = NULL WHERE payroll_run_id = $1`, runID); err != nil {
			return apperr.Internal(err)
		}
		if _, err := tx.Exec(ctx, `
			WITH reverted AS (
				UPDATE loan_emis SET status = 'pending', payroll_run_id = NULL, paid_at = NULL
				WHERE payroll_run_id = $1 AND status = 'paid'
				RETURNING loan_id
			)
			UPDATE employee_loans l
			SET paid_emis = GREATEST(0, l.paid_emis - r.cnt), status = 'active'
			FROM (SELECT loan_id, COUNT(*)::int AS cnt FROM reverted GROUP BY loan_id) r
			WHERE l.loan_id = r.loan_id
		`, runID); err != nil {
			return apperr.Internal(err)
		}

		if _, err := tx.Exec(ctx, `DELETE FROM payroll_runs WHERE company_id = $1 AND run_id = $2`, actor.CompanyID, runID); err != nil {
			return apperr.Internal(err)
		}

		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.run_delete", EntityType: "payroll_run", EntityID: runID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				Before:    audit.JSONOf(map[string]string{"status": status}),
				DeviceID:  actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}

func (e *Engine) ProcessEmployee(ctx context.Context, runID, empID uuid.UUID) error {
	var companyID int64
	var start, end time.Time
	err := e.db.ReadDBTX().QueryRow(ctx, `
		SELECT company_id, period_start, period_end FROM payroll_runs WHERE run_id = $1
	`, runID).Scan(&companyID, &start, &end)
	if err != nil {
		return err
	}

	sum, err := e.bridge.FinalizeAndSummarize(ctx, companyID, empID, start, end)
	if err != nil {
		return err
	}

	var (
		monthlyGross float64
		compRaw      []byte
		pf, esi, pt  bool
		tdsEnabled   bool
		monthlyTDS   float64
	)

	// Primary: explicit employee salary structure.
	err = e.db.ReadDBTX().QueryRow(ctx, `
		SELECT monthly_gross, components, pf_enabled, esi_enabled, pt_enabled, tds_enabled, monthly_tds
		FROM employee_salary_structures
		WHERE company_id = $1 AND employee_id = $2 AND effective_from <= $3
		ORDER BY effective_from DESC, created_at DESC LIMIT 1
	`, companyID, empID, end).Scan(&monthlyGross, &compRaw, &pf, &esi, &pt, &tdsEnabled, &monthlyTDS)

	// Fallback: hierarchical salary template (designation > department > company).
	if err != nil {
		var deptID, desigID *uuid.UUID
		if qErr := e.db.ReadDBTX().QueryRow(ctx, `
			SELECT department_id, designation_id FROM hr_employees
			WHERE company_id = $1 AND employee_id = $2
		`, companyID, empID).Scan(&deptID, &desigID); qErr != nil {
			return fmt.Errorf("no salary structure or template for employee %s: %w", empID, err)
		}
		err = e.db.ReadDBTX().QueryRow(ctx, `
			SELECT monthly_gross, components, pf_enabled, esi_enabled, pt_enabled
			FROM hr_salary_templates
			WHERE company_id = $1 AND is_active = true
			  AND (
			      (scope_type = 'designation' AND designation_id = $2) OR
			      (scope_type = 'department'  AND department_id  = $3) OR
			      (scope_type = 'company')
			  )
			ORDER BY
			    CASE scope_type
			        WHEN 'designation' THEN 1
			        WHEN 'department'  THEN 2
			        WHEN 'company'     THEN 3
			        ELSE 4
			    END
			LIMIT 1
		`, companyID, desigID, deptID).Scan(&monthlyGross, &compRaw, &pf, &esi, &pt)
		if err != nil {
			return fmt.Errorf("no salary structure or template for employee %s: %w", empID, err)
		}
	}

	var baseComps []SalaryComponent
	_ = json.Unmarshal(compRaw, &baseComps)

	scale := 1.0
	if sum.TotalDays > 0 {
		scale = sum.PayableDays / sum.TotalDays
	}

	var lines []LedgerLine
	var gross, basicEarned float64
	for _, c := range baseComps {
		amt := math.Round(c.Amount * scale)
		lines = append(lines, LedgerLine{Code: c.Code, Type: "earning", Amount: amt})
		gross += amt
		if c.Code == "BASIC" {
			basicEarned += amt
		}
	}

	dailyRate := 0.0
	if sum.TotalDays > 0 {
		dailyRate = monthlyGross / sum.TotalDays
	}
	hourlyRate := dailyRate / 8.0

	ruleRows, _ := e.db.ReadDBTX().Query(ctx, `
		SELECT rule_type, component_code, calculation_type, based_on, threshold_mins, value
		FROM payroll_attendance_rules WHERE company_id = $1 AND is_active = true
	`, companyID)
	if ruleRows != nil {
		for ruleRows.Next() {
			var rType, code, calcType, basedOn string
			var thresh int
			var val float64
			if err := ruleRows.Scan(&rType, &code, &calcType, &basedOn, &thresh, &val); err != nil {
				continue
			}
			base := hourlyRate
			if basedOn == "daily" {
				base = dailyRate
			}
			switch rType {
			case "overtime":
				if sum.TotalOvertimeMinutes > thresh {
					hrs := float64(sum.TotalOvertimeMinutes) / 60.0
					amt := math.Round(calcRuleAmt(calcType, base, val) * hrs)
					if amt > 0 {
						lines = append(lines, LedgerLine{Code: code, Type: "earning", Amount: amt})
						gross += amt
					}
				}
			case "late":
				if sum.TotalLateMinutes >= thresh && thresh > 0 {
					amt := math.Round(calcRuleAmt(calcType, base, val))
					if amt > 0 {
						lines = append(lines, LedgerLine{Code: code, Type: "deduction", Amount: amt})
					}
				}
			}
		}
		ruleRows.Close()
	}

	return e.db.WithTx(ctx, func(tx pgx.Tx) error {
		fRows, err := tx.Query(ctx, `
			SELECT fine_id, amount, component_code FROM employee_fines
			WHERE company_id = $1 AND employee_id = $2 AND is_processed = false
			  AND fine_date BETWEEN $3 AND $4 FOR UPDATE
		`, companyID, empID, start, end)
		if err == nil {
			var fineIDs []uuid.UUID
			for fRows.Next() {
				var fid uuid.UUID
				var amt float64
				var code string
				if fRows.Scan(&fid, &amt, &code) == nil {
					lines = append(lines, LedgerLine{Code: code, Type: "deduction", Amount: amt})
					fineIDs = append(fineIDs, fid)
				}
			}
			fRows.Close()
			if len(fineIDs) > 0 {
				_, _ = tx.Exec(ctx, `UPDATE employee_fines SET is_processed = true, payroll_run_id = $2 WHERE fine_id = ANY($1)`, fineIDs, runID)
			}
		}

		eRows, err := tx.Query(ctx, `
			SELECT le.emi_id, le.loan_id, le.amount, l.component_code
			FROM loan_emis le JOIN employee_loans l ON l.loan_id = le.loan_id
			WHERE le.company_id = $1 AND le.employee_id = $2 AND le.status = 'pending'
			  AND le.due_date BETWEEN $3 AND $4 FOR UPDATE
		`, companyID, empID, start, end)
		if err == nil {
			type emiHit struct{ eid, lid uuid.UUID }
			var hits []emiHit
			for eRows.Next() {
				var eid, lid uuid.UUID
				var amt float64
				var code string
				if eRows.Scan(&eid, &lid, &amt, &code) == nil {
					lines = append(lines, LedgerLine{Code: code, Type: "deduction", Amount: amt})
					hits = append(hits, emiHit{eid, lid})
				}
			}
			eRows.Close()
			for _, h := range hits {
				_, _ = tx.Exec(ctx, `UPDATE loan_emis SET status = 'paid', payroll_run_id = $2, paid_at = now() WHERE emi_id = $1`, h.eid, runID)
				_, _ = tx.Exec(ctx, `UPDATE employee_loans SET paid_emis = paid_emis + 1, status = CASE WHEN paid_emis + 1 >= total_emis THEN 'closed' ELSE 'active' END WHERE loan_id = $1`, h.lid)
			}
		}

		lines = append(lines, ComputeStatutoryIndia(gross, basicEarned, pf, esi, pt, tdsEnabled, monthlyTDS)...)

		var totalGross, totalDed float64
		for _, l := range lines {
			switch l.Type {
			case "earning":
				totalGross += l.Amount
			case "deduction":
				totalDed += l.Amount
			}
		}
		net := math.Max(0, totalGross-totalDed)

		var itemID uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO payroll_items (run_id, company_id, employee_id, total_days, payable_days, unpaid_days, gross_amount, deductions, net_amount)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING item_id
		`, runID, companyID, empID, sum.TotalDays, sum.PayableDays, math.Max(0, sum.TotalDays-sum.PayableDays), totalGross, totalDed, net).Scan(&itemID)
		if err != nil {
			return err
		}

		for _, l := range lines {
			if _, err := tx.Exec(ctx, `
				INSERT INTO payroll_ledger (item_id, company_id, component_code, component_type, amount)
				VALUES ($1,$2,$3,$4,$5)
			`, itemID, companyID, l.Code, l.Type, l.Amount); err != nil {
				return err
			}
		}

		_, err = tx.Exec(ctx, `
			UPDATE payroll_runs SET
				processed_count = processed_count + 1,
				total_gross = total_gross + $2,
				total_deduction = total_deduction + $3,
				total_net = total_net + $4,
				updated_at = now()
			WHERE run_id = $1
		`, runID, totalGross, totalDed, net)
		return err
	})
}

func (e *Engine) NotifyRunCalculated(ctx context.Context, runID uuid.UUID) {
	if e.notif == nil {
		return
	}
	var companyID int64
	var createdBy *uuid.UUID
	var status string
	var processed, failed int
	var totalNet float64
	var ps, pe time.Time
	err := e.db.ReadDBTX().QueryRow(ctx, `
		SELECT company_id, created_by, status, processed_count, failed_count, total_net, period_start, period_end
		FROM payroll_runs WHERE run_id = $1
	`, runID).Scan(&companyID, &createdBy, &status, &processed, &failed, &totalNet, &ps, &pe)
	if err != nil || createdBy == nil {
		return
	}
	_ = e.db.WithTx(ctx, func(tx pgx.Tx) error {
		return e.notif.NotifyUserInTx(
			ctx, tx, companyID, *createdBy,
			notifications.TypePayrollCompleted,
			fmt.Sprintf("Payroll calculation %s", status),
			fmt.Sprintf("Period %s to %s: %d processed, %d failed. Total Net: INR %.2f.",
				ps.Format("2006-01-02"), pe.Format("2006-01-02"), processed, failed, totalNet),
			map[string]any{"run_id": runID, "status": status, "total_net": totalNet},
		)
	})
}

func (e *Engine) ApproveRun(ctx context.Context, actor auth.Actor, runID uuid.UUID, meta RequestMeta) error {
	return e.db.WithTx(ctx, func(tx pgx.Tx) error {
		var status string
		var failed int
		var start, end time.Time
		var workLocID *int64
		err := tx.QueryRow(ctx, `
			SELECT status, failed_count, period_start, period_end, work_location_id
			FROM payroll_runs WHERE company_id = $1 AND run_id = $2 FOR UPDATE
		`, actor.CompanyID, runID).Scan(&status, &failed, &start, &end, &workLocID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRunNotFound
		}
		if err != nil {
			return apperr.Internal(err)
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, workLocID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this payroll run's location")
		}
		if status != "calculated" {
			return ErrInvalidState
		}
		if failed > 0 {
			return ErrRunHasFailedJobs
		}

		if workLocID != nil {
			if err := e.bridge.LockLocationPeriodInTx(ctx, tx, actor.CompanyID, *workLocID, start, end); err != nil {
				return apperr.Internal(err)
			}
		} else {
			if err := e.bridge.LockCompanyPeriodInTx(ctx, tx, actor.CompanyID, start, end); err != nil {
				return apperr.Internal(err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO payroll_period_locks (company_id, period_start, period_end, run_id, locked_by)
				VALUES ($1,$2,$3,$4,$5)
			`, actor.CompanyID, start, end, runID, actor.UserID); err != nil {
				return apperr.Internal(err)
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE payroll_runs SET status = 'approved', approved_by = $2, approved_at = now(), updated_at = now()
			WHERE run_id = $1
		`, runID, actor.UserID); err != nil {
			return apperr.Internal(err)
		}

		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.run_approve", EntityType: "payroll_run", EntityID: runID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}

func (e *Engine) MarkPaid(ctx context.Context, actor auth.Actor, runID uuid.UUID, meta RequestMeta) error {
	return e.db.WithTx(ctx, func(tx pgx.Tx) error {
		var status string
		var workLocID *int64
		err := tx.QueryRow(ctx, `
			SELECT status, work_location_id FROM payroll_runs
			WHERE company_id = $1 AND run_id = $2 FOR UPDATE
		`, actor.CompanyID, runID).Scan(&status, &workLocID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRunNotFound
		}
		if err != nil {
			return apperr.Internal(err)
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, workLocID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this payroll run's location")
		}
		if status != "approved" {
			return ErrInvalidState
		}

		if _, err := tx.Exec(ctx, `
			UPDATE payroll_runs SET status = 'paid', paid_at = now(), updated_at = now()
			WHERE company_id = $1 AND run_id = $2
		`, actor.CompanyID, runID); err != nil {
			return apperr.Internal(err)
		}

		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.run_paid", EntityType: "payroll_run", EntityID: runID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		if e.notif != nil {
			rows, err := tx.Query(ctx, `
				SELECT e.user_id, pi.net_amount
				FROM payroll_items pi
				JOIN hr_employees e ON e.employee_id = pi.employee_id
				WHERE pi.run_id = $1 AND e.user_id IS NOT NULL
			`, runID)
			if err == nil {
				type rec struct {
					uid uuid.UUID
					net float64
				}
				var list []rec
				for rows.Next() {
					var r rec
					if rows.Scan(&r.uid, &r.net) == nil {
						list = append(list, r)
					}
				}
				rows.Close()
				for _, r := range list {
					_ = e.notif.NotifyUserInTx(
						ctx, tx, actor.CompanyID, r.uid,
						notifications.TypePayrollPaid,
						"Salary paid & payslip ready",
						fmt.Sprintf("Your payslip (Net: INR %.2f) is now available.", r.net),
						map[string]any{"run_id": runID, "net_amount": r.net},
					)
				}
			}
		}
		return nil
	})
}

func (e *Engine) CancelRun(ctx context.Context, actor auth.Actor, runID uuid.UUID, meta RequestMeta) error {
	return e.db.WithTx(ctx, func(tx pgx.Tx) error {
		var status string
		var workLocID *int64
		err := tx.QueryRow(ctx, `SELECT status, work_location_id FROM payroll_runs WHERE company_id = $1 AND run_id = $2 FOR UPDATE`, actor.CompanyID, runID).Scan(&status, &workLocID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRunNotFound
		}
		if err != nil {
			return apperr.Internal(err)
		}
		if can, err := auth.CanAccessLocation(ctx, tx, actor, workLocID); err != nil {
			return apperr.Internal(err)
		} else if !can {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this payroll run's location")
		}
		if status != "draft" && status != "calculated" && status != "failed" {
			return ErrInvalidState
		}
		_, _ = tx.Exec(ctx, `UPDATE employee_fines SET is_processed = false, payroll_run_id = NULL WHERE payroll_run_id = $1`, runID)
		_, _ = tx.Exec(ctx, `UPDATE loan_emis SET status = 'pending', payroll_run_id = NULL, paid_at = NULL WHERE payroll_run_id = $1`, runID)
		_, _ = tx.Exec(ctx, `UPDATE payroll_employee_jobs SET status = 'cancelled', updated_at = now() WHERE run_id = $1 AND status = 'pending'`, runID)
		_, err = tx.Exec(ctx, `UPDATE payroll_runs SET status = 'cancelled', updated_at = now() WHERE run_id = $1`, runID)
		if err != nil {
			return apperr.Internal(err)
		}
		if e.audit != nil {
			_ = e.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payroll.run_cancel", EntityType: "payroll_run", EntityID: runID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}

func (e *Engine) CanAccessEmployeePayslip(ctx context.Context, actor auth.Actor, empID uuid.UUID) (bool, error) {
	own, err := e.repo.GetEmployeeIDByUserID(ctx, e.db.ReadDBTX(), actor.CompanyID, actor.UserID)
	if err != nil {
		return false, apperr.Internal(err)
	}
	if own != nil && *own == empID {
		return true, nil
	}
	if actor.Mask.HasAny(auth.PermPayrollRun | auth.PermPayrollApprove | auth.PermPayrollPay | auth.PermHREmployeeView) {
		locID, err := e.repo.GetEmployeeLocationID(ctx, e.db.ReadDBTX(), actor.CompanyID, empID)
		if err != nil {
			return false, err
		}
		return auth.CanAccessLocation(ctx, e.db.ReadDBTX(), actor, locID)
	}
	return false, nil
}

func calcRuleAmt(calcType string, base, val float64) float64 {
	switch calcType {
	case "multiplier":
		return base * val
	case "percentage":
		return base * (val / 100.0)
	default:
		return val
	}
}