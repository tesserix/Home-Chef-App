package autologin

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/homechef/auth-bff/internal/apiclient"
	"github.com/homechef/auth-bff/internal/cognito"
	"github.com/homechef/auth-bff/internal/identity"
	"github.com/homechef/auth-bff/internal/productregistry"
	"github.com/homechef/auth-bff/internal/session"
)

// TokenVerifier is the surface of *cognito.Verifier we need. Defined as an
// interface for testability.
type TokenVerifier interface {
	Verify(ctx context.Context, raw string) (*cognito.VerifiedToken, error)
}

// APIClient is the surface of *apiclient.Client we need.
type APIClient interface {
	UpsertUser(ctx context.Context, req apiclient.UpsertUserRequest) (*apiclient.UpsertUserResponse, error)
}

// SessionManager is the surface of *session.Manager we need.
type SessionManager interface {
	Encode(*session.Payload) (string, error)
	MaxAge() time.Duration
}

type Deps struct {
	Verifier         TokenVerifier
	AdminVerifier    TokenVerifier
	VendorVerifier   TokenVerifier
	DeliveryVerifier TokenVerifier
	Sessions         SessionManager
	Registry         *productregistry.Registry
	API              APIClient
}

type Request struct {
	IDToken string `json:"id_token" binding:"required"`
	// Pool is the auth pool the app signs into (customer/business/internal),
	// validated against the registry's mobilePoolAllowlist. It replaces the
	// GIP-era expected_tenant_id.
	Pool string `json:"pool" binding:"required"`
	// Device metadata forwarded to apps/api's device registry (#1164).
	DeviceID    string `json:"device_id"`
	Platform    string `json:"platform"`
	DeviceLabel string `json:"device_label"`
	AppVersion  string `json:"app_version"`
	// IP is filled from the connection by the handler, never from the body.
	IP string `json:"-"`
}

type Response struct {
	SessionToken string `json:"session_token"`
	ExpiresAt    int64  `json:"expires_at"`
	User         User   `json:"user"`
}

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
	Pool  string `json:"pool"`
}

var (
	ErrPoolNotAllowed  = errors.New("pool not allowed for mobile")
	ErrTokenInvalid    = errors.New("id_token invalid")
	ErrEmailNotAllowed = errors.New("email not allowed for admin")
)

func (d *Deps) AutoLogin(ctx context.Context, req Request) (*Response, error) {
	if !d.Registry.IsMobilePoolAllowed(req.Pool) {
		return nil, ErrPoolNotAllowed
	}
	verifier := d.Verifier
	switch req.Pool {
	case "internal":
		verifier = d.AdminVerifier
	case "business":
		verifier = d.VendorVerifier
	case "delivery":
		verifier = d.DeliveryVerifier
	}
	if verifier == nil {
		return nil, ErrPoolNotAllowed
	}
	tok, err := verifier.Verify(ctx, req.IDToken)
	if err != nil {
		return nil, ErrTokenInvalid
	}
	pool := req.Pool
	role := defaultRoleForPool(pool)
	if r, ok := tok.Claims["role"].(string); ok && pool == "business" && r == "delivery" {
		role = r
	}
	// Admin allowlist enforcement (security). Mirror the OIDC web path: for
	// internal/admin logins the verified email must be in the app's allowlist.
	// FAIL-CLOSED: deny when the allowlist is unconfigured, when the email isn't
	// on it, or when the pool has no registered app (no allowlist to check).
	// A missing allowlist must never grant admin — the mesh does not strip
	// X-User-* headers, so this gate is the sole defense.
	app := d.Registry.ResolveByPool(pool)
	if !tok.EmailVerified {
		return nil, ErrEmailNotAllowed
	}
	if (app != nil && app.AllowedEmailsEnv != "") || pool == "internal" || role == "admin" {
		if app == nil {
			log.Printf("autologin: no app registered for pool %q — denying admin login for %q", pool, tok.Email)
			return nil, ErrEmailNotAllowed
		}
		if allowed, configured := app.IsEmailAllowed(tok.Email); !configured || !allowed {
			if !configured {
				log.Printf("autologin: admin allowlist %s unconfigured — denying admin login for %q (set the env to enable admin access)", app.AllowedEmailsEnv, tok.Email)
			} else {
				log.Printf("autologin: rejected admin login for %q — not in %s allowlist", tok.Email, app.AllowedEmailsEnv)
			}
			return nil, ErrEmailNotAllowed
		}
		if !tok.EmailVerified {
			log.Printf("autologin: rejected admin login for %q — email is not verified", tok.Email)
			return nil, ErrEmailNotAllowed
		}
	}
	upsert, err := d.API.UpsertUser(ctx, apiclient.UpsertUserRequest{
		Provider:      identity.ProviderKey(pool),
		Subject:       tok.Subject,
		AuthPool:      pool,
		Email:         tok.Email,
		Name:          tok.Name,
		Avatar:        tok.Picture,
		EmailVerified: tok.EmailVerified,
		Role:          role,
		DeviceID:      req.DeviceID,
		Platform:      req.Platform,
		DeviceLabel:   req.DeviceLabel,
		AppVersion:    req.AppVersion,
		IP:            req.IP,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	exp := now.Add(d.Sessions.MaxAge())
	payload := &session.Payload{
		UID:       upsert.UserID,
		Email:     tok.Email,
		Pool:      pool,
		Role:      role,
		IssuedAt:  now.Unix(),
		ExpiresAt: exp.Unix(),
	}
	enc, err := d.Sessions.Encode(payload)
	if err != nil {
		return nil, err
	}
	return &Response{
		SessionToken: enc,
		ExpiresAt:    exp.Unix(),
		User: User{
			ID:    upsert.UserID,
			Email: tok.Email,
			Role:  role,
			Pool:  pool,
		},
	}, nil
}

func defaultRoleForPool(pool string) string {
	switch pool {
	case "customer":
		return "customer"
	case "business":
		// Business pool default. The Go API's UserRole enum uses "chef"
		// (the catering operator) rather than "vendor"; a request can
		// still override via the role claim (e.g., "delivery").
		return "chef"
	case "delivery":
		return "delivery"
	case "internal":
		return "admin"
	default:
		return ""
	}
}
