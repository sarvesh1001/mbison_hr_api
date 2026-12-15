package employees

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/crypto"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/notifications"
	"github.com/bhavikachhabra/mbison-hr-api/internal/phone"
)

type Service struct {
	db             *db.Client
	repo           *Repository
	crypto         *crypto.Manager
	audit          *audit.Service
	notif          *notifications.Service
	authBaseURL    string
	internalSecret string
	httpClient     *http.Client
	importWakeup   func() // set by Factory via SetImportWakeup(worker.Wakeup)
}

func NewService(
	dbClient *db.Client,
	cm *crypto.Manager,
	auditSvc *audit.Service,
	notifSvc *notifications.Service,
	authBaseURL, internalSecret string,
) *Service {
	return &Service{
		db:             dbClient,
		repo:           NewRepository(),
		crypto:         cm,
		audit:          auditSvc,
		notif:          notifSvc,
		authBaseURL:    strings.TrimRight(authBaseURL, "/"),
		internalSecret: internalSecret,
		httpClient:     &http.Client{Timeout: 4 * time.Second},
	}
}

func (s *Service) List(ctx context.Context, actor auth.Actor, f ListFilter) ([]Employee, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []Employee{}, nil
	}
	items, err := s.repo.List(ctx, s.db.ReadDBTX(), actor.CompanyID, f, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) GetByID(ctx context.Context, actor auth.Actor, employeeID uuid.UUID) (*Employee, error) {
	emp, err := s.repo.GetByID(ctx, s.db.ReadDBTX(), actor.CompanyID, employeeID)
	if err != nil {
		return nil, err
	}
	if ok, err := auth.CanAccessLocation(ctx, s.db.ReadDBTX(), actor, emp.WorkLocationID); err != nil {
		return nil, apperr.Internal(err)
	} else if !ok {
		return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
	}
	return emp, nil
}

func (s *Service) Create(ctx context.Context, actor auth.Actor, in CreateEmployeeInput, meta RequestMeta) (*Employee, error) {
	in.EmployeeCode = strings.TrimSpace(in.EmployeeCode)
	in.FullName = strings.TrimSpace(in.FullName)
	in.BiometricCode = trimOptStr(in.BiometricCode)
	in.Email = trimOptStr(in.Email)
	if in.EmployeeCode == "" || in.FullName == "" {
		return nil, ErrInvalidInput
	}
	if in.HireDate == "" {
		in.HireDate = time.Now().UTC().Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", in.HireDate); err != nil {
		return nil, ErrInvalidHireDate
	}

	// Resolve friendly CSV columns to typed IDs when the ID was not supplied.
	if in.WorkLocationID == nil && strings.TrimSpace(in.WorkLocation) != "" {
		locID, err := s.repo.ResolveLocationID(ctx, s.db.ReadDBTX(), actor.CompanyID, strings.TrimSpace(in.WorkLocation))
		if err != nil {
			return nil, err
		}
		in.WorkLocationID = locID
	}
	if ok, err := auth.CanAccessLocation(ctx, s.db.ReadDBTX(), actor, in.WorkLocationID); err != nil {
		return nil, apperr.Internal(err)
	} else if !ok {
		return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this work location")
	}

	if in.DepartmentID == nil && strings.TrimSpace(in.Department) != "" {
		deptID, err := s.repo.ResolveOrgUnitID(ctx, s.db.ReadDBTX(), actor.CompanyID, "department", strings.TrimSpace(in.Department))
		if err != nil {
			return nil, err
		}
		in.DepartmentID = deptID
	}
	if in.DesignationID == nil && strings.TrimSpace(in.Designation) != "" {
		desigID, err := s.repo.ResolveOrgUnitID(ctx, s.db.ReadDBTX(), actor.CompanyID, "designation", strings.TrimSpace(in.Designation))
		if err != nil {
			return nil, err
		}
		in.DesignationID = desigID
	}

	ep, normPhone, err := s.encryptPhone(in.Phone)
	if err != nil {
		return nil, err
	}
	in.Phone = normPhone

	var userID *uuid.UUID
	if in.CreateLogin {
		if in.Phone == "" {
			return nil, ErrPhoneRequired
		}
		uid, err := s.ensureAuthUser(ctx, actor.CompanyID, in.FullName, in.Phone, in.LoginPass)
		if err != nil {
			return nil, err
		}
		userID = &uid
	}

	var emp *Employee
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := s.validateRefs(ctx, tx, actor.CompanyID, in.WorkLocationID, in.DepartmentID, in.DesignationID, in.ReportsTo, uuid.Nil); err != nil {
			return err
		}

		emp, err = s.repo.InsertInTx(ctx, tx, actor.CompanyID, userID, in, ep)
		if err != nil {
			return err
		}

		if userID != nil {
			roleName := strings.TrimSpace(in.HRRoleName)
			if roleName == "" {
				roleName = "employee"
			}
			if err := s.repo.UpsertHRUserInTx(ctx, tx, actor.CompanyID, *userID, roleName, in.WorkLocationID); err != nil {
				return err
			}
			if s.notif != nil {
				_ = s.notif.NotifyUserInTx(
					ctx, tx, actor.CompanyID, *userID,
					notifications.TypeSystemAlert,
					"Welcome to Mbison HR",
					fmt.Sprintf("Your employee profile (%s) is ready.", emp.EmployeeCode),
					map[string]any{"employee_id": emp.EmployeeID, "employee_code": emp.EmployeeCode},
				)
			}
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.employee.create",
				EntityType: "hr_employee",
				EntityID:   emp.EmployeeID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After:      audit.JSONOf(emp),
				DeviceID:   actor.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return emp, nil
}

func (s *Service) Update(ctx context.Context, actor auth.Actor, employeeID uuid.UUID, req UpdateEmployeeRequest, meta RequestMeta) (*Employee, error) {
	var (
		ep        *encryptedPhone
		normPhone string
		newUserID *uuid.UUID
	)
	if req.Phone != nil {
		trimmed := strings.TrimSpace(*req.Phone)
		if trimmed == "" {
			// Clear stored phone
			ep = &encryptedPhone{}
		} else {
			enc, norm, err := s.encryptPhone(trimmed)
			if err != nil {
				return nil, err
			}
			ep = &enc
			normPhone = norm
		}
	}

	// Pre-check before provisioning auth login if CreateLogin requested
	if req.CreateLogin {
		if normPhone == "" {
			return nil, ErrPhoneRequired
		}
		existing, err := s.repo.GetByID(ctx, s.db.ReadDBTX(), actor.CompanyID, employeeID)
		if err != nil {
			return nil, err
		}
		if ok, err := auth.CanAccessLocation(ctx, s.db.ReadDBTX(), actor, existing.WorkLocationID); err != nil {
			return nil, apperr.Internal(err)
		} else if !ok {
			return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}
		if existing.UserID == nil {
			nameForAuth := existing.FullName
			if req.FullName != nil && strings.TrimSpace(*req.FullName) != "" {
				nameForAuth = strings.TrimSpace(*req.FullName)
			}
			uid, err := s.ensureAuthUser(ctx, actor.CompanyID, nameForAuth, normPhone, req.LoginPass)
			if err != nil {
				return nil, err
			}
			newUserID = &uid
		}
	}

	var updated *Employee
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetByID(ctx, tx, actor.CompanyID, employeeID)
		if err != nil {
			return err
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, before.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}

		next := *before
		if req.EmployeeCode != nil {
			c := strings.TrimSpace(*req.EmployeeCode)
			if c == "" {
				return ErrInvalidInput
			}
			next.EmployeeCode = c
		}
		if req.BiometricCode != nil {
			next.BiometricCode = trimOptStr(req.BiometricCode)
		}
		if req.FullName != nil {
			n := strings.TrimSpace(*req.FullName)
			if n == "" {
				return ErrInvalidInput
			}
			next.FullName = n
		}
		if req.Email != nil {
			next.Email = trimOptStr(req.Email)
		}
		if req.ClearDepartment {
			next.DepartmentID = nil
		} else if req.DepartmentID != nil {
			next.DepartmentID = req.DepartmentID
		}
		if req.ClearDesignation {
			next.DesignationID = nil
		} else if req.DesignationID != nil {
			next.DesignationID = req.DesignationID
		}
		if req.ClearLocation {
			next.WorkLocationID = nil
		} else if req.WorkLocationID != nil {
			next.WorkLocationID = req.WorkLocationID
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, next.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to target work location")
		}

		if req.ClearReportsTo {
			next.ReportsTo = nil
		} else if req.ReportsTo != nil {
			next.ReportsTo = req.ReportsTo
		}
		if req.HireDate != nil {
			hd := strings.TrimSpace(*req.HireDate)
			if _, err := time.Parse("2006-01-02", hd); err != nil {
				return ErrInvalidHireDate
			}
			next.HireDate = hd
		}
		if req.EmploymentStatus != nil {
			st := strings.TrimSpace(*req.EmploymentStatus)
			if !isValidStatus(st) {
				return ErrInvalidStatus
			}
			next.EmploymentStatus = st
			if st == StatusExited {
				next.IsActive = false
			}
		}
		if req.IsActive != nil {
			next.IsActive = *req.IsActive
		}
		if newUserID != nil && next.UserID == nil {
			next.UserID = newUserID
		}

		if err := s.validateRefs(ctx, tx, actor.CompanyID, next.WorkLocationID, next.DepartmentID, next.DesignationID, next.ReportsTo, employeeID); err != nil {
			return err
		}

		updated, err = s.repo.UpdateInTx(ctx, tx, next, ep)
		if err != nil {
			return err
		}

		if next.UserID != nil && (newUserID != nil || req.HRRoleName != "") {
			roleName := strings.TrimSpace(req.HRRoleName)
			if roleName == "" {
				roleName = "employee"
			}
			if err := s.repo.UpsertHRUserInTx(ctx, tx, actor.CompanyID, *next.UserID, roleName, next.WorkLocationID); err != nil {
				return err
			}
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.employee.update",
				EntityType: "hr_employee",
				EntityID:   updated.EmployeeID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				Before:     audit.JSONOf(before),
				After:      audit.JSONOf(updated),
				DeviceID:   actor.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Service) Exit(ctx context.Context, actor auth.Actor, employeeID uuid.UUID, req ExitEmployeeRequest, meta RequestMeta) (*Employee, error) {
	exitDate := strings.TrimSpace(req.ExitDate)
	if exitDate == "" {
		exitDate = time.Now().UTC().Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", exitDate); err != nil {
		return nil, ErrInvalidExitDate
	}

	var exited *Employee
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetByID(ctx, tx, actor.CompanyID, employeeID)
		if err != nil {
			return err
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, before.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}
		if before.EmploymentStatus == StatusExited && !before.IsActive {
			return ErrAlreadyExited
		}

		exited, err = s.repo.ExitInTx(ctx, tx, actor.CompanyID, employeeID, exitDate)
		if err != nil {
			return apperr.Internal(err)
		}

		if before.UserID != nil {
			if err := s.repo.DeactivateHRUserInTx(ctx, tx, actor.CompanyID, *before.UserID); err != nil {
				return apperr.Internal(err)
			}
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.employee.exit",
				EntityType: "hr_employee",
				EntityID:   exited.EmployeeID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				Before:     audit.JSONOf(before),
				After:      audit.JSONOf(map[string]any{"employee": exited, "reason": strings.TrimSpace(req.Reason)}),
				DeviceID:   actor.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return exited, nil
}

func (s *Service) BulkCreate(ctx context.Context, actor auth.Actor, rows []CreateEmployeeInput, meta RequestMeta) (int, []string) {
	created := 0
	var errs []string
	for i, row := range rows {
		if _, err := s.Create(ctx, actor, row, meta); err != nil {
			errs = append(errs, fmt.Sprintf("row %d (%s): %s", i+1, row.EmployeeCode, apperr.MessageOf(err)))
			continue
		}
		created++
	}
	return created, errs
}

func (s *Service) encryptPhone(raw string) (encryptedPhone, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return encryptedPhone{}, "", nil
	}
	norm, ok := phone.NormalizeIndiaMobile(trimmed)
	if !ok {
		return encryptedPhone{}, "", ErrInvalidPhone
	}
	h := s.crypto.Hash([]byte(norm))
	sealed, err := s.crypto.Encrypt([]byte(norm), "phone")
	if err != nil {
		return encryptedPhone{}, "", apperr.Internal(err)
	}
	return encryptedPhone{
		Hash:  &h,
		Enc:   sealed.Ciphertext,
		DEK:   &sealed.WrappedDEK,
		KeyID: &sealed.KeyID,
	}, norm, nil
}

func (s *Service) validateRefs(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	locID *int64,
	deptID, desigID, reportsTo *uuid.UUID,
	selfID uuid.UUID,
) error {
	if locID != nil {
		ok, err := s.repo.ValidateLocationInCompany(ctx, tx, companyID, *locID)
		if err != nil {
			return apperr.Internal(err)
		}
		if !ok {
			return ErrInvalidLocation
		}
	}
	if deptID != nil {
		ok, err := s.repo.ValidateOrgUnitInCompany(ctx, tx, companyID, *deptID)
		if err != nil {
			return apperr.Internal(err)
		}
		if !ok {
			return ErrInvalidOrgUnit
		}
	}
	if desigID != nil {
		ok, err := s.repo.ValidateOrgUnitInCompany(ctx, tx, companyID, *desigID)
		if err != nil {
			return apperr.Internal(err)
		}
		if !ok {
			return ErrInvalidOrgUnit
		}
	}
	if reportsTo != nil {
		if selfID != uuid.Nil && *reportsTo == selfID {
			return ErrInvalidManager
		}
		ok, err := s.repo.ValidateEmployeeInCompany(ctx, tx, companyID, *reportsTo)
		if err != nil {
			return apperr.Internal(err)
		}
		if !ok {
			return ErrInvalidManager
		}
	}
	return nil
}

func (s *Service) ensureAuthUser(ctx context.Context, companyID int64, fullName, phoneNum, pass string) (uuid.UUID, error) {
	if s.authBaseURL == "" || s.internalSecret == "" {
		return uuid.Nil, apperr.Internal(fmt.Errorf("auth internal service not configured"))
	}
	var passPtr *string
	if pass != "" {
		passPtr = &pass
	}
	payload, _ := json.Marshal(map[string]any{
		"company_id": companyID,
		"full_name":  fullName,
		"phone":      phoneNum,
		"password":   passPtr,
		"is_owner":   false,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.authBaseURL+"/api/v1/internal/identity/users", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", s.internalSecret)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return uuid.Nil, apperr.Internal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Success bool `json:"success"`
		Data    struct {
			UserID uuid.UUID `json:"user_id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Success {
		return uuid.Nil, apperr.Conflict("AUTH_USER_PROVISION_FAILED", "could not provision login in mbison-auth")
	}
	return out.Data.UserID, nil
}

// ============================================================
// CSV bulk-import parsing
// ============================================================

// ParseBulkCSV parses either:
//   - a headered CSV (any column order, recognized by human-readable names), or
//   - a headerless positional CSV up to all 12 columns.
//
// Handled columns (position when headerless → header name):
//
//	0 employee_code   1 biometric_code  2 full_name      3 phone
//	4 email           5 work_location   6 department     7 designation
//	8 hire_date       9 create_login   10 login_password 11 hr_role_name
func ParseBulkCSV(csvText string) ([]CreateEmployeeInput, error) {
	cleaned := strings.TrimPrefix(csvText, "\ufeff")
	r := csv.NewReader(strings.NewReader(cleaned))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true

	var records [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, apperr.Validation("INVALID_CSV", fmt.Sprintf("CSV parse error: %v", err))
		}
		// Skip completely empty rows
		nonEmpty := false
		for _, c := range rec {
			if strings.TrimSpace(c) != "" {
				nonEmpty = true
				break
			}
		}
		if nonEmpty {
			records = append(records, rec)
		}
	}
	if len(records) == 0 {
		return nil, apperr.Validation("EMPTY_CSV", "no CSV rows found")
	}

	colIdx := map[string]int{}
	startRow := 0
	if isHeaderRow(records[0]) {
		for i, col := range records[0] {
			key := normalizeCSVHeader(col)
			if key != "" {
				colIdx[key] = i
			}
		}
		startRow = 1
	}

	out := make([]CreateEmployeeInput, 0, len(records)-startRow)
	for _, rec := range records[startRow:] {
		get := func(pos int, keys ...string) string {
			if len(colIdx) > 0 {
				for _, k := range keys {
					if idx, ok := colIdx[k]; ok && idx < len(rec) {
						return strings.TrimSpace(rec[idx])
					}
				}
				return ""
			}
			if pos < len(rec) {
				return strings.TrimSpace(rec[pos])
			}
			return ""
		}

		bio := get(1, "biometric_code", "biometric_id", "bio_id", "enroll_id")
		email := get(4, "email")
		createLoginStr := strings.ToLower(get(9, "create_login", "login"))
		createLogin := createLoginStr == "true" || createLoginStr == "1" || createLoginStr == "yes"

		row := CreateEmployeeInput{
			EmployeeCode:  get(0, "employee_code", "code", "emp_code"),
			BiometricCode: trimOptStr(&bio),
			FullName:      get(2, "full_name", "name"),
			Phone:         get(3, "phone", "mobile"),
			Email:         trimOptStr(&email),
			WorkLocation:  get(5, "work_location", "work_location_id", "location", "site"),
			Department:    get(6, "department", "department_id", "dept"),
			Designation:   get(7, "designation", "designation_id", "desig"),
			HireDate:      get(8, "hire_date", "joining_date"),
			CreateLogin:   createLogin,
			LoginPass:     get(10, "login_password", "password"),
			HRRoleName:    get(11, "hr_role_name", "hr_role", "role"),
		}
		out = append(out, row)
	}
	return out, nil
}

func isHeaderRow(rec []string) bool {
	for _, col := range rec {
		switch normalizeCSVHeader(col) {
		case "employee_code", "emp_code", "full_name", "biometric_code", "biometric_id":
			return true
		}
	}
	return false
}

func normalizeCSVHeader(col string) string {
	s := strings.ToLower(strings.TrimSpace(col))
	s = strings.ReplaceAll(s, " ", "_")
	return s
}

func isValidStatus(s string) bool {
	switch s {
	case StatusActive, StatusOnNotice, StatusSuspended, StatusExited:
		return true
	}
	return false
}

func trimOptStr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func (s *Service) SetImportWakeup(fn func()) {
	s.importWakeup = fn
}

func (s *Service) EnqueueBulkImport(ctx context.Context, actor auth.Actor, rows []CreateEmployeeInput, meta RequestMeta) (*BulkEnqueueResponse, error) {
	if len(rows) == 0 || len(rows) > 5000 {
		return nil, ErrInvalidBulkSize
	}

	allowedLocs, allLocs, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !allLocs {
		if len(allowedLocs) == 0 {
			return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no accessible work locations")
		}
		locs, _, _, err := s.repo.LoadLookupMaps(ctx, s.db.ReadDBTX(), actor.CompanyID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		for _, row := range rows {
			var locID int64
			if row.WorkLocationID != nil {
				locID = *row.WorkLocationID
			} else if key := strings.ToLower(strings.TrimSpace(row.WorkLocation)); key != "" {
				id, ok := locs[key]
				if !ok {
					return nil, ErrInvalidLocation
				}
				locID = id
			} else {
				return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "work_location is required for location-scoped imports")
			}
			if !slices.Contains(allowedLocs, locID) {
				return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to one or more target work locations")
			}
		}
	}

	var job *ImportJob
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		job, err = s.repo.InsertImportJobInTx(ctx, tx, actor, rows, meta)
		return err
	})
	if err != nil {
		return nil, apperr.Internal(err)
	}

	if s.importWakeup != nil {
		s.importWakeup()
	}
	return &BulkEnqueueResponse{
		Job:         job,
		PollAfterMs: 1000,
	}, nil
}

func (s *Service) GetImportJob(ctx context.Context, companyID int64, jobID uuid.UUID) (*ImportJob, error) {
	return s.repo.GetImportJob(ctx, s.db.ReadDBTX(), companyID, jobID)
}

func (s *Service) ListImportJobs(ctx context.Context, companyID int64, limit int) ([]*ImportJob, error) {
	items, err := s.repo.ListImportJobs(ctx, s.db.ReadDBTX(), companyID, limit)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) ProcessClaimedImportJob(ctx context.Context, job *ClaimedImportJob) {
	actor := auth.Actor{
		CompanyID: job.CompanyID,
		UserID:    job.RequestedBy,
		DeviceID:  job.DeviceID,
	}
	meta := RequestMeta{
		IPAddress: job.IPAddress,
		UserAgent: job.UserAgent,
	}

	active, err := s.repo.IsHRUserActive(ctx, s.db.DBTX(), job.CompanyID, job.RequestedBy)
	if err != nil || !active {
		_, _ = s.repo.FinalizeImportJob(ctx, s.db.DBTX(), job.JobID, ImportJobFailed, 0, len(job.Rows), []ImportJobError{
			{Row: 0, Error: "requesting HR user is no longer active"},
		})
		return
	}

	locs, depts, desigs, err := s.repo.LoadLookupMaps(ctx, s.db.ReadDBTX(), job.CompanyID)
	if err != nil {
		_, _ = s.repo.FinalizeImportJob(ctx, s.db.DBTX(), job.JobID, ImportJobFailed, 0, len(job.Rows), []ImportJobError{
			{Row: 0, Error: "failed to load company locations/org units"},
		})
		return
	}

	created := 0
	var errs []ImportJobError

	for i, row := range job.Rows {
		if i > 0 && i%15 == 0 {
			s.repo.UpdateImportJobProgress(ctx, s.db.DBTX(), job.JobID, created, len(errs))
		}

		// Pre-resolve location/department/designation from cached maps
		if row.WorkLocationID == nil && strings.TrimSpace(row.WorkLocation) != "" {
			id, ok := locs[strings.ToLower(strings.TrimSpace(row.WorkLocation))]
			if !ok {
				errs = append(errs, ImportJobError{Row: i + 1, EmployeeCode: row.EmployeeCode, Error: ErrInvalidLocation.Message})
				continue
			}
			row.WorkLocationID = &id
		}
		if row.DepartmentID == nil && strings.TrimSpace(row.Department) != "" {
			id, ok := depts[strings.ToLower(strings.TrimSpace(row.Department))]
			if !ok {
				errs = append(errs, ImportJobError{Row: i + 1, EmployeeCode: row.EmployeeCode, Error: ErrInvalidOrgUnit.Message})
				continue
			}
			row.DepartmentID = &id
		}
		if row.DesignationID == nil && strings.TrimSpace(row.Designation) != "" {
			id, ok := desigs[strings.ToLower(strings.TrimSpace(row.Designation))]
			if !ok {
				errs = append(errs, ImportJobError{Row: i + 1, EmployeeCode: row.EmployeeCode, Error: ErrInvalidOrgUnit.Message})
				continue
			}
			row.DesignationID = &id
		}

		if _, err := s.Create(ctx, actor, row, meta); err != nil {
			errs = append(errs, ImportJobError{
				Row:          i + 1,
				EmployeeCode: row.EmployeeCode,
				Error:        apperr.MessageOf(err),
			})
			continue
		}
		created++
	}

	status := ImportJobCompleted
	if len(errs) > 0 {
		if created == 0 {
			status = ImportJobFailed
		} else {
			status = ImportJobPartial
		}
	}

	finalJob, finErr := s.repo.FinalizeImportJob(ctx, s.db.DBTX(), job.JobID, status, created, len(errs), errs)
	if finErr != nil {
		return
	}

	if s.notif != nil {
		_ = s.db.WithTx(ctx, func(tx pgx.Tx) error {
			title := fmt.Sprintf("Employee import %s", finalJob.Status)
			body := fmt.Sprintf("Processed %d row(s): %d created, %d failed.", finalJob.TotalRows, finalJob.CreatedCount, finalJob.FailedCount)
			return s.notif.NotifyUserInTx(
				ctx, tx, job.CompanyID, job.RequestedBy,
				notifications.TypeImportResult, title, body,
				map[string]any{
					"job_id":        finalJob.JobID,
					"status":        finalJob.Status,
					"total_rows":    finalJob.TotalRows,
					"created_count": finalJob.CreatedCount,
					"failed_count":  finalJob.FailedCount,
				},
			)
		})
	}
}