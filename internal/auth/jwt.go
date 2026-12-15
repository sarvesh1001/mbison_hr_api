package auth

import (
	"context"
	"errors"
	"slices"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type Actor struct {
	IsPlatformAdmin   bool
	AdminID           uuid.UUID
	UserID            uuid.UUID
	CompanyID         int64
	CompanyUUID       uuid.UUID
	Username          string
	RoleName          string
	RoleType          int
	Mask              Mask
	DeviceID          string
	JTI               string
	PrimaryLocationID int64
	LocationScope     string
	IsCompanyOwner    bool
}

type actorCtxKey struct{}

func WithActor(ctx context.Context, a Actor) context.Context { return context.WithValue(ctx, actorCtxKey{}, a) }
func FromContext(ctx context.Context) (Actor, bool)           { a, ok := ctx.Value(actorCtxKey{}).(Actor); return a, ok }
func MustFromContext(ctx context.Context) Actor {
	a, ok := FromContext(ctx)
	if !ok {
		panic("auth: missing actor")
	}
	return a
}

type Claims struct {
	AppCode           string `json:"app,omitempty"`
	SessionType       string `json:"session_type"`
	ActorID           string `json:"actor_id"`
	Username          string `json:"username"`
	RoleName          string `json:"role_name"`
	RoleType          int    `json:"role_type,omitempty"`
	CompanyID         int64  `json:"company_id,omitempty"`
	CompanyUUID       string `json:"company_uuid,omitempty"`
	DeviceID          string `json:"device_id"`
	Mask              uint64 `json:"mask"`
	PrimaryLocationID int64  `json:"primary_location_id,omitempty"`
	LocationScope     string `json:"location_scope,omitempty"`
	IsCompanyOwner    bool   `json:"is_company_owner,omitempty"`
	jwt.RegisteredClaims
}

type JWTVerifier struct {
	secret         []byte
	allowedIssuers map[string]bool
}

func NewJWTVerifier(secret string, allowedIssuers []string) (*JWTVerifier, error) {
	if secret == "" {
		return nil, errors.New("JWT_SECRET required")
	}
	iss := map[string]bool{"mbison-auth": true}
	for _, i := range allowedIssuers {
		if i != "" {
			iss[i] = true
		}
	}
	return &JWTVerifier{secret: []byte(secret), allowedIssuers: iss}, nil
}

func (v *JWTVerifier) VerifyHRToken(tokenStr string) (Actor, error) {
	if tokenStr == "" {
		return Actor{}, errors.New("empty token")
	}
	tok, err := jwt.ParseWithClaims(
		tokenStr,
		&Claims{},
		func(t *jwt.Token) (any, error) { return v.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !tok.Valid {
		return Actor{}, errors.New("invalid token")
	}
	c, ok := tok.Claims.(*Claims)
	if !ok || !v.allowedIssuers[c.Issuer] {
		return Actor{}, errors.New("invalid issuer")
	}
	// CRITICAL: Prevent Store/Invoice JWTs from ever being replayed against HR!
	if c.SessionType == "company_user" {
		if c.AppCode != "hr" && !slices.Contains(c.Audience, "hr") {
			return Actor{}, errors.New("token not scoped for hr")
		}
	}

	actorID, err := uuid.Parse(c.ActorID)
	if err != nil {
		return Actor{}, errors.New("invalid actor_id")
	}

	a := Actor{
		Username:          c.Username,
		RoleName:          c.RoleName,
		RoleType:          c.RoleType,
		Mask:              Mask(c.Mask),
		DeviceID:          c.DeviceID,
		JTI:               c.ID,
		PrimaryLocationID: c.PrimaryLocationID,
		LocationScope:     c.LocationScope,
		IsCompanyOwner:    c.IsCompanyOwner,
	}
	if c.SessionType == "platform_admin" {
		a.IsPlatformAdmin = true
		a.AdminID = actorID
		return a, nil
	}
	cu, err := uuid.Parse(c.CompanyUUID)
	if err != nil || c.CompanyID <= 0 {
		return Actor{}, errors.New("invalid company claims")
	}
	a.UserID = actorID
	a.CompanyID = c.CompanyID
	a.CompanyUUID = cu
	return a, nil
}