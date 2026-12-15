package payroll

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/crypto"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type exportRunMeta struct {
	PeriodStart    string
	PeriodEnd      string
	WorkLocationID *int64
	AllowedLocIDs  []int64
	AllLocs        bool
}

func resolveExportRunScope(ctx context.Context, dbClient *db.Client, actor auth.Actor, runID uuid.UUID) (*exportRunMeta, error) {
	var ps, pe time.Time
	var locID *int64
	err := dbClient.ReadDBTX().QueryRow(ctx, `
		SELECT period_start, period_end, work_location_id
		FROM payroll_runs
		WHERE company_id = $1 AND run_id = $2
	`, actor.CompanyID, runID).Scan(&ps, &pe, &locID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, apperr.Internal(err)
	}

	ids, all, err := auth.AllowedLocationIDs(ctx, dbClient.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all {
		if locID != nil && !slices.Contains(ids, *locID) {
			return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this payroll run's location")
		}
	}

	return &exportRunMeta{
		PeriodStart:    ps.Format("2006-01-02"),
		PeriodEnd:      pe.Format("2006-01-02"),
		WorkLocationID: locID,
		AllowedLocIDs:  ids,
		AllLocs:        all,
	}, nil
}

// ExportPFECR generates an EPFO ECR v2 (#~# delimited) text file for a payroll run.
func ExportPFECR(ctx context.Context, dbClient *db.Client, actor auth.Actor, runID uuid.UUID) ([]byte, string, error) {
	meta, err := resolveExportRunScope(ctx, dbClient, actor, runID)
	if err != nil {
		return nil, "", err
	}
	if !meta.AllLocs && len(meta.AllowedLocIDs) == 0 {
		return nil, fmt.Sprintf("pf_ecr_%s_%s.txt", meta.PeriodStart, meta.PeriodEnd), nil
	}

	where := "pi.company_id = $1 AND pi.run_id = $2"
	args := []any{actor.CompanyID, runID}
	if !meta.AllLocs {
		where += " AND e.work_location_id = ANY($3::bigint[])"
		args = append(args, meta.AllowedLocIDs)
	}

	rows, err := dbClient.ReadDBTX().Query(ctx, `
		SELECT COALESCE(k.uan, ''),
		       e.full_name,
		       pi.gross_amount,
		       pi.unpaid_days,
		       COALESCE((SELECT amount FROM payroll_ledger pl WHERE pl.item_id = pi.item_id AND pl.component_code = 'BASIC'  LIMIT 1), 0),
		       COALESCE((SELECT amount FROM payroll_ledger pl WHERE pl.item_id = pi.item_id AND pl.component_code = 'PF_EMP' LIMIT 1), 0),
		       COALESCE((SELECT amount FROM payroll_ledger pl WHERE pl.item_id = pi.item_id AND pl.component_code = 'PF_ER'  LIMIT 1), 0)
		FROM payroll_items pi
		JOIN hr_employees e ON e.employee_id = pi.employee_id
		LEFT JOIN hr_employee_bank_kyc k ON k.employee_id = e.employee_id
		WHERE `+where+`
		ORDER BY e.employee_code ASC
	`, args...)
	if err != nil {
		return nil, "", apperr.Internal(err)
	}
	defer rows.Close()

	var buf bytes.Buffer
	for rows.Next() {
		var uan, name string
		var gross, unpaidDays, basic, pfEmp, pfEr float64
		if err := rows.Scan(&uan, &name, &gross, &unpaidDays, &basic, &pfEmp, &pfEr); err != nil {
			return nil, "", apperr.Internal(err)
		}
		if pfEmp <= 0 && pfEr <= 0 {
			continue // skip non-PF employees
		}

		epfWages := math.Min(math.Round(basic), 15000)
		if epfWages <= 0 && pfEmp > 0 {
			epfWages = math.Min(math.Round(pfEmp/0.12), 15000)
		}
		epsWages := epfWages
		edliWages := epfWages

		epfRemitted := math.Round(pfEmp)
		epsRemitted := math.Min(math.Round(epsWages*0.0833), 1250)
		diffRemitted := math.Max(0, math.Round(pfEr)-epsRemitted)
		ncpDays := int(math.Round(unpaidDays))

		cleanName := strings.ReplaceAll(strings.TrimSpace(name), "#~#", " ")
		line := fmt.Sprintf("%s#~#%s#~#%d#~#%d#~#%d#~#%d#~#%d#~#%d#~#%d#~#%d#~#0\n",
			strings.TrimSpace(uan),
			cleanName,
			int(math.Round(gross)),
			int(epfWages),
			int(epsWages),
			int(edliWages),
			int(epfRemitted),
			int(epsRemitted),
			int(diffRemitted),
			ncpDays,
		)
		buf.WriteString(line)
	}
	if err := rows.Err(); err != nil {
		return nil, "", apperr.Internal(err)
	}

	filename := fmt.Sprintf("pf_ecr_%s_%s.txt", meta.PeriodStart, meta.PeriodEnd)
	return buf.Bytes(), filename, nil
}

// ExportESICSV generates an ESIC monthly contribution CSV for a payroll run.
func ExportESICSV(ctx context.Context, dbClient *db.Client, actor auth.Actor, runID uuid.UUID) ([]byte, string, error) {
	meta, err := resolveExportRunScope(ctx, dbClient, actor, runID)
	if err != nil {
		return nil, "", err
	}

	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{
		"IP Number (ESIC No)",
		"IP Name",
		"No of Days for which wages paid",
		"Total Monthly Wages",
		"Employee Contribution (0.75%)",
		"Employer Contribution (3.25%)",
		"Reason Code for Zero workings days",
	})

	if !meta.AllLocs && len(meta.AllowedLocIDs) == 0 {
		cw.Flush()
		return buf.Bytes(), fmt.Sprintf("esi_%s_%s.csv", meta.PeriodStart, meta.PeriodEnd), nil
	}

	where := "pi.company_id = $1 AND pi.run_id = $2"
	args := []any{actor.CompanyID, runID}
	if !meta.AllLocs {
		where += " AND e.work_location_id = ANY($3::bigint[])"
		args = append(args, meta.AllowedLocIDs)
	}

	rows, err := dbClient.ReadDBTX().Query(ctx, `
		SELECT COALESCE(k.esic_no, ''),
		       e.full_name,
		       pi.payable_days,
		       pi.gross_amount,
		       COALESCE((SELECT amount FROM payroll_ledger pl WHERE pl.item_id = pi.item_id AND pl.component_code = 'ESI_EMP' LIMIT 1), 0),
		       COALESCE((SELECT amount FROM payroll_ledger pl WHERE pl.item_id = pi.item_id AND pl.component_code = 'ESI_ER'  LIMIT 1), 0)
		FROM payroll_items pi
		JOIN hr_employees e ON e.employee_id = pi.employee_id
		LEFT JOIN hr_employee_bank_kyc k ON k.employee_id = e.employee_id
		WHERE `+where+`
		ORDER BY e.employee_code ASC
	`, args...)
	if err != nil {
		return nil, "", apperr.Internal(err)
	}
	defer rows.Close()

	for rows.Next() {
		var esicNo, name string
		var payableDays, gross, esiEmp, esiEr float64
		if err := rows.Scan(&esicNo, &name, &payableDays, &gross, &esiEmp, &esiEr); err != nil {
			return nil, "", apperr.Internal(err)
		}
		if esiEmp <= 0 && esiEr <= 0 && strings.TrimSpace(esicNo) == "" {
			continue
		}
		reasonCode := ""
		if payableDays <= 0 {
			reasonCode = "1"
		}
		_ = cw.Write([]string{
			strings.TrimSpace(esicNo),
			name,
			fmt.Sprintf("%.0f", math.Round(payableDays)),
			fmt.Sprintf("%.0f", math.Round(gross)),
			fmt.Sprintf("%.0f", math.Round(esiEmp)),
			fmt.Sprintf("%.0f", math.Round(esiEr)),
			reasonCode,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, "", apperr.Internal(err)
	}
	cw.Flush()

	filename := fmt.Sprintf("esi_%s_%s.csv", meta.PeriodStart, meta.PeriodEnd)
	return buf.Bytes(), filename, nil
}

// ExportBankNEFTCSV generates a Bank NEFT Payout CSV, decrypting bank_account_encrypted
// strictly at export time via *crypto.Manager.
func ExportBankNEFTCSV(ctx context.Context, dbClient *db.Client, cm *crypto.Manager, actor auth.Actor, runID uuid.UUID) ([]byte, string, error) {
	meta, err := resolveExportRunScope(ctx, dbClient, actor, runID)
	if err != nil {
		return nil, "", err
	}

	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{
		"Employee Code",
		"Account Holder Name",
		"Bank Name",
		"IFSC Code",
		"Bank Account Number",
		"Net Payable (INR)",
		"Payment Narration",
	})

	if !meta.AllLocs && len(meta.AllowedLocIDs) == 0 {
		cw.Flush()
		return buf.Bytes(), fmt.Sprintf("bank_neft_%s_%s.csv", meta.PeriodStart, meta.PeriodEnd), nil
	}

	where := "pi.company_id = $1 AND pi.run_id = $2"
	args := []any{actor.CompanyID, runID}
	if !meta.AllLocs {
		where += " AND e.work_location_id = ANY($3::bigint[])"
		args = append(args, meta.AllowedLocIDs)
	}

	rows, err := dbClient.ReadDBTX().Query(ctx, `
		SELECT e.employee_code,
		       e.full_name,
		       pi.net_amount,
		       COALESCE(k.account_holder_name, ''),
		       COALESCE(k.bank_name, ''),
		       COALESCE(k.ifsc_code, ''),
		       k.bank_account_encrypted,
		       k.bank_account_encrypted_dek,
		       k.bank_account_key_id
		FROM payroll_items pi
		JOIN hr_employees e ON e.employee_id = pi.employee_id
		LEFT JOIN hr_employee_bank_kyc k ON k.employee_id = e.employee_id
		WHERE `+where+`
		ORDER BY e.employee_code ASC
	`, args...)
	if err != nil {
		return nil, "", apperr.Internal(err)
	}
	defer rows.Close()

	narration := fmt.Sprintf("SALARY %s TO %s", meta.PeriodStart, meta.PeriodEnd)
	for rows.Next() {
		var (
			empCode, fullName, holder, bankName, ifsc string
			netAmt                                    float64
			accEnc                                    []byte
			accDEK                                    *string
			accKeyID                                  *uuid.UUID
		)
		if err := rows.Scan(&empCode, &fullName, &netAmt, &holder, &bankName, &ifsc, &accEnc, &accDEK, &accKeyID); err != nil {
			return nil, "", apperr.Internal(err)
		}
		if netAmt <= 0 {
			continue
		}
		if strings.TrimSpace(holder) == "" {
			holder = fullName
		}

		accNo := ""
		if cm != nil && len(accEnc) > 0 && accDEK != nil && accKeyID != nil {
			plain, decErr := cm.Decrypt(crypto.SealedBytes{
				Ciphertext: accEnc,
				WrappedDEK: *accDEK,
				KeyID:      *accKeyID,
			}, "bank_account")
			if decErr == nil {
				accNo = string(plain)
			}
		}

		_ = cw.Write([]string{
			empCode,
			holder,
			bankName,
			ifsc,
			accNo,
			fmt.Sprintf("%.2f", netAmt),
			narration,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, "", apperr.Internal(err)
	}
	cw.Flush()

	filename := fmt.Sprintf("bank_neft_%s_%s.csv", meta.PeriodStart, meta.PeriodEnd)
	return buf.Bytes(), filename, nil
}