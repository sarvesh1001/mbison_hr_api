package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Service struct {
	db            *db.Client
	audit         *audit.Service
	subChecker    *auth.HRSubscriptionChecker
	rzpKeyID      string
	rzpKeySecret  string
	webhookSecret string
	log           *slog.Logger
}

func NewService(
	dbClient *db.Client,
	auditSvc *audit.Service,
	subChecker *auth.HRSubscriptionChecker,
	rzpKeyID, rzpKeySecret, webhookSecret string,
	log *slog.Logger,
) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		db:            dbClient,
		audit:         auditSvc,
		subChecker:    subChecker,
		rzpKeyID:      strings.TrimSpace(rzpKeyID),
		rzpKeySecret:  strings.TrimSpace(rzpKeySecret),
		webhookSecret: strings.TrimSpace(webhookSecret),
		log:           log,
	}
}

func (s *Service) invalidateSub(companyID int64) {
	if s.subChecker != nil {
		s.subChecker.Invalidate(companyID)
	}
}

// ── Plans & HR Owner Overview ────────────────────────────────────────────────

func (s *Service) ListPlans(ctx context.Context, publicOnly bool) ([]Plan, error) {
	where := "is_active = true"
	if publicOnly {
		where += " AND is_public = true"
	}
	rows, err := s.db.ReadDBTX().Query(ctx, `
		SELECT code, name, description, pricing_model, base_monthly_inr, price_yearly_inr,
		       max_employees, max_devices, trial_days, features, is_public, is_active
		FROM hr_plans
		WHERE `+where+`
		ORDER BY display_order ASC, code ASC
	`)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()

	out := []Plan{}
	for rows.Next() {
		var p Plan
		var fBytes []byte
		if err := rows.Scan(
			&p.Code, &p.Name, &p.Description, &p.PricingModel,
			&p.PriceMonthlyINR, &p.PriceYearlyINR, &p.MaxEmployees, &p.MaxDevices,
			&p.TrialDays, &fBytes, &p.IsPublic, &p.IsActive,
		); err != nil {
			return nil, apperr.Internal(err)
		}
		_ = json.Unmarshal(fBytes, &p.Features)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) GetCompanyOverview(ctx context.Context, companyID int64) (map[string]any, error) {
	comp, err := s.GetCompany(ctx, companyID)
	if err != nil {
		return nil, err
	}
	plans, err := s.ListPlans(ctx, true)
	if err != nil {
		return nil, err
	}
	var sub *Subscription
	if row, err := s.getActiveSubscription(ctx, s.db.ReadDBTX(), companyID); err == nil {
		sub = row
	}
	return map[string]any{
		"company":      comp,
		"subscription": sub,
		"plans":        plans,
		"usage": map[string]int64{
			"employees": comp.ActiveEmployees,
			"devices":   comp.ActiveDevices,
		},
	}, nil
}

// ── Platform Admin Company & Subscription Operations ─────────────────────────

func (s *Service) ListCompanies(ctx context.Context, search, status string, limit, offset int) ([]CompanyOverviewRow, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if strings.TrimSpace(status) != "" {
		where = append(where, fmt.Sprintf("c.status = $%d", idx))
		args = append(args, strings.TrimSpace(status))
		idx++
	}
	if q := strings.TrimSpace(search); q != "" {
		where = append(where, fmt.Sprintf("(c.name ILIKE $%d OR c.slug ILIKE $%d)", idx, idx))
		args = append(args, "%"+q+"%")
		idx++
	}
	wSQL := strings.Join(where, " AND ")

	var total int64
	if err := s.db.ReadDBTX().QueryRow(ctx, `SELECT COUNT(*) FROM hr_companies c WHERE `+wSQL, args...).Scan(&total); err != nil {
		return nil, 0, apperr.Internal(err)
	}
	args = append(args, limit, offset)
	rows, err := s.db.ReadDBTX().Query(ctx, fmt.Sprintf(`
		SELECT c.company_id, c.company_uuid, c.name, c.slug, c.status, c.plan_code,
		       c.subscription_status, c.timezone, c.trial_ends_at, c.current_period_start,
		       c.current_period_end, c.grace_period_ends_at,
		       (SELECT COUNT(*) FROM hr_employees e WHERE e.company_id = c.company_id AND e.is_active = true),
		       (SELECT COUNT(*) FROM attendance_devices d WHERE d.company_id = c.company_id AND d.is_active = true),
		       c.created_at
		FROM hr_companies c
		WHERE %s
		ORDER BY c.created_at DESC
		LIMIT $%d OFFSET $%d
	`, wSQL, idx, idx+1), args...)
	if err != nil {
		return nil, 0, apperr.Internal(err)
	}
	defer rows.Close()

	out := []CompanyOverviewRow{}
	for rows.Next() {
		var r CompanyOverviewRow
		if err := rows.Scan(
			&r.CompanyID, &r.CompanyUUID, &r.Name, &r.Slug, &r.Status, &r.PlanCode,
			&r.SubscriptionStatus, &r.Timezone, &r.TrialEndsAt, &r.CurrentPeriodStart,
			&r.CurrentPeriodEnd, &r.GracePeriodEndsAt,
			&r.ActiveEmployees, &r.ActiveDevices, &r.CreatedAt,
		); err != nil {
			return nil, 0, apperr.Internal(err)
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Service) GetCompany(ctx context.Context, companyID int64) (*CompanyOverviewRow, error) {
	var r CompanyOverviewRow
	err := s.db.ReadDBTX().QueryRow(ctx, `
		SELECT c.company_id, c.company_uuid, c.name, c.slug, c.status, c.plan_code,
		       c.subscription_status, c.timezone, c.trial_ends_at, c.current_period_start,
		       c.current_period_end, c.grace_period_ends_at,
		       (SELECT COUNT(*) FROM hr_employees e WHERE e.company_id = c.company_id AND e.is_active = true),
		       (SELECT COUNT(*) FROM attendance_devices d WHERE d.company_id = c.company_id AND d.is_active = true),
		       c.created_at
		FROM hr_companies c
		WHERE c.company_id = $1
	`, companyID).Scan(
		&r.CompanyID, &r.CompanyUUID, &r.Name, &r.Slug, &r.Status, &r.PlanCode,
		&r.SubscriptionStatus, &r.Timezone, &r.TrialEndsAt, &r.CurrentPeriodStart,
		&r.CurrentPeriodEnd, &r.GracePeriodEndsAt,
		&r.ActiveEmployees, &r.ActiveDevices, &r.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCompanyNotFound
	}
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &r, nil
}

func (s *Service) ExtendTrial(ctx context.Context, companyID int64, days int, actor auth.Actor, ip, ua string) (*CompanyOverviewRow, error) {
	if days < 1 || days > 90 {
		return nil, apperr.Validation("INVALID_DAYS", "days must be between 1 and 90")
	}
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		now := time.Now().UTC()
		var curEnd *time.Time
		if err := tx.QueryRow(ctx, `SELECT COALESCE(current_period_end, trial_ends_at) FROM hr_companies WHERE company_id = $1 FOR UPDATE`, companyID).Scan(&curEnd); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrCompanyNotFound
			}
			return apperr.Internal(err)
		}
		base := now
		if curEnd != nil && curEnd.After(now) {
			base = *curEnd
		}
		newEnd := base.AddDate(0, 0, days)
		if _, err := tx.Exec(ctx, `
			UPDATE hr_companies
			SET status = 'trial', subscription_status = 'trialing',
			    trial_ends_at = $2, current_period_end = $2, grace_period_ends_at = NULL, updated_at = now()
			WHERE company_id = $1
		`, companyID, newEnd); err != nil {
			return apperr.Internal(err)
		}
		_, _ = tx.Exec(ctx, `
			UPDATE hr_subscriptions SET status = 'trialing', period_end = $2, updated_at = now()
			WHERE company_id = $1 AND status IN ('trialing', 'expired', 'past_due')
		`, companyID, newEnd)

		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.billing.extend_trial", EntityType: "hr_company", EntityID: fmt.Sprintf("%d", companyID),
				CompanyID: &companyID, Actor: actor, After: audit.JSONOf(map[string]any{"days": days, "new_end": newEnd}),
				IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.invalidateSub(companyID)
	return s.GetCompany(ctx, companyID)
}

func (s *Service) RenewSubscription(ctx context.Context, companyID int64, cycle string, actor auth.Actor, ip, ua string) (*Subscription, error) {
	if cycle != "yearly" {
		cycle = "monthly"
	}
	var out *Subscription
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = s.activateOrExtendInTx(ctx, tx, companyID, DefaultHRPlanCode, cycle, 0, uuid.Nil, "admin", &actor.AdminID)
		if err != nil {
			return err
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.billing.renew", EntityType: "hr_subscription", EntityID: out.SubscriptionID.String(),
				CompanyID: &companyID, Actor: actor, After: audit.JSONOf(out), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.invalidateSub(companyID)
	return out, nil
}

func (s *Service) CancelSubscription(ctx context.Context, companyID int64, req CancelSubRequest, actor auth.Actor, ip, ua string) error {
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		sub, err := s.getActiveSubscriptionForUpdate(ctx, tx, companyID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if req.Immediate {
			if _, err := tx.Exec(ctx, `
				UPDATE hr_subscriptions SET status = 'canceled', period_end = $2, canceled_at = $2, cancel_reason = $3, updated_at = now()
				WHERE subscription_id = $1
			`, sub.SubscriptionID, now, req.Reason); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE hr_companies SET status = 'expired', subscription_status = 'canceled', current_period_end = $2, updated_at = now()
				WHERE company_id = $1
			`, companyID, now); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE hr_subscriptions SET cancel_at_period_end = true, canceled_at = $2, cancel_reason = $3, updated_at = now()
				WHERE subscription_id = $1
			`, sub.SubscriptionID, now, req.Reason); err != nil {
				return err
			}
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.billing.cancel", EntityType: "hr_subscription", EntityID: sub.SubscriptionID.String(),
				CompanyID: &companyID, Actor: actor, After: audit.JSONOf(req), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	if err == nil {
		s.invalidateSub(companyID)
	}
	return err
}

func (s *Service) ReactivateSubscription(ctx context.Context, companyID int64, actor auth.Actor, ip, ua string) error {
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		sub, err := s.getActiveSubscriptionForUpdate(ctx, tx, companyID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE hr_subscriptions SET cancel_at_period_end = false, canceled_at = NULL, cancel_reason = NULL, updated_at = now()
			WHERE subscription_id = $1
		`, sub.SubscriptionID)
		if err != nil {
			return err
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.billing.reactivate", EntityType: "hr_subscription", EntityID: sub.SubscriptionID.String(),
				CompanyID: &companyID, Actor: actor, IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	if err == nil {
		s.invalidateSub(companyID)
	}
	return err
}

// ── Coupons ──────────────────────────────────────────────────────────────────

func (s *Service) ListCoupons(ctx context.Context) ([]Coupon, error) {
	rows, err := s.db.ReadDBTX().Query(ctx, `
		SELECT coupon_id, code, description, discount_type, discount_value, max_redemptions,
		       current_redemptions, valid_from, valid_until, applicable_plan_codes,
		       min_billing_cycle, is_active, created_at
		FROM hr_coupons ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()
	out := []Coupon{}
	for rows.Next() {
		var c Coupon
		if err := rows.Scan(
			&c.CouponID, &c.Code, &c.Description, &c.DiscountType, &c.DiscountValue,
			&c.MaxRedemptions, &c.CurrentRedemptions, &c.ValidFrom, &c.ValidUntil,
			&c.ApplicablePlanCodes, &c.MinBillingCycle, &c.IsActive, &c.CreatedAt,
		); err != nil {
			return nil, apperr.Internal(err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) CreateCoupon(ctx context.Context, req CreateCouponRequest, actor auth.Actor, ip, ua string) (*Coupon, error) {
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	if len(code) < 3 || len(code) > 50 || (req.DiscountType != "percent" && req.DiscountType != "fixed_amount") || req.DiscountValue <= 0 {
		return nil, apperr.Validation("INVALID_COUPON", "valid code, discount_type, and positive discount_value required")
	}
	var c Coupon
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO hr_coupons (code, description, discount_type, discount_value, max_redemptions, valid_until, applicable_plan_codes, min_billing_cycle)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			RETURNING coupon_id, code, description, discount_type, discount_value, max_redemptions,
			          current_redemptions, valid_from, valid_until, applicable_plan_codes,
			          min_billing_cycle, is_active, created_at
		`, code, req.Description, req.DiscountType, req.DiscountValue, req.MaxRedemptions, req.ValidUntil, req.ApplicablePlanCodes, req.MinBillingCycle).Scan(
			&c.CouponID, &c.Code, &c.Description, &c.DiscountType, &c.DiscountValue,
			&c.MaxRedemptions, &c.CurrentRedemptions, &c.ValidFrom, &c.ValidUntil,
			&c.ApplicablePlanCodes, &c.MinBillingCycle, &c.IsActive, &c.CreatedAt,
		)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return ErrCouponDuplicateCode
			}
			return apperr.Internal(err)
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.coupon.create", EntityType: "hr_coupon", EntityID: c.CouponID.String(),
				Actor: actor, After: audit.JSONOf(c), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	return &c, err
}

func (s *Service) SetCouponActive(ctx context.Context, couponID uuid.UUID, active bool, actor auth.Actor, ip, ua string) error {
	return s.db.WithTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE hr_coupons SET is_active = $2, updated_at = now() WHERE coupon_id = $1`, couponID, active)
		if err != nil {
			return apperr.Internal(err)
		}
		if tag.RowsAffected() == 0 {
			return ErrCouponNotFound
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.coupon.status", EntityType: "hr_coupon", EntityID: couponID.String(),
				Actor: actor, After: audit.JSONOf(map[string]bool{"is_active": active}), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
}

func (s *Service) PreviewCoupon(ctx context.Context, companyID int64, req PreviewCouponRequest) (map[string]any, error) {
	cycle := req.BillingCycle
	if cycle == "" {
		cycle = "monthly"
	}
	planCode := req.PlanCode
	if planCode == "" {
		planCode = DefaultHRPlanCode
	}
	c, disc, finalAmt, err := s.evaluateCoupon(ctx, s.db.ReadDBTX(), companyID, req.Code, planCode, cycle, req.BaseAmount)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"coupon":          c,
		"base_amount":     req.BaseAmount,
		"discount_amount": disc,
		"final_amount":    finalAmt,
	}, nil
}

// ── Self-Serve Checkout & Razorpay Verification ──────────────────────────────

func (s *Service) CreateCheckout(ctx context.Context, companyID int64, req CheckoutRequest, actor auth.Actor, ip, ua string) (*CheckoutResponse, error) {
	planCode := strings.TrimSpace(req.PlanCode)
	if planCode == "" {
		planCode = DefaultHRPlanCode
	}
	cycle := strings.TrimSpace(req.BillingCycle)
	if cycle != "yearly" {
		cycle = "monthly"
	}

	var planName string
	var monthlyINR, yearlyINR float64
	err := s.db.ReadDBTX().QueryRow(ctx, `
		SELECT name, base_monthly_inr, price_yearly_inr
		FROM hr_plans WHERE code = $1 AND is_active = true
	`, planCode).Scan(&planName, &monthlyINR, &yearlyINR)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPlanNotFound
	}
	if err != nil {
		return nil, apperr.Internal(err)
	}

	subtotal := monthlyINR
	days := 30
	if cycle == "yearly" {
		subtotal = yearlyINR
		days = 365
	}

	var out CheckoutResponse
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var invNum string
		var lockedCID int64
		if err := tx.QueryRow(ctx, `SELECT company_id FROM hr_companies WHERE company_id = $1 FOR UPDATE`, companyID).Scan(&lockedCID); err != nil {
			return ErrCompanyNotFound
		}
		now := time.Now().UTC()
		prefix := fmt.Sprintf("HR-INV-%d-", now.Year())
		var cnt int64
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM hr_subscription_invoices WHERE company_id = $1 AND invoice_number LIKE $2`, companyID, prefix+"%").Scan(&cnt)
		invNum = fmt.Sprintf("%s%04d", prefix, cnt+1)

		var coupon *Coupon
		var discount float64
		total := subtotal
		if strings.TrimSpace(req.CouponCode) != "" {
			var cErr error
			coupon, discount, total, cErr = s.evaluateCoupon(ctx, tx, companyID, req.CouponCode, planCode, cycle, subtotal)
			if cErr != nil {
				return cErr
			}
		}

		pEnd := now.AddDate(0, 0, days)
		var invID uuid.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO hr_subscription_invoices (
				company_id, invoice_number, invoice_date, period_start, period_end,
				currency, subtotal, discount_amount, tax_amount, total, status, issued_at, due_at
			) VALUES ($1,$2,$3,$3,$4,'INR',$5,$6,0,$7,'open',$3,$4)
			RETURNING invoice_id
		`, companyID, invNum, now, pEnd, subtotal, discount, total).Scan(&invID)
		if err != nil {
			return apperr.Internal(err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO hr_subscription_invoice_items (invoice_id, description, plan_code, quantity, unit_price, amount, period_start, period_end)
			VALUES ($1,$2,$3,1,$4,$4,$5,$6)
		`, invID, fmt.Sprintf("%s (%s)", planName, cycle), planCode, subtotal, now, pEnd); err != nil {
			return apperr.Internal(err)
		}

		if coupon != nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO hr_coupon_redemptions (coupon_id, company_id, invoice_id, discount_applied)
				VALUES ($1,$2,$3,$4)
			`, coupon.CouponID, companyID, invID, discount); err != nil {
				return ErrCouponAlreadyRedeemed
			}
			_, _ = tx.Exec(ctx, `UPDATE hr_coupons SET current_redemptions = current_redemptions + 1, updated_at = now() WHERE coupon_id = $1`, coupon.CouponID)
		}

		out = CheckoutResponse{
			Currency:       "INR",
			InvoiceID:      invID,
			InvoiceNumber:  invNum,
			PlanCode:       planCode,
			BillingCycle:   cycle,
			Subtotal:       subtotal,
			DiscountAmount: discount,
			Total:          total,
		}

		if total <= 0 {
			out.FreeActivation = true
			_, _ = tx.Exec(ctx, `UPDATE hr_subscription_invoices SET status = 'paid', paid_at = $2, updated_at = now() WHERE invoice_id = $1`, invID, now)
			if _, err := s.activateOrExtendInTx(ctx, tx, companyID, planCode, cycle, 0, uuid.Nil, "customer", &actor.UserID); err != nil {
				return err
			}
			return nil
		}

		if s.rzpKeyID == "" || s.rzpKeySecret == "" {
			return apperr.Validation("RAZORPAY_NOT_CONFIGURED", "Razorpay payment gateway keys are not configured")
		}
		paise := int64(math.Round(total * 100))
		order, oErr := createRazorpayOrder(ctx, s.rzpKeyID, s.rzpKeySecret, paise, invNum, map[string]string{
			"app":           "hr",
			"company_id":    fmt.Sprintf("%d", companyID),
			"invoice_id":    invID.String(),
			"plan_code":     planCode,
			"billing_cycle": cycle,
		})
		if oErr != nil {
			return apperr.Internal(oErr)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO hr_payments (company_id, invoice_id, amount, currency, status, gateway, gateway_order_id, initiated_at)
			VALUES ($1,$2,$3,'INR','created','razorpay',$4,$5)
		`, companyID, invID, total, order.ID, now); err != nil {
			return apperr.Internal(err)
		}

		out.KeyID = s.rzpKeyID
		out.OrderID = order.ID
		out.AmountPaise = paise
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out.FreeActivation {
		s.invalidateSub(companyID)
	}
	return &out, nil
}

func (s *Service) VerifyRazorpayPayment(ctx context.Context, companyID int64, req VerifyRazorpayRequest, actor auth.Actor, ip, ua string) (*Payment, error) {
	if !verifyRazorpayPaymentSignature(req.RazorpayOrderID, req.RazorpayPaymentID, req.RazorpaySignature, s.rzpKeySecret) {
		return nil, ErrInvalidWebhookSignature
	}
	var pay Payment
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var invID *uuid.UUID
		var amount float64
		var status string
		err := tx.QueryRow(ctx, `
			SELECT payment_id, invoice_id, amount, status
			FROM hr_payments WHERE company_id = $1 AND gateway = 'razorpay' AND gateway_order_id = $2
			FOR UPDATE
		`, companyID, req.RazorpayOrderID).Scan(&pay.PaymentID, &invID, &amount, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPaymentNotFound
		}
		if err != nil {
			return apperr.Internal(err)
		}

		now := time.Now().UTC()
		if status != "succeeded" {
			if _, err := tx.Exec(ctx, `
				UPDATE hr_payments
				SET status = 'succeeded', gateway_payment_id = $2, gateway_signature = $3, paid_at = $4, updated_at = now()
				WHERE payment_id = $1
			`, pay.PaymentID, req.RazorpayPaymentID, req.RazorpaySignature, now); err != nil {
				return apperr.Internal(err)
			}
			if invID != nil {
				_, _ = tx.Exec(ctx, `UPDATE hr_subscription_invoices SET status = 'paid', paid_at = $2, updated_at = now() WHERE invoice_id = $1`, *invID, now)
			}
			planCode, cycle := s.planAndCycleFromInvoice(ctx, tx, invID)
			if _, err := s.activateOrExtendInTx(ctx, tx, companyID, planCode, cycle, amount, pay.PaymentID, "customer", &actor.UserID); err != nil {
				return err
			}
			if s.audit != nil {
				_ = s.audit.Log(ctx, tx, audit.Entry{
					Action: "hr.payment.razorpay_verified", EntityType: "hr_payment", EntityID: pay.PaymentID.String(),
					CompanyID: &companyID, Actor: actor, After: audit.JSONOf(map[string]any{"amount": amount}),
					IPAddress: ip, UserAgent: ua,
				})
			}
		}
		pay.CompanyID = companyID
		pay.InvoiceID = invID
		pay.Amount = amount
		pay.Status = "succeeded"
		return nil
	})
	if err == nil {
		s.invalidateSub(companyID)
	}
	return &pay, err
}

// ── Manual Payment & Refunds (Platform Admin) ────────────────────────────────

func (s *Service) RecordManualPayment(ctx context.Context, companyID int64, req RecordManualPaymentRequest, actor auth.Actor, ip, ua string) (*Payment, error) {
	if req.Amount <= 0 {
		return nil, apperr.Validation("INVALID_AMOUNT", "amount must be > 0")
	}
	var pay Payment
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		now := time.Now().UTC()
		if req.InvoiceID != nil {
			var invStatus string
			if err := tx.QueryRow(ctx, `SELECT status FROM hr_subscription_invoices WHERE company_id = $1 AND invoice_id = $2 FOR UPDATE`, companyID, *req.InvoiceID).Scan(&invStatus); err != nil {
				return ErrInvoiceNotFound
			}
			if invStatus == "paid" {
				return ErrInvoiceAlreadyPaid
			}
			_, _ = tx.Exec(ctx, `UPDATE hr_subscription_invoices SET status = 'paid', paid_at = $2, updated_at = now() WHERE invoice_id = $1`, *req.InvoiceID, now)
		}

		err := tx.QueryRow(ctx, `
			INSERT INTO hr_payments (company_id, invoice_id, amount, currency, status, method, reference_number, notes, paid_at, recorded_by)
			VALUES ($1,$2,$3,'INR','succeeded',$4,$5,$6,$7,$8)
			RETURNING payment_id, company_id, invoice_id, amount, currency, status, method, reference_number, notes, paid_at, created_at
		`, companyID, req.InvoiceID, req.Amount, req.Method, req.ReferenceNumber, req.Notes, now, actor.AdminID).Scan(
			&pay.PaymentID, &pay.CompanyID, &pay.InvoiceID, &pay.Amount, &pay.Currency,
			&pay.Status, &pay.Method, &pay.ReferenceNumber, &pay.Notes, &pay.PaidAt, &pay.CreatedAt,
		)
		if err != nil {
			return apperr.Internal(err)
		}

		if req.RenewSubscription {
			cycle := req.BillingCycle
			if cycle != "yearly" {
				cycle = "monthly"
			}
			if _, err := s.activateOrExtendInTx(ctx, tx, companyID, DefaultHRPlanCode, cycle, req.Amount, pay.PaymentID, "admin", &actor.AdminID); err != nil {
				return err
			}
		}

		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.payment.record_manual", EntityType: "hr_payment", EntityID: pay.PaymentID.String(),
				CompanyID: &companyID, Actor: actor, After: audit.JSONOf(pay), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	if err == nil && req.RenewSubscription {
		s.invalidateSub(companyID)
	}
	return &pay, err
}

func (s *Service) ListInvoices(ctx context.Context, companyID int64) ([]Invoice, error) {
	rows, err := s.db.ReadDBTX().Query(ctx, `
		SELECT invoice_id, company_id, subscription_id, invoice_number, invoice_date,
		       period_start, period_end, currency, subtotal, discount_amount, tax_amount,
		       total, status, paid_at, notes, created_at
		FROM hr_subscription_invoices
		WHERE company_id = $1 ORDER BY invoice_date DESC LIMIT 50
	`, companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()
	out := []Invoice{}
	for rows.Next() {
		var i Invoice
		if err := rows.Scan(
			&i.InvoiceID, &i.CompanyID, &i.SubscriptionID, &i.InvoiceNumber, &i.InvoiceDate,
			&i.PeriodStart, &i.PeriodEnd, &i.Currency, &i.Subtotal, &i.DiscountAmount,
			&i.TaxAmount, &i.Total, &i.Status, &i.PaidAt, &i.Notes, &i.CreatedAt,
		); err != nil {
			return nil, apperr.Internal(err)
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Service) ListPayments(ctx context.Context, companyID int64) ([]Payment, error) {
	rows, err := s.db.ReadDBTX().Query(ctx, `
		SELECT payment_id, company_id, invoice_id, amount, currency, status, method, gateway,
		       reference_number, notes, paid_at, refunded_at, refund_reason, created_at
		FROM hr_payments
		WHERE company_id = $1 ORDER BY created_at DESC LIMIT 50
	`, companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()
	out := []Payment{}
	for rows.Next() {
		var p Payment
		if err := rows.Scan(
			&p.PaymentID, &p.CompanyID, &p.InvoiceID, &p.Amount, &p.Currency, &p.Status,
			&p.Method, &p.Gateway, &p.ReferenceNumber, &p.Notes, &p.PaidAt,
			&p.RefundedAt, &p.RefundReason, &p.CreatedAt,
		); err != nil {
			return nil, apperr.Internal(err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ── Razorpay Webhook ─────────────────────────────────────────────────────────

func (s *Service) ProcessRazorpayWebhook(ctx context.Context, rawBody []byte, sig, evtID string) (string, error) {
	if !verifyRazorpayWebhookSignature(rawBody, sig, s.webhookSecret) {
		return "", ErrInvalidWebhookSignature
	}
	var env struct {
		Event   string `json:"event"`
		Payload struct {
			Payment *struct {
				Entity struct {
					ID      string            `json:"id"`
					OrderID string            `json:"order_id"`
					Amount  int64             `json:"amount"`
					Method  string            `json:"method"`
					Notes   map[string]string `json:"notes"`
				} `json:"entity"`
			} `json:"payment"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(rawBody, &env); err != nil || env.Event == "" {
		return "", apperr.Validation("INVALID_WEBHOOK", "invalid webhook payload")
	}
	if evtID == "" {
		evtID = fmt.Sprintf("evt_%d", time.Now().UnixNano())
	}

	var curStatus string
	_ = s.db.DBTX().QueryRow(ctx, `
		INSERT INTO hr_webhook_events (gateway, gateway_event_id, event_type, payload, status)
		VALUES ('razorpay', $1, $2, $3, 'pending')
		ON CONFLICT (gateway, gateway_event_id) DO UPDATE SET retry_count = hr_webhook_events.retry_count + 1
		RETURNING status
	`, evtID, env.Event, rawBody).Scan(&curStatus)
	if curStatus == "processed" || curStatus == "ignored" {
		return curStatus, nil
	}

	if env.Event == "payment.captured" && env.Payload.Payment != nil {
		ent := env.Payload.Payment.Entity
		var cid int64
		err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
			var pid uuid.UUID
			var invID *uuid.UUID
			var st string
			if err := tx.QueryRow(ctx, `
				SELECT payment_id, company_id, invoice_id, status
				FROM hr_payments WHERE gateway = 'razorpay' AND gateway_order_id = $1 FOR UPDATE
			`, ent.OrderID).Scan(&pid, &cid, &invID, &st); err != nil {
				return err
			}
			if st == "succeeded" {
				return nil
			}
			now := time.Now().UTC()
			_, _ = tx.Exec(ctx, `
				UPDATE hr_payments SET status = 'succeeded', gateway_payment_id = $2, method = $3, paid_at = $4, updated_at = now()
				WHERE payment_id = $1
			`, pid, ent.ID, ent.Method, now)
			if invID != nil {
				_, _ = tx.Exec(ctx, `UPDATE hr_subscription_invoices SET status = 'paid', paid_at = $2, updated_at = now() WHERE invoice_id = $1`, *invID, now)
			}
			planCode, cycle := s.planAndCycleFromInvoice(ctx, tx, invID)
			_, err := s.activateOrExtendInTx(ctx, tx, cid, planCode, cycle, float64(ent.Amount)/100.0, pid, "webhook", nil)
			return err
		})
		if err != nil {
			_, _ = s.db.DBTX().Exec(ctx, `UPDATE hr_webhook_events SET status = 'failed', error = $2 WHERE gateway = 'razorpay' AND gateway_event_id = $1`, evtID, err.Error())
			return "failed", err
		}
		if cid > 0 {
			s.invalidateSub(cid)
		}
		_, _ = s.db.DBTX().Exec(ctx, `UPDATE hr_webhook_events SET status = 'processed', processed_at = now() WHERE gateway = 'razorpay' AND gateway_event_id = $1`, evtID)
		return "processed", nil
	}

	_, _ = s.db.DBTX().Exec(ctx, `UPDATE hr_webhook_events SET status = 'ignored', processed_at = now() WHERE gateway = 'razorpay' AND gateway_event_id = $1`, evtID)
	return "ignored", nil
}

// ── Internal Helpers ─────────────────────────────────────────────────────────

func (s *Service) activateOrExtendInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	planCode, cycle string,
	amount float64,
	paymentID uuid.UUID,
	actorType string,
	actorID *uuid.UUID,
) (*Subscription, error) {
	days := 30
	if cycle == "yearly" {
		days = 365
	}
	if amount <= 0 {
		var mPrice, yPrice float64
		if err := tx.QueryRow(ctx, `SELECT base_monthly_inr, price_yearly_inr FROM hr_plans WHERE code = $1`, planCode).Scan(&mPrice, &yPrice); err == nil {
			if cycle == "yearly" {
				amount = yPrice
			} else {
				amount = mPrice
			}
		}
	}

	now := time.Now().UTC()
	sub, err := s.getActiveSubscriptionForUpdate(ctx, tx, companyID)
	if errors.Is(err, ErrNoActiveSubscription) {
		pEnd := now.AddDate(0, 0, days)
		var subID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO hr_subscriptions (
				company_id, plan_code, status, billing_cycle, duration_days,
				period_start, period_end, amount_inr, price_locked_in, currency
			) VALUES ($1,$2,'active',$3,$4,$5,$6,$7,$7,'INR')
			RETURNING subscription_id
		`, companyID, planCode, cycle, days, now, pEnd, amount).Scan(&subID); err != nil {
			return nil, apperr.Internal(err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE hr_companies
			SET status = 'active', subscription_status = 'active', plan_code = $2,
			    current_subscription_id = $3, current_period_start = $4, current_period_end = $5,
			    grace_period_ends_at = NULL, updated_at = now()
			WHERE company_id = $1
		`, companyID, planCode, subID, now, pEnd); err != nil {
			return nil, apperr.Internal(err)
		}
		_, _ = tx.Exec(ctx, `
			INSERT INTO hr_subscription_events (subscription_id, company_id, event_type, to_status, to_plan_code, actor_type, actor_id, metadata)
			VALUES ($1,$2,'renewed','active',$3,$4,$5,$6)
		`, subID, companyID, planCode, actorType, actorID, map[string]any{"payment_id": paymentID.String(), "amount": amount})
		return s.getSubscriptionByID(ctx, tx, subID)
	}
	if err != nil {
		return nil, apperr.Internal(err)
	}

	base := sub.PeriodEnd
	if sub.Status != "active" || now.After(base) {
		base = now
	}
	newEnd := base.AddDate(0, 0, days)
	if _, err := tx.Exec(ctx, `
		UPDATE hr_subscriptions
		SET plan_code = $2, status = 'active', billing_cycle = $3, duration_days = $4,
		    period_end = $5, price_locked_in = $6, cancel_at_period_end = false, updated_at = now()
		WHERE subscription_id = $1
	`, sub.SubscriptionID, planCode, cycle, days, newEnd, amount); err != nil {
		return nil, apperr.Internal(err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE hr_companies
		SET status = 'active', subscription_status = 'active', plan_code = $2,
		    current_subscription_id = $3, current_period_end = $4, grace_period_ends_at = NULL, updated_at = now()
		WHERE company_id = $1
	`, companyID, planCode, sub.SubscriptionID, newEnd); err != nil {
		return nil, apperr.Internal(err)
	}
	_, _ = tx.Exec(ctx, `
		INSERT INTO hr_subscription_events (subscription_id, company_id, event_type, from_status, to_status, to_plan_code, actor_type, actor_id, metadata)
		VALUES ($1,$2,'renewed',$3,'active',$4,$5,$6,$7)
	`, sub.SubscriptionID, companyID, sub.Status, planCode, actorType, actorID, map[string]any{"payment_id": paymentID.String(), "amount": amount})

	return s.getSubscriptionByID(ctx, tx, sub.SubscriptionID)
}

func (s *Service) planAndCycleFromInvoice(ctx context.Context, tx pgx.Tx, invID *uuid.UUID) (string, string) {
	if invID == nil {
		return DefaultHRPlanCode, "monthly"
	}
	var pc *string
	var ps, pe *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT plan_code, period_start, period_end FROM hr_subscription_invoice_items WHERE invoice_id = $1 LIMIT 1
	`, *invID).Scan(&pc, &ps, &pe); err != nil {
		return DefaultHRPlanCode, "monthly"
	}
	planCode := DefaultHRPlanCode
	if pc != nil && *pc != "" {
		planCode = *pc
	}
	cycle := "monthly"
	if ps != nil && pe != nil && pe.Sub(*ps) > 60*24*time.Hour {
		cycle = "yearly"
	}
	return planCode, cycle
}

func (s *Service) evaluateCoupon(ctx context.Context, q db.DBTX, companyID int64, rawCode, planCode, cycle string, baseAmount float64) (*Coupon, float64, float64, error) {
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	var c Coupon
	err := q.QueryRow(ctx, `
		SELECT coupon_id, code, description, discount_type, discount_value, max_redemptions,
		       current_redemptions, valid_from, valid_until, applicable_plan_codes,
		       min_billing_cycle, is_active, created_at
		FROM hr_coupons WHERE code = $1
	`, code).Scan(
		&c.CouponID, &c.Code, &c.Description, &c.DiscountType, &c.DiscountValue,
		&c.MaxRedemptions, &c.CurrentRedemptions, &c.ValidFrom, &c.ValidUntil,
		&c.ApplicablePlanCodes, &c.MinBillingCycle, &c.IsActive, &c.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, 0, ErrCouponNotFound
	}
	if err != nil {
		return nil, 0, 0, apperr.Internal(err)
	}
	now := time.Now().UTC()
	if !c.IsActive || now.Before(c.ValidFrom) || (c.ValidUntil != nil && now.After(*c.ValidUntil)) {
		return nil, 0, 0, ErrCouponExpired
	}
	if c.MaxRedemptions != nil && c.CurrentRedemptions >= *c.MaxRedemptions {
		return nil, 0, 0, ErrCouponExhausted
	}
	if len(c.ApplicablePlanCodes) > 0 {
		ok := false
		for _, p := range c.ApplicablePlanCodes {
			if p == planCode {
				ok = true
				break
			}
		}
		if !ok {
			return nil, 0, 0, ErrCouponNotForPlan
		}
	}
	if c.MinBillingCycle != nil && *c.MinBillingCycle == "yearly" && cycle == "monthly" {
		return nil, 0, 0, ErrCouponMinCycleNotMet
	}
	var redeemed bool
	_ = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_coupon_redemptions WHERE coupon_id = $1 AND company_id = $2)`, c.CouponID, companyID).Scan(&redeemed)
	if redeemed {
		return nil, 0, 0, ErrCouponAlreadyRedeemed
	}

	disc := c.DiscountValue
	if c.DiscountType == "percent" {
		disc = math.Round(baseAmount*c.DiscountValue) / 100.0
	}
	if disc > baseAmount {
		disc = baseAmount
	}
	finalAmt := math.Max(0, math.Round((baseAmount-disc)*100)/100)
	return &c, math.Round(disc*100) / 100, finalAmt, nil
}

func (s *Service) getActiveSubscription(ctx context.Context, q db.DBTX, companyID int64) (*Subscription, error) {
	return scanSub(q.QueryRow(ctx, `
		SELECT subscription_id, company_id, plan_code, status, billing_cycle, duration_days,
		       period_start, period_end, price_locked_in, currency, cancel_at_period_end,
		       canceled_at, cancel_reason, gateway, created_at, updated_at
		FROM hr_subscriptions
		WHERE company_id = $1 AND status IN ('trialing', 'active', 'past_due')
		LIMIT 1
	`, companyID))
}

func (s *Service) getActiveSubscriptionForUpdate(ctx context.Context, tx pgx.Tx, companyID int64) (*Subscription, error) {
	return scanSub(tx.QueryRow(ctx, `
		SELECT subscription_id, company_id, plan_code, status, billing_cycle, duration_days,
		       period_start, period_end, price_locked_in, currency, cancel_at_period_end,
		       canceled_at, cancel_reason, gateway, created_at, updated_at
		FROM hr_subscriptions
		WHERE company_id = $1 AND status IN ('trialing', 'active', 'past_due')
		LIMIT 1 FOR UPDATE
	`, companyID))
}

func (s *Service) getSubscriptionByID(ctx context.Context, q db.DBTX, subID uuid.UUID) (*Subscription, error) {
	return scanSub(q.QueryRow(ctx, `
		SELECT subscription_id, company_id, plan_code, status, billing_cycle, duration_days,
		       period_start, period_end, price_locked_in, currency, cancel_at_period_end,
		       canceled_at, cancel_reason, gateway, created_at, updated_at
		FROM hr_subscriptions WHERE subscription_id = $1
	`, subID))
}

func scanSub(row interface{ Scan(...any) error }) (*Subscription, error) {
	var sub Subscription
	err := row.Scan(
		&sub.SubscriptionID, &sub.CompanyID, &sub.PlanCode, &sub.Status, &sub.BillingCycle, &sub.DurationDays,
		&sub.PeriodStart, &sub.PeriodEnd, &sub.PriceLockedIn, &sub.Currency, &sub.CancelAtPeriodEnd,
		&sub.CanceledAt, &sub.CancelReason, &sub.Gateway, &sub.CreatedAt, &sub.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoActiveSubscription
	}
	return &sub, err
}
func (s *Service) ProvisionCompany(ctx context.Context, req ProvisionCompanyRequest, actor auth.Actor, ip, ua string) (*CompanyOverviewRow, error) {
	if req.CompanyID <= 0 || req.CompanyUUID == uuid.Nil || req.OwnerUserID == uuid.Nil {
		return nil, apperr.Validation("INVALID_INPUT", "company_id, company_uuid, and owner_user_id are required")
	}
	name := strings.TrimSpace(req.CompanyName)
	if name == "" {
		name = "Company"
	}
	slug := strings.TrimSpace(req.CompanySlug)
	if slug == "" {
		slug = fmt.Sprintf("company-%d", req.CompanyID)
	}
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "Asia/Kolkata"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return nil, apperr.Validation("INVALID_TIMEZONE", "invalid timezone")
	}
	siteName := strings.TrimSpace(req.DefaultSiteName)
	if siteName == "" {
		siteName = "Head Office"
	}

	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_companies WHERE company_id = $1)`, req.CompanyID).Scan(&exists); err != nil {
			return apperr.Internal(err)
		}
		if exists {
			return nil // idempotent: already provisioned
		}

		var trialDays int
		err := tx.QueryRow(ctx, `SELECT trial_days FROM hr_plans WHERE code = $1 AND is_active = true`, DefaultHRPlanCode).Scan(&trialDays)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPlanNotFound
		}
		if err != nil {
			return apperr.Internal(err)
		}
		if req.TrialDays > 0 && req.TrialDays <= 90 {
			trialDays = req.TrialDays
		}

		now := time.Now().UTC()
		trialEnd := now.AddDate(0, 0, trialDays)

		if _, err := tx.Exec(ctx, `
			INSERT INTO hr_companies (
				company_id, company_uuid, name, slug, status, plan_code,
				subscription_status, timezone, trial_ends_at, current_period_start, current_period_end
			) VALUES ($1,$2,$3,$4,'trial',$5,'trialing',$6,$7,$8,$7)
		`, req.CompanyID, req.CompanyUUID, name, slug, DefaultHRPlanCode, tz, trialEnd, now); err != nil {
			return apperr.Internal(err)
		}

		var subID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO hr_subscriptions (
				company_id, plan_code, status, billing_cycle, duration_days,
				period_start, period_end, employee_seat_count, amount_inr, price_locked_in, currency
			) VALUES ($1,$2,'trialing','monthly',$3,$4,$5,0,0,0,'INR')
			RETURNING subscription_id
		`, req.CompanyID, DefaultHRPlanCode, trialDays, now, trialEnd).Scan(&subID); err != nil {
			return apperr.Internal(err)
		}

		if _, err := tx.Exec(ctx, `UPDATE hr_companies SET current_subscription_id = $2 WHERE company_id = $1`, req.CompanyID, subID); err != nil {
			return apperr.Internal(err)
		}

		var locID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO hr_locations (company_id, name, timezone, is_default)
			VALUES ($1, $2, $3, true)
			RETURNING id
		`, req.CompanyID, siteName, tz).Scan(&locID); err != nil {
			return apperr.Internal(err)
		}

		createRole := func(roleName string, roleType int, desc string, perms []string) (uuid.UUID, error) {
			var rid uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO hr_roles (company_id, role_name, role_type, is_system_role, description)
				VALUES ($1,$2,$3,true,$4)
				RETURNING role_id
			`, req.CompanyID, roleName, roleType, desc).Scan(&rid); err != nil {
				return uuid.Nil, err
			}
			if perms == nil {
				_, err = tx.Exec(ctx, `INSERT INTO hr_role_permissions (role_id, permission_id) SELECT $1, permission_id FROM hr_permissions`, rid)
			} else {
				_, err = tx.Exec(ctx, `INSERT INTO hr_role_permissions (role_id, permission_id) SELECT $1, permission_id FROM hr_permissions WHERE permission_name = ANY($2)`, rid, perms)
			}
			return rid, err
		}

		ownerRoleID, err := createRole("hr_owner", 4, "Full HR & Payroll access", nil)
		if err != nil {
			return apperr.Internal(err)
		}
		if _, err := createRole("hr_manager", 2, "Manage employees, attendance & leave", []string{
			"hr.location.view", "hr.location.manage", "hr.org.manage",
			"hr.employee.view", "hr.employee.create", "hr.employee.update", "hr.employee.exit",
			"attendance.self.punch", "attendance.team.punch", "attendance.view", "attendance.correct",
			"attendance.import", "attendance.device.manage", "attendance.biometric.manage", "attendance.schedule.manage",
			"leave.self.apply", "leave.view", "leave.approve", "leave.policy.manage",
		}); err != nil {
			return apperr.Internal(err)
		}
		if _, err := createRole("supervisor", 1, "Team punch & leave view", []string{
			"hr.employee.view", "attendance.self.punch", "attendance.team.punch", "attendance.view",
			"leave.self.apply", "leave.view", "leave.approve",
		}); err != nil {
			return apperr.Internal(err)
		}
		if _, err := createRole("employee", 1, "Self-service employee", []string{
			"attendance.self.punch", "leave.self.apply", "payroll.view",
		}); err != nil {
			return apperr.Internal(err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO hr_users (company_id, user_id, role_id, primary_location_id, location_access_scope, is_active)
			VALUES ($1,$2,$3,$4,'all',true)
			ON CONFLICT (company_id, user_id) DO NOTHING
		`, req.CompanyID, req.OwnerUserID, ownerRoleID, locID); err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.onboarding.activate",
				EntityType: "hr_company",
				EntityID:   fmt.Sprintf("%d", req.CompanyID),
				CompanyID:  &req.CompanyID,
				Actor:      actor,
				After: audit.JSONOf(map[string]any{
					"company_id": req.CompanyID,
					"name":       name,
					"plan_code":  DefaultHRPlanCode,
					"trial_days": trialDays,
				}),
				IPAddress: ip,
				UserAgent: ua,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.invalidateSub(req.CompanyID)
	return s.GetCompany(ctx, req.CompanyID)
}

func (s *Service) ListCompanyLocations(ctx context.Context, companyID int64) ([]HRLocationRow, error) {
	rows, err := s.db.ReadDBTX().Query(ctx, `
		SELECT id, company_id, name, code, timezone, address, is_default, is_active
		FROM hr_locations
		WHERE company_id = $1
		ORDER BY is_default DESC, id ASC
	`, companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()
	out := []HRLocationRow{}
	for rows.Next() {
		var l HRLocationRow
		if err := rows.Scan(&l.ID, &l.CompanyID, &l.Name, &l.Code, &l.Timezone, &l.Address, &l.IsDefault, &l.IsActive); err != nil {
			return nil, apperr.Internal(err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Service) CreateCompanyLocation(ctx context.Context, companyID int64, req CreateHRLocationRequest, actor auth.Actor, ip, ua string) (*HRLocationRow, error) {
	name := strings.TrimSpace(req.Name)
	if len(name) < 2 {
		return nil, apperr.Validation("INVALID_NAME", "location name must be at least 2 characters")
	}
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "Asia/Kolkata"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return nil, apperr.Validation("INVALID_TIMEZONE", "invalid timezone")
	}

	var l HRLocationRow
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO hr_locations (company_id, name, code, timezone, address, is_default, is_active)
			VALUES ($1,$2,$3,$4,$5,false,true)
			RETURNING id, company_id, name, code, timezone, address, is_default, is_active
		`, companyID, name, req.Code, tz, req.Address).Scan(
			&l.ID, &l.CompanyID, &l.Name, &l.Code, &l.Timezone, &l.Address, &l.IsDefault, &l.IsActive,
		)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return apperr.Conflict("DUPLICATE_LOCATION", "location name already exists")
			}
			return apperr.Internal(err)
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.location.create", EntityType: "hr_location", EntityID: fmt.Sprintf("%d", l.ID),
				CompanyID: &companyID, Actor: actor, After: audit.JSONOf(l), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	return &l, err
}