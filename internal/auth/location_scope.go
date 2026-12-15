package auth

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

const (
	LocationScopeAll      = "all"
	LocationScopePrimary  = "primary"
	LocationScopeSelected = "selected"
)

// RequirePlatformAdmin ensures the caller is an authenticated Mbison Platform Admin.
func RequirePlatformAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, ok := FromContext(r.Context())
		if !ok || !a.IsPlatformAdmin || a.AdminID == uuid.Nil {
			writeErr(w, apperr.Forbidden("PLATFORM_ADMIN_REQUIRED", "platform admin session required"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// AllowedLocationIDs resolves which work_location_id values an HR user can access.
// Returns (nil, true, nil) when LocationScope == 'all'.
func AllowedLocationIDs(ctx context.Context, q db.DBTX, a Actor) (ids []int64, all bool, err error) {
	if a.IsPlatformAdmin || a.LocationScope == "" || a.LocationScope == LocationScopeAll {
		return nil, true, nil
	}
	if a.LocationScope == LocationScopePrimary {
		if a.PrimaryLocationID <= 0 {
			return []int64{}, false, nil
		}
		return []int64{a.PrimaryLocationID}, false, nil
	}
	if a.LocationScope == LocationScopeSelected {
		rows, err := q.Query(ctx, `
			SELECT location_id FROM hr_user_location_access
			WHERE company_id = $1 AND user_id = $2
		`, a.CompanyID, a.UserID)
		if err != nil {
			return nil, false, err
		}
		defer rows.Close()
		out := []int64{}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return nil, false, err
			}
			out = append(out, id)
		}
		if a.PrimaryLocationID > 0 {
			hasPrimary := false
			for _, id := range out {
				if id == a.PrimaryLocationID {
					hasPrimary = true
					break
				}
			}
			if !hasPrimary {
				out = append(out, a.PrimaryLocationID)
			}
		}
		return out, false, rows.Err()
	}
	return []int64{}, false, nil
}

// CanAccessLocation checks if the actor can view/manage a specific work location.
func CanAccessLocation(ctx context.Context, q db.DBTX, a Actor, locID *int64) (bool, error) {
	ids, all, err := AllowedLocationIDs(ctx, q, a)
	if err != nil {
		return false, err
	}
	if all {
		return true, nil
	}
	if locID == nil || *locID <= 0 {
		return false, nil
	}
	for _, id := range ids {
		if id == *locID {
			return true, nil
		}
	}
	return false, nil
}