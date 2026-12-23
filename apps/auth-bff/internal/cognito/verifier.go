// Package cognito verifies user pool ID tokens.
package cognito

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/coreos/go-oidc/v3/oidc"
)

type Config struct {
	Issuer          string
	ClientID        string
	AndroidClientID string
	// HTTPClient overrides the discovery/JWKS client (tests).
	HTTPClient *http.Client
}

type VerifiedToken struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
	Claims        map[string]any
}

type Verifier struct {
	verifier *oidc.IDTokenVerifier
	android  *oidc.IDTokenVerifier
}

func New(ctx context.Context, cfg Config) (*Verifier, error) {
	if cfg.Issuer == "" || cfg.ClientID == "" {
		return nil, errors.New("cognito verifier requires Issuer and ClientID")
	}
	if cfg.HTTPClient != nil {
		ctx = oidc.ClientContext(ctx, cfg.HTTPClient)
	}
	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("cognito discovery for %s: %w", cfg.Issuer, err)
	}
	newVerifier := func(id string) *oidc.IDTokenVerifier {
		return provider.Verifier(&oidc.Config{ClientID: id, SupportedSigningAlgs: []string{oidc.RS256}})
	}
	v := &Verifier{verifier: newVerifier(cfg.ClientID)}
	if cfg.AndroidClientID != "" {
		if cfg.AndroidClientID == cfg.ClientID {
			return nil, errors.New("mobile clients must be distinct")
		}
		v.android = newVerifier(cfg.AndroidClientID)
	}
	return v, nil
}

// Verify checks signature, issuer, expiry and audience, and extracts the
// standard profile claims.
func (v *Verifier) Verify(ctx context.Context, raw string) (*VerifiedToken, error) {
	idt, err := v.verifier.Verify(ctx, raw)
	android := err != nil && v.android != nil
	if android {
		idt, err = v.android.Verify(ctx, raw)
	}
	if err != nil {
		return nil, err
	}

	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return nil, fmt.Errorf("decode claims: %w", err)
	}
	if claims["token_use"] != "id" || idt.Subject == "" {
		return nil, errors.New("invalid Cognito ID token")
	}
	if !allowedProvider(claims["identities"], android) {
		return nil, errors.New("unsupported identity provider for this client")
	}
	tok := &VerifiedToken{Subject: idt.Subject, Claims: claims}
	tok.Email, _ = claims["email"].(string)
	tok.Name, _ = claims["name"].(string)
	tok.Picture, _ = claims["picture"].(string)
	tok.EmailVerified, _ = claims["email_verified"].(bool)
	return tok, nil
}

// Reject ambiguous linked accounts instead of guessing which identity signed in.
func allowedProvider(raw any, android bool) bool {
	identities, ok := raw.([]any)
	if !ok || len(identities) != 1 {
		return false
	}
	identity, _ := identities[0].(map[string]any)
	provider, _ := identity["providerName"].(string)
	return provider == "Google" || (!android && provider == "SignInWithApple")
}
