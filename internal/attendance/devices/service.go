package devices

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type devCtxKey struct{}

func DeviceFromContext(ctx context.Context) (DeviceContext, bool) {
	d, ok := ctx.Value(devCtxKey{}).(DeviceContext)
	return d, ok
}

type Service struct {
	db    *db.Client
	repo  *Repository
	audit *audit.Service
}

func NewService(dbClient *db.Client, auditSvc *audit.Service) *Service {
	return &Service{
		db:    dbClient,
		repo:  NewRepository(),
		audit: auditSvc,
	}
}

func (s *Service) ListDevices(ctx context.Context, actor auth.Actor) ([]Device, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []Device{}, nil
	}
	items, err := s.repo.List(ctx, s.db.ReadDBTX(), actor.CompanyID, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) RegisterDevice(ctx context.Context, actor auth.Actor, req RegisterDeviceRequest, meta RequestMeta) (*Device, error) {
	devID := strings.TrimSpace(req.DeviceID)
	if devID == "" {
		devID = "dev_" + uuid.NewString()[:12]
	}
	name := strings.TrimSpace(req.DeviceName)
	src := strings.TrimSpace(req.SourceType)
	if name == "" || !isValidSourceType(src) {
		return nil, ErrInvalidDeviceInput
	}

	in := Device{
		DeviceID:       devID,
		CompanyID:      actor.CompanyID,
		WorkLocationID: req.WorkLocationID,
		SourceType:     src,
		DeviceName:     name,
		SerialNumber:   trimOptStr(req.SerialNumber),
		Manufacturer:   trimOptStr(req.Manufacturer),
		Model:          trimOptStr(req.Model),
	}

	var created *Device
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, in.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this work location")
		}

		var err error
		created, err = s.repo.InsertInTx(ctx, tx, in)
		if err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.device.register",
				EntityType: "attendance_device",
				EntityID:   created.DeviceID,
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After:      audit.JSONOf(created),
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
	return created, nil
}

func (s *Service) UpdateDevice(ctx context.Context, actor auth.Actor, deviceID string, req UpdateDeviceRequest, meta RequestMeta) (*Device, error) {
	var updated *Device
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetByID(ctx, tx, actor.CompanyID, deviceID)
		if err != nil {
			return err
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, before.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this device's location")
		}

		next := *before
		if req.DeviceName != nil {
			n := strings.TrimSpace(*req.DeviceName)
			if n == "" {
				return ErrInvalidDeviceInput
			}
			next.DeviceName = n
		}
		if req.SourceType != nil {
			st := strings.TrimSpace(*req.SourceType)
			if !isValidSourceType(st) {
				return ErrInvalidDeviceInput
			}
			next.SourceType = st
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

		if req.SerialNumber != nil {
			next.SerialNumber = trimOptStr(req.SerialNumber)
		}
		if req.Manufacturer != nil {
			next.Manufacturer = trimOptStr(req.Manufacturer)
		}
		if req.Model != nil {
			next.Model = trimOptStr(req.Model)
		}
		if req.IsActive != nil {
			next.IsActive = *req.IsActive
		}
		if req.IsTrusted != nil {
			next.IsTrusted = *req.IsTrusted
		}

		updated, err = s.repo.UpdateInTx(ctx, tx, next)
		if err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.device.update",
				EntityType: "attendance_device",
				EntityID:   updated.DeviceID,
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

func (s *Service) IssueToken(ctx context.Context, actor auth.Actor, deviceID string, meta RequestMeta) (string, error) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	rawToken := "mbd_" + hex.EncodeToString(b)
	sum := sha256.Sum256([]byte(rawToken))
	hash := hex.EncodeToString(sum[:])

	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		dev, err := s.repo.GetByID(ctx, tx, actor.CompanyID, deviceID)
		if err != nil {
			return err
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, dev.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this device's location")
		}
		if !dev.IsActive {
			return ErrDeviceNotFound
		}
		if err := s.repo.InsertTokenInTx(ctx, tx, actor.CompanyID, deviceID, hash); err != nil {
			return apperr.Internal(err)
		}
		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.device.issue_token",
				EntityType: "attendance_device",
				EntityID:   deviceID,
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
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
		return "", err
	}
	return rawToken, nil
}

func (s *Service) RevokeTokens(ctx context.Context, actor auth.Actor, deviceID string, meta RequestMeta) (int64, error) {
	var count int64
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		dev, err := s.repo.GetByID(ctx, tx, actor.CompanyID, deviceID)
		if err != nil {
			return err
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, dev.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this device's location")
		}
		count, err = s.repo.RevokeAllTokensInTx(ctx, tx, actor.CompanyID, deviceID)
		if err != nil {
			return apperr.Internal(err)
		}
		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.device.revoke_tokens",
				EntityType: "attendance_device",
				EntityID:   deviceID,
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After:      audit.JSONOf(map[string]int64{"revoked_count": count}),
				DeviceID:   actor.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}
		return nil
	})
	return count, err
}

func (s *Service) ResolveBySerial(ctx context.Context, serial string) (*Device, error) {
	return s.repo.ResolveBySerial(ctx, s.db.ReadDBTX(), serial)
}

func (s *Service) TouchLastSeen(ctx context.Context, deviceID, ip string) {
	s.repo.TouchLastSeen(ctx, s.db.DBTX(), deviceID, ip)
}

func (s *Service) AuthenticateDevice(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(r.Header.Get("X-Device-Token"))
		if raw == "" {
			hdr := r.Header.Get("Authorization")
			if strings.HasPrefix(hdr, "Bearer ") {
				raw = strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
			}
		}
		if raw == "" {
			writeDevErr(w, ErrMissingDeviceToken)
			return
		}
		sum := sha256.Sum256([]byte(raw))
		hash := hex.EncodeToString(sum[:])

		dc, err := s.repo.AuthenticateByHash(r.Context(), s.db.ReadDBTX(), hash)
		if err != nil {
			writeDevErr(w, ErrInvalidDeviceToken)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), devCtxKey{}, dc)))
	})
}

func isValidSourceType(s string) bool {
	switch s {
	case "android_kiosk", "usb_fingerprint", "adms_push", "local_agent":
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

func writeDevErr(w http.ResponseWriter, err *apperr.AppError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false,
		"error":   map[string]any{"code": err.Code, "message": err.Message},
	})
}