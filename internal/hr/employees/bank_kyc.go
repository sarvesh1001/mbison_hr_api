package employees

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/crypto"
)

var (
	panRegex  = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	ifscRegex = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
)

type BankKYCView struct {
	EmployeeID        uuid.UUID `json:"employee_id"`
	PANMasked         string    `json:"pan_masked,omitempty"`
	UAN               *string   `json:"uan,omitempty"`
	ESICNo            *string   `json:"esic_no,omitempty"`
	BankAccountMasked string    `json:"bank_account_masked,omitempty"`
	IFSCCode          *string   `json:"ifsc_code,omitempty"`
	BankName          *string   `json:"bank_name,omitempty"`
	AccountHolderName *string   `json:"account_holder_name,omitempty"`
	TDSRegime         string    `json:"tds_regime"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type UpsertBankKYCRequest struct {
	PAN               *string `json:"pan,omitempty"`
	UAN               *string `json:"uan,omitempty"`
	ESICNo            *string `json:"esic_no,omitempty"`
	BankAccountNo     *string `json:"bank_account_no,omitempty"`
	IFSCCode          *string `json:"ifsc_code,omitempty"`
	BankName          *string `json:"bank_name,omitempty"`
	AccountHolderName *string `json:"account_holder_name,omitempty"`
	TDSRegime         *string `json:"tds_regime,omitempty"` // new | old
}

func (s *Service) GetBankKYC(ctx context.Context, actor auth.Actor, empID uuid.UUID) (*BankKYCView, error) {
	emp, err := s.repo.GetByID(ctx, s.db.ReadDBTX(), actor.CompanyID, empID)
	if err != nil {
		return nil, err
	}
	if ok, err := auth.CanAccessLocation(ctx, s.db.ReadDBTX(), actor, emp.WorkLocationID); err != nil {
		return nil, apperr.Internal(err)
	} else if !ok {
		return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
	}

	var (
		out      BankKYCView
		panLast4 *string
		accLast4 *string
	)
	out.EmployeeID = empID
	out.TDSRegime = "new"

	err = s.db.ReadDBTX().QueryRow(ctx, `
		SELECT pan_last4, uan, esic_no, bank_account_last4, ifsc_code, bank_name, account_holder_name, tds_regime, updated_at
		FROM hr_employee_bank_kyc
		WHERE company_id = $1 AND employee_id = $2
	`, actor.CompanyID, empID).Scan(
		&panLast4, &out.UAN, &out.ESICNo, &accLast4, &out.IFSCCode, &out.BankName, &out.AccountHolderName, &out.TDSRegime, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return &out, nil
	}
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if panLast4 != nil && *panLast4 != "" {
		out.PANMasked = "XXXXXX" + *panLast4
	}
	if accLast4 != nil && *accLast4 != "" {
		out.BankAccountMasked = "••••" + *accLast4
	}
	return &out, nil
}

func (s *Service) UpsertBankKYC(ctx context.Context, actor auth.Actor, empID uuid.UUID, req UpsertBankKYCRequest, meta RequestMeta) (*BankKYCView, error) {
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		emp, err := s.repo.GetByID(ctx, tx, actor.CompanyID, empID)
		if err != nil {
			return err
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, emp.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}

		// Ensure row exists first so partial PATCH/PUT updates keep unedited encrypted fields intact
		_, err = tx.Exec(ctx, `
			INSERT INTO hr_employee_bank_kyc (employee_id, company_id)
			VALUES ($1, $2) ON CONFLICT (employee_id) DO NOTHING
		`, empID, actor.CompanyID)
		if err != nil {
			return apperr.Internal(err)
		}

		var (
			hasPAN       bool
			panHash      *string
			panCipher    []byte
			panDEK       *string
			panKeyID     *uuid.UUID
			panLast4     *string
			hasAcc       bool
			accHash      *string
			accCipher    []byte
			accDEK       *string
			accKeyID     *uuid.UUID
			accLast4     *string
		)

		if req.PAN != nil {
			p := strings.ToUpper(strings.TrimSpace(*req.PAN))
			if p != "" {
				if !panRegex.MatchString(p) {
					return apperr.Validation("INVALID_PAN", "PAN must match AAAAA9999A format")
				}
				sealed, err := s.crypto.Encrypt([]byte(p), "pan")
				if err != nil {
					return apperr.Internal(err)
				}
				h := s.crypto.Hash([]byte(p))
				l4 := p[len(p)-4:]
				hasPAN = true
				panHash = &h
				panCipher = sealed.Ciphertext
				panDEK = &sealed.WrappedDEK
				panKeyID = &sealed.KeyID
				panLast4 = &l4
			}
		}

		if req.BankAccountNo != nil {
			acc := strings.ReplaceAll(strings.TrimSpace(*req.BankAccountNo), " ", "")
			if acc != "" {
				if len(acc) < 6 || len(acc) > 24 {
					return apperr.Validation("INVALID_BANK_ACCOUNT", "bank_account_no must be 6-24 digits")
				}
				sealed, err := s.crypto.Encrypt([]byte(acc), "bank_account")
				if err != nil {
					return apperr.Internal(err)
				}
				h := s.crypto.Hash([]byte(acc))
				l4 := acc[len(acc)-4:]
				hasAcc = true
				accHash = &h
				accCipher = sealed.Ciphertext
				accDEK = &sealed.WrappedDEK
				accKeyID = &sealed.KeyID
				accLast4 = &l4
			}
		}

		var ifscPtr *string
		if req.IFSCCode != nil {
			ifsc := strings.ToUpper(strings.TrimSpace(*req.IFSCCode))
			if ifsc != "" {
				if !ifscRegex.MatchString(ifsc) {
					return apperr.Validation("INVALID_IFSC", "invalid Indian IFSC code (e.g. HDFC0001234)")
				}
				ifscPtr = &ifsc
			}
		}

		var regimePtr *string
		if req.TDSRegime != nil {
			rg := strings.ToLower(strings.TrimSpace(*req.TDSRegime))
			if rg != "new" && rg != "old" {
				return apperr.Validation("INVALID_TDS_REGIME", "tds_regime must be new or old")
			}
			regimePtr = &rg
		}

		_, err = tx.Exec(ctx, `
			UPDATE hr_employee_bank_kyc
			SET pan_hash                   = CASE WHEN $3 THEN $4 ELSE pan_hash END,
			    pan_encrypted              = CASE WHEN $3 THEN $5 ELSE pan_encrypted END,
			    pan_encrypted_dek          = CASE WHEN $3 THEN $6 ELSE pan_encrypted_dek END,
			    pan_key_id                 = CASE WHEN $3 THEN $7 ELSE pan_key_id END,
			    pan_last4                  = CASE WHEN $3 THEN $8 ELSE pan_last4 END,
			    uan                        = COALESCE($9, uan),
			    esic_no                    = COALESCE($10, esic_no),
			    bank_account_hash          = CASE WHEN $11 THEN $12 ELSE bank_account_hash END,
			    bank_account_encrypted     = CASE WHEN $11 THEN $13 ELSE bank_account_encrypted END,
			    bank_account_encrypted_dek = CASE WHEN $11 THEN $14 ELSE bank_account_encrypted_dek END,
			    bank_account_key_id        = CASE WHEN $11 THEN $15 ELSE bank_account_key_id END,
			    bank_account_last4         = CASE WHEN $11 THEN $16 ELSE bank_account_last4 END,
			    ifsc_code                  = COALESCE($17, ifsc_code),
			    bank_name                  = COALESCE($18, bank_name),
			    account_holder_name        = COALESCE($19, account_holder_name),
			    tds_regime                 = COALESCE($20, tds_regime),
			    updated_at                 = now()
			WHERE company_id = $1 AND employee_id = $2
		`, actor.CompanyID, empID,
			hasPAN, panHash, panCipher, panDEK, panKeyID, panLast4,
			trimOptStr(req.UAN), trimOptStr(req.ESICNo),
			hasAcc, accHash, accCipher, accDEK, accKeyID, accLast4,
			ifscPtr, trimOptStr(req.BankName), trimOptStr(req.AccountHolderName), regimePtr,
		)
		if err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			// Audit NEVER stores plaintext PAN or full Bank Account number!
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.employee.bank_kyc_update",
				EntityType: "hr_employee_bank_kyc",
				EntityID:   empID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After: audit.JSONOf(map[string]any{
					"pan_updated":  hasPAN,
					"bank_updated": hasAcc,
					"uan":          req.UAN,
					"esic_no":      req.ESICNo,
					"ifsc_code":    ifscPtr,
					"tds_regime":   regimePtr,
				}),
				DeviceID:  actor.DeviceID,
				IPAddress: meta.IPAddress,
				UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetBankKYC(ctx, actor, empID)
}

// Add to employees/handler.go & routes.go:
func (h *Handler) GetBankKYC(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	res, err := h.svc.GetBankKYC(r.Context(), h.MustActor(r.Context()), id)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) UpsertBankKYC(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req UpsertBankKYCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.UpsertBankKYC(r.Context(), h.MustActor(r.Context()), id, req, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

var _ = crypto.SealedBytes{}