package oidc

import (
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/homechef/auth-bff/internal/apiclient"
	"github.com/homechef/auth-bff/internal/productregistry"
	"github.com/homechef/auth-bff/internal/session"
)

type fakeAPI struct {
	resp     *apiclient.UpsertUserResponse
	err      error
	captured bool
	lastReq  apiclient.UpsertUserRequest
}

func (f *fakeAPI) UpsertUser(ctx context.Context, req apiclient.UpsertUserRequest) (*apiclient.UpsertUserResponse, error) {
	f.captured = true
	f.lastReq = req
	return f.resp, f.err
}

type fakeSessions struct {
	encoded string
}

func (f *fakeSessions) Encode(*session.Payload) (string, error) { return f.encoded, nil }
func (f *fakeSessions) SetCookie(w http.ResponseWriter, name, v string) {
	if name == "" {
		name = "hc_session"
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: v, Path: "/"})
}
func (f *fakeSessions) MaxAge() time.Duration { return time.Hour }

type recordingStateManager struct {
	state string
	entry StateEntry
	err   error
}

func (s *recordingStateManager) Begin(_ http.ResponseWriter, _ string, entry StateEntry) (string, error) {
	s.entry = entry
	if s.err != nil {
		return "", s.err
	}
	s.state = "recorded-state"
	return s.state, nil
}

func (s *recordingStateManager) Take(http.ResponseWriter, *http.Request, string, string) (StateEntry, bool) {
	return StateEntry{}, false
}

func loadReg(t *testing.T) *productregistry.Registry {
	t.Helper()
	r, err := productregistry.Load("../../homechef-products.yaml")
	require.NoError(t, err)
	return r
}

func newHandlers(t *testing.T, api *fakeAPI) *Handlers {
	stateManager, err := NewBrowserStateManager(stateTestKey(t), false)
	require.NoError(t, err)
	return &Handlers{
		Registry: loadReg(t),
		OAuthByApp: map[string]*oauth2.Config{
			"admin-portal": {
				ClientID:    "test-client",
				Endpoint:    oauth2.Endpoint{AuthURL: "https://example.com/oauth/v2/authorize", TokenURL: "https://example.com/oauth/v2/token"},
				RedirectURL: "http://localhost:5176/auth/callback",
				Scopes:      []string{"openid", "email", "profile"},
			},
		},
		API:          api,
		Sessions:     &fakeSessions{encoded: "sess-blob"},
		StateManager: stateManager,
	}
}

func TestLogin_Redirects_WithPKCE(t *testing.T) {
	h := newHandlers(t, &fakeAPI{})
	r := gin.New()
	h.Register(r)

	req := httptest.NewRequest("GET", "http://admin.fe3dr.com/auth/login", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusFound, w.Code)
	loc := w.Header().Get("Location")
	assert.Contains(t, loc, "https://example.com/oauth/v2/authorize")
	assert.Contains(t, loc, "state=")
	assert.Contains(t, loc, "nonce=")
	assert.Contains(t, loc, "code_challenge=")
	assert.Contains(t, loc, "code_challenge_method=S256")
	// Cognito is a single multi-app instance — the GIP-era tenantId must be gone.
	assert.NotContains(t, loc, "tenantId")
	assert.Contains(t, w.Header().Get("Set-Cookie"), "hc_oidc_")
	assert.Contains(t, w.Header().Get("Set-Cookie"), "HttpOnly")
}

func TestLogin_RegisterScreen_UsesGoogle(t *testing.T) {
	h := newHandlers(t, &fakeAPI{})
	r := gin.New()
	h.Register(r)

	req := httptest.NewRequest("GET", "http://admin.fe3dr.com/auth/login?screen=register", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusFound, w.Code)
	assert.Contains(t, w.Header().Get("Location"), "identity_provider=Google")
}

func TestLogin_StoresPKCEVerifierAndConsentInState(t *testing.T) {
	h := newHandlers(t, &fakeAPI{})
	states := &recordingStateManager{}
	h.StateManager = states
	r := gin.New()
	h.Register(r)

	req := httptest.NewRequest("GET", "http://admin.fe3dr.com/auth/login?marketing_consent=true", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusFound, w.Code)
	assert.NotEmpty(t, states.entry.CodeVerifier, "PKCE verifier must be sealed into state")
	assert.True(t, states.entry.MarketingConsent)
}

func TestLogin_UnknownHost_400(t *testing.T) {
	h := newHandlers(t, &fakeAPI{})
	r := gin.New()
	h.Register(r)
	req := httptest.NewRequest("GET", "http://attacker.example.com/auth/login", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestLogin_DoesNotPersistExternalReturnTo(t *testing.T) {
	h := newHandlers(t, &fakeAPI{})
	states := &recordingStateManager{}
	h.StateManager = states
	r := gin.New()
	h.Register(r)

	req := httptest.NewRequest("GET", "http://admin.fe3dr.com/auth/login?return_to=https%3A%2F%2Fevil.example%2Fsteal", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusFound, w.Code)
	assert.NotEmpty(t, states.state)
	assert.Empty(t, states.entry.ReturnTo, "external redirect targets must never enter OAuth state")
}

func TestLogin_StateManagerFailure_500(t *testing.T) {
	h := newHandlers(t, &fakeAPI{})
	h.StateManager = &recordingStateManager{err: errors.New("random source unavailable")}
	r := gin.New()
	h.Register(r)

	req := httptest.NewRequest("GET", "http://admin.fe3dr.com/auth/login", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "state_failed")
}

func TestSafeReturnTo_RejectsRedirectAmbiguities(t *testing.T) {
	assert.Equal(t, "/orders/123?tab=details", safeReturnTo("/orders/123?tab=details"))
	for _, unsafe := range []string{
		"https://evil.example/steal",
		"//evil.example/steal",
		`/\evil.example/steal`,
		"/%5c%5cevil.example/steal",
		"/orders\r\nLocation: https://evil.example",
	} {
		assert.Empty(t, safeReturnTo(unsafe), "unsafe return_to %q must be discarded", unsafe)
	}
}

func TestCallbackInvariants_RequireMatchingAppAndNonce(t *testing.T) {
	entry := StateEntry{AppName: "admin-portal", Nonce: "expected-nonce"}
	assert.True(t, stateMatchesApp(entry, "admin-portal"))
	assert.False(t, stateMatchesApp(entry, "web"))
	assert.True(t, nonceMatches(entry, "expected-nonce"))
	assert.False(t, nonceMatches(entry, ""))
	assert.False(t, nonceMatches(entry, "attacker-nonce"))
}

// --- issueSession (white-box: the callback path after token verification) ---

func runIssueSession(t *testing.T, h *Handlers, host string, claims map[string]any, entry StateEntry) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "http://"+host+"/auth/callback", nil)
	app, err := h.Registry.ResolveByHost(host)
	require.NoError(t, err)
	h.issueSession(c, app, claims, entry)
	return w
}

// allCookies joins every Set-Cookie header; Get() only returns the first.
func allCookies(w *httptest.ResponseRecorder) string {
	return strings.Join(w.Header().Values("Set-Cookie"), "\n")
}

func adminClaims(verified bool) map[string]any {
	return map[string]any{
		"sub": "z1", "email": "x@y.com", "email_verified": verified,
		"name": "Ada Admin", "picture": "https://example.com/avatar.png",
	}
}

func TestIssueSession_Admin_Happy(t *testing.T) {
	t.Setenv("HOMECHEF_ADMIN_ALLOWED_EMAILS", "x@y.com")
	api := &fakeAPI{resp: &apiclient.UpsertUserResponse{UserID: "u1"}}
	h := newHandlers(t, api)

	w := runIssueSession(t, h, "admin.fe3dr.com", adminClaims(true), StateEntry{})

	require.Equal(t, http.StatusFound, w.Code, w.Body.String())
	// Session cookie must be the admin app's own name, not the shared hc_session.
	assert.Contains(t, allCookies(w), "hc_admin_session=sess-blob")
	assert.Equal(t, "cognito:internal", api.lastReq.Provider)
	assert.Equal(t, "z1", api.lastReq.Subject)
	assert.Equal(t, "internal", api.lastReq.AuthPool)
	assert.Equal(t, "Ada Admin", api.lastReq.Name)
	assert.Equal(t, "https://example.com/avatar.png", api.lastReq.Avatar)
	assert.True(t, api.lastReq.EmailVerified)
}

func TestIssueSession_AdminEmailNotInAllowlist_403(t *testing.T) {
	t.Setenv("HOMECHEF_ADMIN_ALLOWED_EMAILS", "allowed@fe3dr.com")
	api := &fakeAPI{resp: &apiclient.UpsertUserResponse{UserID: "u1"}}
	h := newHandlers(t, api)

	w := runIssueSession(t, h, "admin.fe3dr.com", adminClaims(true), StateEntry{})

	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "email_not_allowed")
	assert.False(t, api.captured, "a denied admin must never be upserted")
}

func TestIssueSession_AdminUnverifiedEmail_Denied(t *testing.T) {
	t.Setenv("HOMECHEF_ADMIN_ALLOWED_EMAILS", "x@y.com")
	api := &fakeAPI{resp: &apiclient.UpsertUserResponse{UserID: "u1"}}
	h := newHandlers(t, api)

	w := runIssueSession(t, h, "admin.fe3dr.com", adminClaims(false), StateEntry{})

	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "email_not_verified")
	assert.False(t, api.captured, "an unverified admin identity must never be upserted")
}

func TestIssueSession_AdminAllowlistUnset_Denied(t *testing.T) {
	// Fail-closed: an unconfigured allowlist must DENY admin login. The k8s
	// secret is mounted optional and the mesh does not strip X-User-* headers,
	// so a missing allowlist would otherwise hand admin to any verified email.
	t.Setenv("HOMECHEF_ADMIN_ALLOWED_EMAILS", "")
	api := &fakeAPI{resp: &apiclient.UpsertUserResponse{UserID: "u1"}}
	h := newHandlers(t, api)

	w := runIssueSession(t, h, "admin.fe3dr.com", adminClaims(true), StateEntry{})

	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "email_not_allowed")
	assert.False(t, api.captured)
}

func TestIssueSession_AdminAllowlist_CaseInsensitive(t *testing.T) {
	t.Setenv("HOMECHEF_ADMIN_ALLOWED_EMAILS", " X@Y.com , other@fe3dr.com ")
	api := &fakeAPI{resp: &apiclient.UpsertUserResponse{UserID: "u1"}}
	h := newHandlers(t, api)

	w := runIssueSession(t, h, "admin.fe3dr.com", adminClaims(true), StateEntry{})

	require.Equal(t, http.StatusFound, w.Code, w.Body.String())
}

func TestIssueSession_Customer_NoAllowlistNeeded(t *testing.T) {
	t.Setenv("HOMECHEF_ADMIN_ALLOWED_EMAILS", "")
	api := &fakeAPI{resp: &apiclient.UpsertUserResponse{UserID: "u1"}}
	h := newHandlers(t, api)

	claims := map[string]any{"sub": "z2", "email": "cust@example.com", "email_verified": true}
	w := runIssueSession(t, h, "fe3dr.com", claims, StateEntry{MarketingConsent: true})

	require.Equal(t, http.StatusFound, w.Code, w.Body.String())
	assert.Contains(t, allCookies(w), "hc_session=sess-blob")
	assert.Equal(t, "customer", api.lastReq.AuthPool)
	assert.True(t, api.lastReq.MarketingConsent, "DPDP consent captured at login must reach the API")
}

func TestIssueSession_ReturnToOverridesPostLoginURL(t *testing.T) {
	api := &fakeAPI{resp: &apiclient.UpsertUserResponse{UserID: "u1"}}
	h := newHandlers(t, api)

	claims := map[string]any{"sub": "z2", "email": "cust@example.com", "email_verified": true}
	w := runIssueSession(t, h, "fe3dr.com", claims, StateEntry{ReturnTo: "/orders/42"})

	require.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/orders/42", w.Header().Get("Location"))
}

func TestCognitoLoginSelectsGoogleWithoutPasswordRegistration(t *testing.T) {
	h := newHandlers(t, &fakeAPI{})
	router := gin.New()
	h.Register(router)
	request := httptest.NewRequest("GET", "http://admin.fe3dr.com/auth/login?screen=register", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusFound, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "identity_provider=Google")
	assert.NotContains(t, response.Header().Get("Location"), "prompt=create")
}

func TestCognitoCustomerSessionsEnforceVerifiedAllowlistedIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, email       string
		verified, allowed bool
	}{
		{"allowed", "samyak.rout@gmail.com", true, true},
		{"unlisted", "other@gmail.com", true, false},
		{"unverified", "samyak.rout@gmail.com", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOMECHEF_DEVELOPMENT_ALLOWED_EMAILS", "samyak.rout@gmail.com,mahesh.sangawar@gmail.com")
			api := &fakeAPI{resp: &apiclient.UpsertUserResponse{UserID: "u1"}}
			h := newHandlers(t, api)
			app, err := h.Registry.ResolveByHost("fe3dr.com")
			require.NoError(t, err)
			app.AllowedEmailsEnv = "HOMECHEF_DEVELOPMENT_ALLOWED_EMAILS"
			response := runIssueSession(t, h, "fe3dr.com", map[string]any{"sub": "google-user", "email": tc.email, "email_verified": tc.verified}, StateEntry{})
			if tc.allowed {
				require.Equal(t, http.StatusFound, response.Code)
				assert.Equal(t, "cognito:customer", api.lastReq.Provider)
			} else {
				assert.Equal(t, http.StatusForbidden, response.Code)
				assert.False(t, api.captured, "a rejected identity must not create an application user")
				assert.Empty(t, response.Header().Values("Set-Cookie"))
			}
		})
	}
}

func TestCognitoLoginKeepsCallbackAndStateOnRequestedRegisteredHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "products.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"products":[{"apps":[{"name":"admin-portal","hosts":["admin.example.test","api.example.test"],"authContext":"internal","callbackPath":"/auth/callback"}]}]}`), 0600))
	reg, err := productregistry.Load(path)
	require.NoError(t, err)
	h := newHandlers(t, &fakeAPI{})
	h.Registry = reg
	h.OAuthByApp["admin-portal"].RedirectURL = "https://admin.example.test/auth/callback"
	router := gin.New()
	h.Register(router)
	for _, host := range []string{"api.example.test", "admin.example.test"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "https://"+host+"/auth/login", nil))
		require.Equal(t, http.StatusFound, w.Code)
		target, err := url.Parse(w.Header().Get("Location"))
		require.NoError(t, err)
		require.Equal(t, "https://"+host+"/auth/callback", target.Query().Get("redirect_uri"))
		require.Equal(t, "https://admin.example.test/auth/callback", h.OAuthByApp["admin-portal"].RedirectURL)
	}
}

func TestLoginCallbackBrowserCookiePath(t *testing.T) {
	for _, prefix := range []string{"/bff", ""} {
		t.Run("public"+prefix, func(t *testing.T) {
			const origin = "https://vendors.fe3dr.com"
			callback := prefix + "/auth/callback"
			path := filepath.Join(t.TempDir(), "products.json")
			require.NoError(t, os.WriteFile(path, []byte(`{"products":[{"apps":[{"name":"vendor","hosts":["vendors.fe3dr.com"],"callbackPath":"`+callback+`"}]}]}`), 0600))
			h := newHandlers(t, &fakeAPI{})
			var err error
			h.Registry, err = productregistry.Load(path)
			require.NoError(t, err)
			h.StateManager, err = NewBrowserStateManager(stateTestKey(t), true)
			require.NoError(t, err)
			h.OAuthByApp["vendor"] = h.OAuthByApp["admin-portal"]
			h.OAuthByApp["vendor"].RedirectURL = origin + callback
			router := gin.New()
			h.Register(router)
			login := httptest.NewRecorder()
			router.ServeHTTP(login, httptest.NewRequest("GET", origin+"/auth/login", nil))
			require.Equal(t, http.StatusFound, login.Code)
			target, err := login.Result().Location()
			require.NoError(t, err)
			publicURL, err := url.Parse(target.Query().Get("redirect_uri"))
			require.NoError(t, err)
			require.Equal(t, origin+callback, publicURL.String())
			jar, err := cookiejar.New(nil)
			require.NoError(t, err)
			start, err := url.Parse(origin + prefix + "/auth/login")
			require.NoError(t, err)
			jar.SetCookies(start, login.Result().Cookies())
			require.Empty(t, jar.Cookies(start))
			require.Len(t, jar.Cookies(publicURL), 1)
			// The load balancer removes /bff after the browser chooses cookies.
			visit := func() *httptest.ResponseRecorder {
				req := httptest.NewRequest("GET", origin+"/auth/callback?state="+target.Query().Get("state"), nil)
				for _, cookie := range jar.Cookies(publicURL) {
					req.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				jar.SetCookies(publicURL, w.Result().Cookies())
				return w
			}
			// No external provider in this fixture. A valid state reaches configuration lookup.
			require.Contains(t, visit().Body.String(), "no_oauth_config")
			require.Empty(t, jar.Cookies(publicURL))
			require.Contains(t, visit().Body.String(), "bad_state")
		})
	}
}
