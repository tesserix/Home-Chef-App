package routes

import (
	"context"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/handlers"
	"github.com/homechef/api/internal/markets"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

// bffAuth returns a fresh BFFAuth middleware configured with the loaded HMAC
// key and freshness window pulled from config. Called from each route group
// so the closure captures the key once at boot.
func bffAuth(key []byte, window time.Duration) gin.HandlerFunc {
	return middleware.BFFAuth(middleware.BFFAuthConfig{
		HMACKey:       key,
		Window:        window,
		BFFSessionURL: config.AppConfig.BFFSessionURL,
	})
}

// bffAuthOptional is the optional-auth counterpart to bffAuth — used for
// surfaces that render publicly but enrich the response when a signed
// identity is attached (chef listings, ChefBook).
func bffAuthOptional(key []byte, window time.Duration) gin.HandlerFunc {
	return middleware.BFFAuthOptional(middleware.BFFAuthConfig{
		HMACKey:       key,
		Window:        window,
		BFFSessionURL: config.AppConfig.BFFSessionURL,
	})
}

// bffIdentify resolves (but does not enforce) the caller's identity. Registered
// on the /api/v1 group ahead of the rate limiter so per-user budgets can key by
// user; enforcement stays with bffAuth on the protected subgroups.
func bffIdentify(key []byte, window time.Duration) gin.HandlerFunc {
	return middleware.BFFIdentify(middleware.BFFAuthConfig{
		HMACKey:       key,
		Window:        window,
		BFFSessionURL: config.AppConfig.BFFSessionURL,
	})
}

// allowedOrigins resolves the CORS allowlist. In production we ONLY trust the
// CORS_ORIGINS env var (comma-separated, https only — matches what argocd
// passes through to the helm chart). In dev we keep the localhost origins
// so the SPAs can hit the API directly.
func allowedOrigins() []string {
	if env := os.Getenv("CORS_ORIGINS"); env != "" {
		var out []string
		for o := range strings.SplitSeq(env, ",") {
			o = strings.TrimSpace(o)
			if validAllowedOrigin(o) {
				out = append(out, o)
			}
		}
		return out
	}
	if config.IsProduction() {
		// Production fallback — explicit, fixed list. No localhost. No wildcards.
		return []string{
			"https://fe3dr.com",
			"https://www.fe3dr.com",
			"https://vendors.fe3dr.com",
			"https://admin.fe3dr.com",
			"https://auth.fe3dr.com",
			"https://delivery.fe3dr.com",
		}
	}
	// Dev / staging
	return []string{
		"http://localhost:5173",
		"http://localhost:3000",
		"https://fe3dr.com",
		"https://www.fe3dr.com",
		"https://vendors.fe3dr.com",
		"https://admin.fe3dr.com",
		"https://auth.fe3dr.com",
		"https://delivery.fe3dr.com",
	}
}

func validAllowedOrigin(origin string) bool {
	if origin == "" || origin == "*" || strings.Contains(origin, "*") {
		return false
	}
	u, err := url.ParseRequestURI(origin)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
		return false
	}
	if config.IsProduction() {
		return u.Scheme == "https"
	}
	if u.Scheme == "https" {
		return true
	}
	host := strings.ToLower(u.Hostname())
	return u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
}

func corsConfiguration() cors.Config {
	corsConfig := cors.DefaultConfig()
	corsConfig.AllowOrigins = allowedOrigins()
	corsConfig.AllowMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}
	corsConfig.AllowHeaders = []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Auth-Token", "X-Request-ID", "Stripe-Signature", "x-webhook-signature", "x-webhook-timestamp", "x-jwt-claim-sub", "x-jwt-claim-tenant-id", "x-jwt-claim-tenant-slug", "x-jwt-claim-email", "x-jwt-claim-name", "x-jwt-claim-given-name", "x-jwt-claim-family-name"}
	corsConfig.ExposeHeaders = []string{"X-Request-ID", "Retry-After"}
	corsConfig.AllowCredentials = true
	corsConfig.MaxAge = 600
	return corsConfig
}

func SetupRouter() *gin.Engine {
	// Set Gin mode
	if config.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	// gin.New() (not Default) so we own the middleware chain: gin's text
	// logger is replaced by middleware.RequestLogger (structured JSON), and
	// gin.Recovery stays as the outermost panic backstop.
	r := gin.New()
	r.Use(gin.RecoveryWithWriter(nil))
	r.Use(middleware.BodyLimit(64 << 20))

	// Trust only proxies on the loopback / private mesh addresses so c.ClientIP()
	// can't be spoofed by an upstream client.
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"})

	// Correlation ID first — mints/propagates X-Request-ID so every
	// downstream log line, trace span, and audit row shares one id.
	r.Use(middleware.RequestID())

	// OpenTelemetry span per request (extracts inbound traceparent), then
	// bridge the trace id into the logging/audit context. No-ops cleanly
	// when tracing is disabled (no GCP project / creds).
	// Never attach raw request metadata to onboarding traces or error reports.
	traceable := func(c *gin.Context) bool {
		path := c.FullPath()
		if path == "" {
			return false
		}
		for _, segment := range []string{"/chef/", "/customer/", "/driver/", "/delivery/", "/admin/", "/auth/", "/users/", "/profile", "/onboarding"} {
			if strings.Contains(path, segment) {
				return false
			}
		}
		return true
	}
	r.Use(otelgin.Middleware("homechef-api", otelgin.WithGinFilter(traceable)))
	r.Use(middleware.TraceContext())

	// Structured access log (JSON) carrying the correlation id + trace id.
	r.Use(middleware.RequestLogger())

	// Sentry — recovers panics + tags them onto the per-request Hub so
	// handlers can attach user context. Comes before the business
	// middleware so anything that panics downstream lands in Sentry.
	// No-ops cleanly when SENTRY_DSN_API is unset.
	report := services.SentryGinMiddleware()
	r.Use(func(c *gin.Context) {
		if traceable(c) {
			report(c)
		} else {
			c.Next()
		}
	})

	// Prometheus metrics middleware
	r.Use(middleware.PrometheusMiddleware())

	// Defense-in-depth security headers on every response.
	r.Use(middleware.SecurityHeaders())

	// CORS configuration — allowlist driven by env in prod; never wildcards
	// because AllowCredentials=true requires a specific origin.
	r.Use(cors.New(corsConfiguration()))
	if config.AppConfig.StorageProvider == "s3" {
		r.GET("/assets/*path", handlers.PublicStorageAsset)
	}

	// Shared HMAC key for verifying BFF-signed identity headers. Loaded once
	// at config.Load() so the same []byte is captured by every protected
	// route group; the matching value is wired into apps/auth-bff via the
	// same k8s ExternalSecret.
	bffKey := config.AppConfig.BFFInternalHMACKey
	bffWindow := config.AppConfig.BFFAuthTSWindow

	// Initialize handlers. Note: the legacy AuthHandler was removed in the
	// GIP migration (Task 2.6) — all auth flows now live in apps/auth-bff.
	chefHandler := handlers.NewChefHandler()
	chefEarningsHandler := handlers.NewChefEarningsHandler()
	chefStatementsHandler := handlers.NewChefStatementsHandler()
	chefTaxHandler := handlers.NewChefTaxHandler()
	chefExpensesHandler := handlers.NewChefExpensesHandler()
	adminChefExpensesHandler := handlers.NewAdminChefExpensesHandler()
	chefRefundsHandler := handlers.NewChefRefundsHandler()
	chefAvailabilityHandler := handlers.NewChefAvailabilityHandler()
	orderHandler := handlers.NewOrderHandler()
	healthHandler := handlers.NewHealthHandler()
	uploadHandler := handlers.NewUploadHandler()
	emailOTPHandler := handlers.NewEmailOTPHandler()
	mfaHandler := handlers.NewMFAHandler()
	menuHandler := handlers.NewMenuHandler()
	locationHandler := handlers.NewLocationHandler()
	reviewHandler := handlers.NewReviewHandler()
	favoriteHandler := handlers.NewFavoriteHandler()
	chefAudienceHandler := handlers.NewChefAudienceHandler()
	customerHandler := handlers.NewCustomerHandler()
	addressHandler := handlers.NewAddressHandler()
	preferenceHandler := handlers.NewPreferenceHandler()
	dietaryHandler := handlers.NewDietaryHandler()
	currencyHandler := handlers.NewCurrencyHandler()
	adminHandler := handlers.NewAdminHandler()
	testModeHandler := handlers.NewTestModeHandler()
	passwordResetHandler := handlers.NewPasswordResetHandler()
	approvalHandler := handlers.NewApprovalHandler()
	notificationHandler := handlers.NewNotificationHandler()
	walletHandler := handlers.NewWalletHandler()
	loyaltyHandler := handlers.NewLoyaltyHandler()
	referralHandler := handlers.NewReferralHandler()
	winbackHandler := handlers.NewWinbackHandler()
	orderIssueHandler := handlers.NewOrderIssueHandler()
	payoutHoldHandler := handlers.NewPayoutHoldHandler()
	adminPayoutHandler := handlers.NewAdminPayoutHandler()
	deliveryHandler := handlers.NewDeliveryHandler()
	staffHandler := handlers.NewStaffHandler()
	subscriptionHandler := handlers.NewSubscriptionHandler()
	mealSubHandler := handlers.NewMealSubscriptionHandler()
	paymentHandler := handlers.NewPaymentHandler()
	tipHandler := handlers.NewTipHandler()
	groupOrderHandler := handlers.NewGroupOrderHandler()
	promotionHandler := handlers.NewPromotionHandler()
	providerHandler := handlers.NewDeliveryProviderHandler()
	chefBookHandler := handlers.NewChefBookHandler()
	cateringHandler := handlers.NewCateringHandler()
	mealPlanHandler := handlers.NewMealPlanHandler()
	chefPenaltyHandler := handlers.NewChefPenaltyHandler()
	cancellationHandler := handlers.NewCancellationHandler()
	supportHandler := handlers.NewSupportHandler()
	supportChatHandler := handlers.NewSupportChatHandler()
	feedbackHandler := handlers.NewFeedbackHandler()
	promoHandler := handlers.NewPromoHandler()
	chatHandler := handlers.NewChatHandler()
	messagingHandler := handlers.NewMessagingHandler()
	securityHandler := handlers.NewSecurityHandler()
	appleSignInHandler := handlers.NewAppleSignInHandler()
	moderationHandler := handlers.NewModerationHandler()
	platformHandler := handlers.NewPlatformHandler()
	exportsHandler := handlers.NewExportsHandler()

	// Health check endpoints
	r.GET("/health", healthHandler.Health)
	r.GET("/health/live", healthHandler.Liveness)
	r.GET("/health/ready", healthHandler.Readiness)
	r.GET("/health/stats", healthHandler.SystemStats)

	// Prometheus metrics endpoint
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	// Webhook endpoints — HMAC verified, but cap inbound rate as a DoS guard.
	webhookLimit := middleware.RateLimit(20, 40) // 20 rps sustained, 40 burst per IP
	r.POST("/webhooks/cashfree", webhookLimit, paymentHandler.CashfreeWebhook)
	r.POST("/webhooks/stripe", webhookLimit, paymentHandler.StripeWebhook)
	r.POST("/webhooks/delivery/:provider", webhookLimit, providerHandler.HandleWebhook)

	// Same webhooks under /api/* too. Publicly, only /api and /ws are routed
	// to this service (per-host Istio VirtualServices + Cloudflare); the
	// root /webhooks/* paths fall through to the web frontend and 404. So the
	// externally-registered webhook URLs use the /api form
	// (e.g. https://fe3dr.com/api/webhooks/cashfree).
	// This is the URL to register in the Cashfree dashboard (both environments) —
	// the /api form, since only /api and /ws are publicly routed to this service.
	r.POST("/api/webhooks/cashfree", webhookLimit, paymentHandler.CashfreeWebhook)
	r.POST("/api/webhooks/stripe", webhookLimit, paymentHandler.StripeWebhook)
	r.POST("/api/webhooks/delivery/:provider", webhookLimit, providerHandler.HandleWebhook)

	// WebSocket endpoints live at top-level /ws/* so the per-portal Istio
	// VirtualServices (fe3dr.com, vendors.fe3dr.com, admin.fe3dr.com, …)
	// can route /ws/ directly to the API at the 3600s upgrade timeout,
	// bypassing the auth-bff which can't proxy WS upgrades. The BFF still
	// signs the upgrade request via its mesh path; we verify the same HMAC
	// here so a hijacked browser session can't open a socket directly.
	// Either credential authenticates the upgrade: the BFF's HMAC (browser
	// portals) or a short-lived `?ticket=` minted at /v1/realtime/ws-ticket
	// (mobile, which holds a Bearer session and cannot be BFF-signed — #982).
	wsGroup := r.Group("/ws")
	wsGroup.Use(middleware.BFFAuthOrTicket(middleware.BFFAuthConfig{
		HMACKey:       bffKey,
		Window:        bffWindow,
		BFFSessionURL: config.AppConfig.BFFSessionURL,
	}))
	{
		wsGroup.GET("/notifications", notificationHandler.StreamNotificationsWS)
		wsGroup.GET("/orders/:id/track", orderHandler.TrackOrderWS)
	}

	// Kitchen open/close, pushed to customers viewing that chef (#970). The
	// payload is public and the customer app subscribes while browsing as a
	// guest, so this one authenticates optionally — a guest has no session and
	// therefore no ticket to mint.
	wsPublic := r.Group("/ws")
	wsPublic.Use(middleware.BFFAuthOrTicketOptional(middleware.BFFAuthConfig{
		HMACKey:       bffKey,
		Window:        bffWindow,
		BFFSessionURL: config.AppConfig.BFFSessionURL,
	}))
	{
		wsPublic.GET("/chefs/:id/availability", chefAvailabilityHandler.StreamChefAvailabilityWS)
	}

	// Internal endpoints — invoked by apps/auth-bff to materialize user
	// rows when a new GIP identity logs in. The BFF signs every request
	// with the shared HMAC; nothing else should ever reach this group.
	internalUsersHandler := handlers.NewInternalUsersHandler(database.DB)
	internal := r.Group("/internal")
	internal.Use(middleware.BFFServiceAuth(middleware.BFFAuthConfig{HMACKey: bffKey, Window: bffWindow}))
	{
		internal.POST("/users/upsert", internalUsersHandler.Upsert)
	}

	// slm-router escalation hook — its own static-secret gate (SUPPORT_HOOK_SECRET
	// inside the handler), NOT the BFF HMAC: slm-router signs nothing, it sends
	// the shared secret as X-Internal-Auth per its EscalationHook config.
	supportHookHandler := handlers.NewSupportChatHookHandler()
	r.POST("/internal/support/tickets/from-conversation", supportHookHandler.FromConversation)

	// API v1 routes
	v1 := r.Group("/api/v1")
	// Mobile force-upgrade gate. No-op for any request missing
	// X-App-Version / X-Platform (i.e. web + admin + delivery portals,
	// curl, internal tooling all pass through untouched). Mobile sets
	// both, so a too-old build receives 426 + storeUrl on every API
	// call as a defense-in-depth backstop to the explicit min-version
	// poll the client does on focus. Excludes the min-version endpoint
	// itself (would be circular) and webhook routes (no version
	// header, but already gated by HMAC).
	v1.Use(middleware.VersionCheck([]string{
		"/api/v1/mobile/min-version",
	}))
	// Resolve identity BEFORE the rate limiter so per-user budgets actually
	// key by user. Gin runs group middleware in registration order, so the
	// per-subgroup bffAuth below runs too late for the limiter to see a user.
	// This only identifies — bffAuth still enforces on protected groups.
	v1.Use(bffIdentify(bffKey, bffWindow))
	// Two-factor gate. Must sit AFTER bffIdentify: it needs a resolved user, and
	// registered any earlier it would silently pass every request instead of
	// challenging — a non-enforcing second factor that still looks installed.
	//
	// Safe to mount on all of v1 because it self-exempts the /auth/mfa/* routes a
	// challenged user needs, no-ops for unauthenticated callers, and no-ops
	// entirely while MFA_ENABLED is off.
	v1.Use(middleware.MFAGate(database.DB, config.AppConfig.MFAEnabled))
	// Redis-backed rate limit on all of v1 — a BACKSTOP against runaway
	// clients and scrapers, not the primary abuse defence. The real
	// protection is the targeted limiter on each abuse-prone surface
	// (authLimit on login/register, paymentLimit on payments, supportLimit,
	// webhookLimit), which stay tight precisely so this one can stay
	// generous.
	//
	// Budgets are deliberately well above real human usage: observed normal
	// customer traffic peaks around ~40 req/min just browsing and checking
	// out, so the previous 60/min sat only ~1.5x over organic load and
	// throttled real checkouts. A human cannot sustain 5 req/s; a script
	// trivially can, so 300/min still catches what matters.
	//
	// UnauthedPerMin is per-IP and must tolerate NAT: mobile carriers (CGNAT)
	// and offices put many genuine users behind ONE address, so a tight
	// per-IP cap throttles bystanders rather than attackers.
	//
	// Excluded: the min-version poll (mobile hits it every 30 min — but other
	// clients might too, so don't count it against budgets). Fails
	// open if Redis is unreachable — see services/redis.go +
	// middleware/ratelimit.go for the fail-mode rationale.
	v1.Use(middleware.RateLimitRedis(middleware.RateLimitRedisConfig{
		AuthedPerMin:   300,
		UnauthedPerMin: 120,
		ExcludedPaths: []string{
			"/api/v1/mobile/min-version",
		},
	}))
	// Idempotency-Key dedup on chef-side mutations only. Opt-in via
	// the Idempotency-Key request header (web doesn't send it today;
	// mobile will start sending it on the retry-prone flows — accept
	// order, place order, file payout, upload doc). Non-listed paths
	// and missing headers pass through. 24h TTL; 5xx responses are
	// NOT cached so a retry can re-execute. Fails open on Redis down.
	v1.Use(middleware.Idempotency(middleware.IdempotencyConfig{
		IncludedPathPrefixes: []string{
			"/api/v1/chef/orders",
			"/api/v1/chef/menu",
			"/api/v1/chef/documents",
			"/api/v1/chef/payments",
		},
		ResponseTTL: 24 * time.Hour,
	}))
	{
		// Mobile-only routes (public — no auth)
		mobileHandler := handlers.NewMobileHandler()
		v1.GET("/mobile/min-version", mobileHandler.GetMinVersion)

		// Account restore handshake. Unauthenticated by necessity: the caller
		// has just re-signed-up on an email whose old account was deleted, so
		// the original credential no longer exists and there is no session yet.
		// The short-lived HMAC restoreToken minted by UpsertUser IS the
		// authorisation — it is bound to both the deleted account id and the
		// caller's new GIP uid, so it is useless to anyone else.
		accountLifecycle := handlers.NewAccountLifecycleHandler()
		v1.POST("/account/restore", accountLifecycle.Restore)
		v1.POST("/account/start-fresh", accountLifecycle.StartFresh)
		// Public receipt download by signed token (#receipt parity) — the token is
		// the authorisation (order+user scoped, minutes-lived), so no session auth.
		v1.GET("/invoice/:token", orderHandler.DownloadInvoiceByToken)

		// Location reference routes (public)
		markets.RegisterRoutes(v1, func(ctx context.Context, country string) bool {
			return services.MarketLiveEnabled(database.DB.WithContext(ctx), country)
		})
		locations := v1.Group("/locations")
		{
			locations.GET("/countries", locationHandler.GetCountries)
			locations.GET("/countries/:countryCode/states", locationHandler.GetStates)
			locations.GET("/states/:stateCode/cities", locationHandler.GetCities)
			locations.GET("/cities/:cityName/postcodes", locationHandler.GetPostcodes)
			locations.GET("/postcodes/search", locationHandler.SearchPostcodes)
			// Photon-backed worldwide address autocomplete, India-filtered.
			// Complements /postcodes/search (which only knows our seeded PINs)
			// so the mobile picker can resolve any Indian street address.
			locations.GET("/autocomplete", locationHandler.AutocompleteAddresses)
		}

		// Preference options (public)
		v1.GET("/preferences", preferenceHandler.GetPreferenceOptions)

		// Marketing campaign tracking (#56) — public: email open pixel + one-click
		// unsubscribe, hit directly by the recipient's email client.
		campaignHandler := handlers.NewCampaignHandler()
		v1.GET("/campaigns/track/open/:id", campaignHandler.TrackOpen)
		v1.GET("/campaigns/unsubscribe/:id", campaignHandler.Unsubscribe)

		// Bakery vertical (#1065) — the configurator vocabulary and the customer's
		// cakes-and-bakes browse. Public: both are discovery surfaces.
		bakeryHandler := handlers.NewBakeryHandler()
		v1.GET("/bakery/options", bakeryHandler.GetBakeryOptions)
		v1.GET("/bakery/products", bakeryHandler.GetBakeryProducts)

		// Dietary & allergen taxonomy (public) + per-cart conflict check (#41).
		v1.GET("/dietary/options", dietaryHandler.GetDietaryOptions)
		dietary := v1.Group("/dietary")
		dietary.Use(bffAuth(bffKey, bffWindow))
		{
			dietary.POST("/check", dietaryHandler.CheckDietary)
		}

		// Public platform config — fees + operating-hours status for checkout
		v1.GET("/platform/config", platformHandler.GetPublicConfig)
		// Check if a lat/lon falls inside a configured delivery zone.
		v1.GET("/platform/zone-coverage", platformHandler.CheckZoneCoverage)

		// Currency routes (public)
		currencies := v1.Group("/currencies")
		{
			currencies.GET("", currencyHandler.ListCurrencies)
			currencies.GET("/rates", currencyHandler.GetRates)
			currencies.GET("/detect", currencyHandler.DetectCurrency)
		}

		// Tax rate lookup (public — used by checkout to preview tax line
		// before the order is created)
		taxHandler := handlers.NewTaxHandler()
		pricingSimulatorHandler := handlers.NewPricingSimulatorHandler()
		v1.GET("/tax-rates/lookup", taxHandler.GetPublicTaxRate)

		// Auth routes (public). All credential, session, OAuth, password-reset,
		// email-verification, and TOTP flows moved to apps/auth-bff in the
		// GIP migration (Task 2.6). The only thing that stays here is the
		// public password-policy lookup — the registration UI in the BFF
		// still calls into our SecurityPolicy table to render live rules.
		authLimit := middleware.RateLimit(5, 10)
		auth := v1.Group("/auth")
		auth.Use(authLimit)
		{
			auth.GET("/password-policy", securityHandler.GetPasswordPolicy)
		}

		// Sign in with Apple grant linking. Authenticated: the code is exchanged
		// and stored against the caller's own row. Required so account deletion
		// can revoke the Apple grant (App Review 5.1.1(v)) — see
		// services/apple_signin.go.
		appleAuth := v1.Group("/auth/apple")
		appleAuth.Use(bffAuth(bffKey, bffWindow), middleware.RateLimitByUser(1, 5))
		{
			appleAuth.POST("/link", appleSignInHandler.LinkGrant)
		}

		// Staff invitation routes (public - token validates)
		v1.GET("/staff/invitations/validate", staffHandler.ValidateInvitation)

		// Staff invitation acceptance — the auth-bff session is required so
		// the invitee is bound to a real GIP identity at accept time.
		// Self-service password reset. Unauthenticated by necessity — someone who
		// cannot sign in is exactly who needs this — so both answer identically
		// whether or not the account exists, and the service layer rate limits by
		// email and by client IP.
		//
		// We mint the link ourselves rather than let Firebase email it: Firebase
		// sends from an unauthenticated firebaseapp.com address that Gmail files as
		// spam, branded with the GCP project name, containing a raw provider URL.
		v1.POST("/auth/password-reset/request", passwordResetHandler.RequestPasswordReset)
		v1.GET("/auth/password-reset/consume", passwordResetHandler.ConsumePasswordResetToken)

		staffInvite := v1.Group("/staff/invitations")
		staffInvite.Use(bffAuth(bffKey, bffWindow))
		{
			staffInvite.POST("/accept", staffHandler.AcceptInvitation)
		}

		// Public chef routes — anonymous browsing is allowed, but a signed
		// identity from the BFF lets us surface per-user state (favorites,
		// hidden chefs, etc.) when present.
		chefs := v1.Group("/chefs")
		chefs.Use(bffAuthOptional(bffKey, bffWindow))
		{
			chefs.GET("", chefHandler.ListChefs)
			chefs.GET("/:id", chefHandler.GetChef)
			chefs.GET("/:id/menu", chefHandler.GetChefMenu)
			chefs.GET("/:id/reviews", chefHandler.GetChefReviews)
			chefs.GET("/:id/weekly-menu", chefHandler.GetPublicWeeklyMenu)           // #192 tiffin menu
			chefs.GET("/:id/daily-menu", chefHandler.GetPublicDailyMenu)             // #405 per-date menu
			chefs.GET("/:id/subscription", mealSubHandler.GetChefOffer)              // #280 tiffin offer
			chefs.GET("/:id/delivery-slots", chefHandler.GetChefDeliverySlots)       // #51 scheduled slots
			chefs.GET("/:id/fulfillment-times", chefHandler.GetChefFulfillmentTimes) // #709 home-tiffin suggested times
			// Live kitchen open/close for customers on this chef's page (#970).
			chefs.GET("/:id/availability/ws", chefAvailabilityHandler.StreamChefAvailabilityWS)
			// Same stream over SSE — the transport React Native can actually use (#982).
			chefs.GET("/:id/availability/sse", chefAvailabilityHandler.StreamChefAvailabilitySSE)
			// Per-mode delivery-fee preview so checkout can show the real fee +
			// pickup's saving. Same computation CreateOrder charges.
			chefs.POST("/:id/delivery-quote", orderHandler.QuoteDeliveryFee)

			// Likes + subscriptions. The totals are public, so this sits in the
			// optional-auth group; the mutations 401 for themselves when the
			// BFF sent no identity.
			chefs.GET("/:id/audience", chefAudienceHandler.GetAudienceState)
			chefs.POST("/:id/like", chefAudienceHandler.LikeChef)
			chefs.DELETE("/:id/like", chefAudienceHandler.UnlikeChef)
			chefs.POST("/:id/subscribe", chefAudienceHandler.Subscribe)
			chefs.DELETE("/:id/subscribe", chefAudienceHandler.Unsubscribe)
			chefs.PATCH("/:id/subscribe", chefAudienceHandler.UpdateNotifyPrefs)
		}

		// Dish search across chefs (#36) — its own path so it doesn't collide
		// with the /chefs/:id param route.
		search := v1.Group("/search")
		search.Use(bffAuthOptional(bffKey, bffWindow))
		{
			search.GET("/dishes", chefHandler.SearchDishes)
		}

		// Email verification via 6-digit OTP. Authenticated (any pool) so every
		// onboarding flow can require a valid, verified email before continuing.
		account := v1.Group("/account")
		account.Use(bffAuth(bffKey, bffWindow), middleware.RateLimitByUser(1, 3))
		{
			account.GET("/sign-in-profile", handlers.SignInProfile)
			account.POST("/email/otp/request", emailOTPHandler.RequestOTP)
			account.POST("/email/otp/verify", emailOTPHandler.VerifyOTP)
		}

		// Two-factor. Authenticated but deliberately NOT behind MFAGate (it
		// exempts this prefix) — these are the endpoints a challenged user must
		// reach in order to stop being challenged.
		//
		// Rate limited tighter than the v1 backstop: /challenge sends email and
		// /verify accepts codes, so both are abuse-prone surfaces.
		mfa := v1.Group("/auth/mfa")
		mfa.Use(bffAuth(bffKey, bffWindow), middleware.RateLimitByUser(1, 6))
		{
			mfa.GET("/status", mfaHandler.GetStatus)

			mfa.POST("/enroll/email/request", mfaHandler.RequestEmailEnrollment)
			mfa.POST("/enroll/email/verify", mfaHandler.VerifyEmailEnrollment)
			mfa.POST("/enroll/phone", mfaHandler.EnrollPhone)

			mfa.POST("/enable", mfaHandler.Enable)
			mfa.POST("/disable", mfaHandler.Disable)
			mfa.POST("/backup-codes/regenerate", mfaHandler.RegenerateBackupCodes)

			mfa.POST("/challenge", mfaHandler.Challenge)
			mfa.POST("/verify", mfaHandler.Verify)

			mfa.GET("/devices", mfaHandler.ListDevices)
			mfa.DELETE("/devices/:id", mfaHandler.RevokeDevice)
			mfa.POST("/devices/revoke-all", mfaHandler.RevokeAllDevices)
		}

		// Chef onboarding (authenticated, but no chef role required — user is
		// becoming a chef). Gated on the business pool for the same reason as
		// /chef/menu: these routes self-provision a ChefProfile via
		// getOrCreateChefProfile (document/image uploads, onboarding), so a
		// customer-pool user must not reach them. RoleChef can't be required
		// (granted only at approval); the business pool is the signup identity.
		team := handlers.KitchenTeam{Send: handlers.SendKitchenInvitation}
		teams := v1.Group("/chef/team", bffAuth(bffKey, bffWindow), middleware.RequirePool(models.PoolBusiness))
		teams.GET("", team.List)
		teams.POST("", middleware.RateLimitByUser(0.2, 8), team.Change)

		chefOnboarding := v1.Group("/chef")
		chefOnboarding.Use(bffAuth(bffKey, bffWindow), middleware.RequirePool(models.PoolBusiness), middleware.KitchenScope())
		{
			chefOnboarding.POST("/onboarding/assist", handlers.OnboardingAssist("chef"))
			chefOnboarding.GET("/onboarding/docket", handlers.VendorDocket)
			chefOnboarding.POST("/onboarding/docket", middleware.RateLimitByUser(1, 10), handlers.VendorDocket)
			chefOnboarding.POST("/onboarding/docket/photos", middleware.RateLimitByUser(1, 10), handlers.DocketImage)
			chefOnboarding.GET("/onboarding/docket/photos/:photo", handlers.DocketImage)
			chefOnboarding.GET("/onboarding/status", uploadHandler.GetOnboardingStatus)
			chefOnboarding.PUT("/onboarding/profile", uploadHandler.UpdateReviewProfile)
			chefOnboarding.POST("/onboarding/remind", middleware.RateLimitByUser(0.1, 3), handlers.RemindKitchenReview)
			chefOnboarding.POST("/onboarding", uploadHandler.Onboarding)
			chefOnboarding.POST("/documents", uploadHandler.UploadDocument)
			// Wave 2: chef-side doc renewal. Existing doc by ID, swap file
			// + (optional) expiry, reset status to pending, fresh approval
			// request created so admins re-verify.
			chefOnboarding.POST("/documents/:id/replace", uploadHandler.ReplaceDocument)
			chefOnboarding.GET("/documents", uploadHandler.GetDocuments)
			chefOnboarding.POST("/profile-image", uploadHandler.UploadProfileImage)
			chefOnboarding.POST("/banner-image", uploadHandler.UploadBannerImage)
			// OCR a document image → detected FSSAI number + expiry (pre-fill).
			chefOnboarding.POST("/documents/ocr", uploadHandler.OCRDocument)
			// Genuineness check for a document image without storing it.
			chefOnboarding.POST("/documents/verify", uploadHandler.VerifyDocumentAuthenticity)
			chefOnboarding.POST("/kitchen-photos", uploadHandler.UploadKitchenPhoto)
			chefOnboarding.DELETE("/kitchen-photos", uploadHandler.DeleteKitchenPhoto)
		}

		// Menu management routes. Accessible during onboarding and after, so it
		// can't require RoleChef (the DB role is granted only at approval —
		// services.ActivateChefOnboarding). Gate on the BUSINESS identity pool
		// instead: chefs authenticate through the business pool from signup, so
		// this blocks customer-pool users from the menu-management surface (which
		// would otherwise self-provision a chef profile via getOrCreateChefProfile)
		// without breaking pre-approval onboarding. (#468 LOW: /chef/menu gate.)
		chefMenu := v1.Group("/chef/menu")
		chefMenu.Use(bffAuth(bffKey, bffWindow), middleware.RequirePool(models.PoolBusiness), middleware.KitchenScope(), middleware.RequireVerifiedKitchen())
		{
			chefMenu.GET("", menuHandler.GetChefMenuItems)
			chefMenu.GET("/price-guide", menuHandler.PriceGuide)
			chefMenu.POST("/photo-review", middleware.RateLimitByUser(0.1, 5), menuHandler.ReviewPhoto)
			chefMenu.POST("/compare", middleware.RateLimitByUser(0.5, 8), menuHandler.CompareMenu)
			chefMenu.GET("/categories", menuHandler.GetCategories)
			chefMenu.POST("/categories", menuHandler.CreateCategory)
			chefMenu.PUT("/categories/:categoryId", menuHandler.UpdateCategory)
			chefMenu.DELETE("/categories/:categoryId", menuHandler.DeleteCategory)
			chefMenu.GET("/items/:itemId", menuHandler.GetMenuItem)
			chefMenu.POST("/items", menuHandler.CreateMenuItem)
			chefMenu.POST("/docket", middleware.RateLimitByUser(0.5, 5), handlers.SubmitDocketItem)
			chefMenu.PUT("/items/:itemId", menuHandler.UpdateMenuItem)
			chefMenu.DELETE("/items/:itemId", menuHandler.DeleteMenuItem)
			chefMenu.POST("/items/:itemId/images", menuHandler.UploadMenuItemImage)
			chefMenu.DELETE("/items/:itemId/images/:imageId", menuHandler.DeleteMenuItemImage)
			// PUT /chef/menu/items/:itemId/availability — toggle out-of-stock per item.
			// Param name MUST match the sibling routes (:itemId) — Gin's radix
			// tree panics on conflicting wildcard names at the same position.
			chefMenu.PUT("/items/:itemId/availability", menuHandler.ToggleMenuItemAvailability)
			// Per-item daily capacity cap (#48).
			chefMenu.PUT("/items/:itemId/capacity", menuHandler.SetMenuItemCapacity)
		}

		// Chef dashboard routes (chef only)
		chefDashboard := v1.Group("/chef")
		chefDashboard.Use(bffAuth(bffKey, bffWindow), middleware.KitchenScope(), middleware.RequireChef())
		{
			chefDashboard.GET("/team/activity", team.Activity)
			chefDashboard.GET("/dashboard", chefHandler.GetChefDashboard)
			// FSSAI filing request (#1005): the chef asks us to obtain their
			// registration — draft, documents, then payment, then the tracker.
			fssaiHandler := handlers.NewFssaiHandler()
			chefDashboard.GET("/fssai/quote", fssaiHandler.GetFssaiQuote)
			chefDashboard.GET("/fssai/request", fssaiHandler.GetFssaiRequest)
			chefDashboard.POST("/fssai/requests", fssaiHandler.CreateFssaiRequest)
			chefDashboard.POST("/fssai/requests/:id/upload", fssaiHandler.UploadFssaiDocument)
			chefDashboard.DELETE("/fssai/requests/:id/documents/:kind", fssaiHandler.RemoveFssaiDocument)
			chefDashboard.POST("/fssai/requests/:id/checkout", fssaiHandler.StartFssaiPayment)
			chefDashboard.POST("/fssai/requests/:id/confirm", fssaiHandler.ConfirmFssaiPayment)
			chefDashboard.DELETE("/fssai/requests/:id", fssaiHandler.CancelFssaiRequest)
			// Rewards: referral code + progress, loyalty points, cashback conversion.
			chefRewardsHandler := handlers.NewChefRewardsHandler()
			chefDashboard.GET("/rewards", chefRewardsHandler.GetChefRewards)
			chefDashboard.GET("/rewards/history", chefRewardsHandler.GetChefRewardsHistory)
			chefDashboard.POST("/rewards/convert", chefRewardsHandler.ConvertChefRewards)
			chefDashboard.GET("/profile", chefHandler.GetChefProfile)
			chefDashboard.PUT("/profile", chefHandler.UpdateChefProfile)
			// Tiffin meal-subscription offer config (#4/#280).
			chefDashboard.GET("/subscription-config", mealSubHandler.GetChefSubscriptionConfig)
			chefDashboard.PUT("/subscription-config", mealSubHandler.UpdateChefSubscriptionConfig)
			// Weekly fixed menu (#192) — veg/nonveg dish per (day × slot).
			chefDashboard.GET("/weekly-menu", chefHandler.GetMyWeeklyMenu)
			chefDashboard.PUT("/weekly-menu", chefHandler.PutWeeklyMenu)
			// Per-date dynamic menu (#405) — multiple dishes per (date × slot).
			chefDashboard.GET("/daily-menu", chefHandler.GetMyDailyMenu)
			chefDashboard.PUT("/daily-menu/:date", chefHandler.PutDailyMenu)
			chefDashboard.GET("/orders", chefHandler.GetChefOrders)
			// GET /chef/orders/:orderId — full order detail for the vendor
			chefDashboard.GET("/orders/:orderId", chefHandler.GetOrderDetail)
			chefDashboard.PUT("/orders/:orderId/status", chefHandler.UpdateOrderStatus)
			// #393 chef parity — a self-delivery chef reports they could not deliver.
			chefDashboard.POST("/orders/:orderId/delivery-failed", chefHandler.ReportChefDeliveryFailure)
			// Lifecycle photos (food-ready, proof-of-handover) — required by the
			// vendor app before the matching status transition.
			chefDashboard.POST("/orders/:orderId/photos", chefHandler.UploadOrderPhoto)
			// In-app messaging (#53) — admin-mediated, order-scoped.
			chefDashboard.POST("/orders/:orderId/messages", messagingHandler.ChefSendMessage)
			chefDashboard.GET("/orders/:orderId/messages", messagingHandler.ChefListMessages)
			chefDashboard.POST("/orders/:orderId/attachments", messagingHandler.ChefUploadAttachment)
			// Chef-side cancellation (Wave 2). Whole-order issues a full
			// gateway refund; per-line issues a partial and recomputes
			// the order totals so the remaining items continue prep.
			chefOrderCancelHandler := handlers.NewChefOrderCancelHandler()
			chefDashboard.POST("/orders/:orderId/cancel", chefOrderCancelHandler.CancelOrder)
			chefDashboard.POST("/orders/:orderId/items/:itemId/cancel", chefOrderCancelHandler.CancelOrderItem)
			// Post-delivery refund — partial or full goodwill remedy on
			// an already-delivered order. Distinct from cancel.
			chefDashboard.POST("/orders/:orderId/refund", chefOrderCancelHandler.RefundOrder)
			// Vendor arbitration of cancellation requests (#475)
			chefDashboard.GET("/cancel-requests", cancellationHandler.ListChefCancellationRequests)
			chefDashboard.POST("/cancel-requests/:id/confirm", cancellationHandler.ConfirmCancellation)
			// Chef can download the same GSTIN tax invoice the customer
			// gets — used for their own bookkeeping. Wave 3 §invoicing.
			chefDashboard.GET("/orders/:orderId/invoice.pdf", chefOrderCancelHandler.GetOrderInvoicePDF)
			// The chef's own cancellation levies (#834) — visible BEFORE they land as a
			// deduction on a settlement, so a penalty is never discovered after the fact.
			chefDashboard.GET("/penalties", chefPenaltyHandler.GetMyChefPenalties)
			// GET /chef/earnings/breakdown?period=week|month|cycle
			chefDashboard.GET("/earnings/breakdown", chefEarningsHandler.GetEarningsBreakdown)
			// Weekly settlement statements — list + per-statement PDF.
			chefDashboard.GET("/statements/weekly", chefStatementsHandler.GetWeeklyStatements)
			chefDashboard.GET("/statements/:id/statement.pdf", chefStatementsHandler.GetWeeklyStatementPDF)
			// Annual TDS summary (Form 16A style) — ?year=FY-start.
			chefDashboard.GET("/tax/certificate", chefTaxHandler.GetTDSCertificate)
			// FY income & expense statement — JSON for analytics, PDF for filing.
			chefDashboard.GET("/tax/fy-statement", chefTaxHandler.GetFYStatement)
			chefDashboard.GET("/tax/fy-statement.pdf", chefTaxHandler.GetFYStatementPDF)
			// Self-declared business expenses (gas, ingredients, utensils …) —
			// the chef's own books; feeds analytics + the FY statement.
			// Earnings vs expenses for the analytics period (#pl). Net side uses
			// the same calculator as the Earnings screen so the two agree.
			chefDashboard.GET("/analytics/pl", chefHandler.GetChefProfitLoss)
			chefDashboard.GET("/expenses", chefExpensesHandler.ListExpenses)
			chefDashboard.POST("/expenses", chefExpensesHandler.CreateExpense)
			chefDashboard.GET("/expenses/summary", chefExpensesHandler.GetExpenseSummary)
			chefDashboard.POST("/expenses/receipt", chefExpensesHandler.UploadExpenseReceipt)
			chefDashboard.PUT("/expenses/:id", chefExpensesHandler.UpdateExpense)
			chefDashboard.DELETE("/expenses/:id", chefExpensesHandler.DeleteExpense)
			// Refund history — one entry per refunded order, item breakdown.
			chefDashboard.GET("/refunds", chefRefundsHandler.GetRefunds)
			// Timed pause ("Back in {15,30,60} min") + manual resume.
			chefDashboard.POST("/availability/pause", chefAvailabilityHandler.PauseReceiving)
			chefDashboard.POST("/availability/resume", chefAvailabilityHandler.ResumeReceiving)
			// GET /chef/documents/expiring?withinDays=30
			chefDashboard.GET("/documents/expiring", uploadHandler.GetExpiringDocuments)
			chefDashboard.GET("/reviews", chefHandler.GetChefReviewsForDashboard)
			// Aggregate stats for the reviews header — averageRating across
			// ALL reviews, total count, star distribution.
			chefDashboard.GET("/reviews/summary", chefHandler.GetChefReviewsSummary)
			chefDashboard.POST("/reviews/:reviewId/reply", chefHandler.ReplyToReview)
			chefDashboard.GET("/settings", chefHandler.GetChefSettings)
			chefDashboard.PUT("/settings", chefHandler.UpdateChefSettings)
			chefDashboard.GET("/analytics", chefHandler.GetChefAnalytics)
			chefDashboard.GET("/analytics/subscriptions", chefHandler.GetSubscriptionMetrics) // #229
			chefDashboard.GET("/analytics/forecast", chefHandler.GetDemandForecast)           // #230
			chefDashboard.GET("/analytics/advanced", chefHandler.GetAdvancedAnalytics)        // #44 premium-gated
			chefDashboard.GET("/payout", chefHandler.GetPayoutDetails)
			chefDashboard.POST("/payout", chefHandler.SavePayoutDetails)
			// Payout-setup gate (#739) — the vendor app reads this to decide
			// between nagging and blocking before going online.
			chefDashboard.GET("/payout/readiness", chefHandler.GetPayoutReadiness)
			chefDashboard.GET("/admin-requests", approvalHandler.GetChefApprovalRequests)
			chefDashboard.PUT("/admin-requests/:id/respond", approvalHandler.RespondToApprovalRequest)
			// #697 — bump an unattended request. Rate-limited by a per-request
			// cooldown in the handler, not by middleware: the limit is per
			// approval, not per caller.
			chefDashboard.POST("/admin-requests/:id/remind", approvalHandler.RemindApprovalRequest)

			// Post-delivery tips received (#45)
			chefDashboard.GET("/tips", tipHandler.GetChefTips)

			// Capacity & cutoff controls (#48)
			chefDashboard.GET("/capacity-settings", chefHandler.GetChefCapacitySettings)
			chefDashboard.PUT("/capacity-settings", chefHandler.UpdateChefCapacitySettings)

			// Wave 2: chef-side notification gating. GET returns defaults
			// when no row exists; PUT upserts and reconciles FCM topic
			// subscriptions in the background.
			chefNotifPrefsHandler := handlers.NewChefNotificationPreferencesHandler()
			chefDashboard.GET("/notification-preferences", chefNotifPrefsHandler.GetPreferences)
			chefDashboard.PUT("/notification-preferences", chefNotifPrefsHandler.UpdatePreferences)

			// Wave 3 DPDP Act 2023 data-subject endpoints. /me/export
			// returns a JSON dump of all rows tied to the chef; /me/delete
			// soft-deletes + queues hard-delete after the retention window.
			chefDPDPHandler := handlers.NewChefDPDPHandler()
			chefDashboard.GET("/me/export", chefDPDPHandler.ExportMyData)
			chefDashboard.POST("/me/delete", accountLifecycle.DeleteAccount)
			chefDashboard.GET("/me/deletion-eligibility", accountLifecycle.DeletionEligibility)
			chefDashboard.POST("/me/deactivate", accountLifecycle.Deactivate)
			chefDashboard.POST("/me/reactivate", accountLifecycle.Reactivate)

			// Stripe Connect onboarding (international chefs)
			stripeConnectHandler := handlers.NewStripeConnectHandler()
			chefDashboard.PUT("/stripe/merchant", stripeConnectHandler.EnableOwnerStripe)
			chefDashboard.GET("/stripe/credentials", stripeConnectHandler.StripeCredentials)
			chefDashboard.PUT("/stripe/credentials", stripeConnectHandler.StripeCredentials)
			chefDashboard.GET("/stripe/reader", paymentHandler.ReaderAvailable)
			chefDashboard.POST("/stripe/reader", paymentHandler.CollectOnReader)
			chefDashboard.GET("/stripe/sandbox", stripeConnectHandler.Sandbox)
			chefDashboard.POST("/stripe/sandbox/:action", stripeConnectHandler.Sandbox)
			chefDashboard.POST("/stripe/connect", stripeConnectHandler.CreateStripeConnectAccount)
			chefDashboard.GET("/stripe/status", stripeConnectHandler.GetStripeConnectStatus)
			chefDashboard.POST("/stripe/onboarding-link", stripeConnectHandler.RefreshStripeOnboardingLink)
			chefDashboard.PUT("/payment-provider", stripeConnectHandler.SetPaymentProvider)
		}

		// Customer order routes
		orders := v1.Group("/orders")
		orders.Use(bffAuth(bffKey, bffWindow))
		{
			orders.POST("", orderHandler.CreateOrder)
			orders.GET("", orderHandler.GetOrders)
			orders.GET("/:id", orderHandler.GetOrder)
			orders.POST("/:id/cancel", orderHandler.CancelOrder)
			// Cancellation with vendor arbitration + tiered refund (#475)
			orders.POST("/:id/cancel-request", cancellationHandler.RequestCancellation)
			orders.GET("/:id/cancel-request", cancellationHandler.GetCancellationRequest)
			orders.POST("/:id/cancel-request/dispute", cancellationHandler.DisputeCancellation)
			orders.POST("/:id/reorder", orderHandler.ReorderOrder)                       // #238
			orders.POST("/:id/report-issue", orderIssueHandler.ReportIssue)              // #37
			orders.GET("/:id/issues", orderIssueHandler.GetMyOrderIssues)                // #37
			orders.POST("/:id/confirm-received", payoutHoldHandler.ConfirmOrderReceived) // #387
			orders.GET("/:id/track", orderHandler.TrackOrder)
			orders.GET("/:id/track/ws", orderHandler.TrackOrderWS)
			// Same stream over SSE. React Native cannot complete the WS TLS
			// handshake against our edge (#982), so this is the transport the
			// mobile apps actually use.
			orders.GET("/:id/track/sse", orderHandler.TrackOrderSSE)
			orders.GET("/:id/invoice", orderHandler.GetOrderInvoice)
			// PDF tax invoice — customer-facing. Streams directly back as
			// application/pdf with Content-Disposition: attachment.
			orders.GET("/:id/invoice.pdf", orderHandler.GetOrderInvoicePDF)
			// Short-lived signed link so the mobile in-app browser can open the
			// receipt PDF without the app's Bearer auth (#receipt parity).
			orders.GET("/:id/invoice-link", orderHandler.GetInvoiceDownloadLink)
			// Order-specific chat rooms
			orders.GET("/:id/chat/:type", chatHandler.GetOrCreateChatRoom)
		}

		// Customer tiffin meal subscriptions (#2/#3/#280).
		mealSubs := v1.Group("/meal-subscriptions")
		mealSubs.Use(bffAuth(bffKey, bffWindow))
		{
			mealSubs.POST("/preview", mealSubHandler.PreviewPrice)
			mealSubs.POST("", mealSubHandler.Subscribe)
			mealSubs.GET("", mealSubHandler.GetMySubscriptions)
			mealSubs.GET("/:id/fulfillments", mealSubHandler.GetFulfillments)
			// Edit rather than re-subscribe: one live subscription per (customer,
			// chef) is enforced at create, so without this a customer could never
			// change their days/slots short of cancelling and losing the paid cycle.
			mealSubs.PUT("/:id", mealSubHandler.UpdateSubscription)
			mealSubs.POST("/:id/pause", mealSubHandler.Pause)
			mealSubs.POST("/:id/resume", mealSubHandler.Resume)
			mealSubs.POST("/:id/skip", mealSubHandler.Skip)
			mealSubs.POST("/:id/cancel", mealSubHandler.Cancel)
		}

		// Shared authenticated profile routes (any logged-in role). The mobile
		// apps register their FCM push token here after login; without this the
		// server has no token and every push is skipped.
		profile := v1.Group("/profile")
		profile.Use(bffAuth(bffKey, bffWindow))
		{
			deviceTokenHandler := handlers.NewDeviceTokenHandler()
			profile.PUT("/device-token", deviceTokenHandler.UpdateDeviceToken)
		}

		// Chat routes (authenticated)
		chat := v1.Group("/chat")
		chat.Use(bffAuth(bffKey, bffWindow))
		{
			chat.GET("/rooms", chatHandler.ListChatRooms)
			chat.GET("/:roomId/messages", chatHandler.GetMessages)
			chat.POST("/:roomId/messages", chatHandler.SendMessage)
			chat.PUT("/:roomId/messages/:messageId/read", chatHandler.MarkAsRead)
		}

		// Mediated-chat attachment download (#53/#304) — separate prefix so it
		// doesn't collide with the legacy /chat/:roomId wildcard. Any
		// authenticated participant; authorization is enforced in the handler.
		chatAttachments := v1.Group("/chat-attachments")
		chatAttachments.Use(bffAuth(bffKey, bffWindow))
		{
			chatAttachments.GET("/:id", messagingHandler.DownloadAttachment)
		}

		// Support ticket routes (authenticated)
		support := v1.Group("/support")
		support.Use(bffAuth(bffKey, bffWindow))
		{
			// Conservative per-user throttle on the write paths so a single
			// account can't flood ticket creation / replies.
			supportLimit := middleware.RateLimitByUser(1, 3) // 1 rps sustained, 3 burst per user
			support.POST("/tickets", supportLimit, supportHandler.CreateTicket)
			support.GET("/tickets", supportHandler.GetMyTickets)
			support.GET("/tickets/:id", supportHandler.GetTicket)
			support.POST("/tickets/:id/messages", supportLimit, supportHandler.AddMessage)
			support.PUT("/tickets/:id/close", supportHandler.CloseTicket)
		}

		// In-app feedback / ideas → labelled GitHub issues on the backlog.
		// Same throttle shape as ticket creation: this writes to an external API.
		feedback := v1.Group("/feedback")
		feedback.Use(bffAuth(bffKey, bffWindow))
		{
			feedback.POST("", middleware.RateLimitByUser(1, 3), feedbackHandler.SubmitFeedback)
		}

		// Otto support-chat proxy (Phase 5) — customer↔Tesserix support via the
		// shared otto service. Distinct from the /support/tickets group above:
		// this is a live-chat surface, forwarded to otto's storefront API. The
		// explicit route list inside Register IS the path allowlist. A per-user
		// limiter keeps the write paths (create/reply/ws-ticket) in check; the
		// poll GETs (resume/messages ~every 5s) sit well under it.
		supportChat := v1.Group("/support/chat")
		supportChat.Use(bffAuth(bffKey, bffWindow), middleware.RateLimitByUser(2, 5))
		supportChatHandler.Register(supportChat)

		// Promo code validation (authenticated)
		promo := v1.Group("/promo")
		promo.Use(bffAuth(bffKey, bffWindow))
		{
			promo.POST("/validate", promoHandler.ValidatePromoCode)
		}

		// Cart routes
		cart := v1.Group("/cart")
		cart.Use(bffAuth(bffKey, bffWindow))
		{
			// cart.GET("", cartHandler.GetCart)
			// cart.POST("/items", cartHandler.AddItem)
			// cart.PUT("/items/:itemId", cartHandler.UpdateItem)
			// cart.DELETE("/items/:itemId", cartHandler.RemoveItem)
			// cart.DELETE("", cartHandler.ClearCart)
		}

		// Content reports and user blocks (App Review 1.2).
		//
		// Rate limited per user: reporting is a trust primitive, and an
		// unthrottled report endpoint is a way to bury a competitor. Blocking is
		// throttled more loosely because it only ever affects the caller's own
		// view.
		moderation := v1.Group("")
		moderation.Use(bffAuth(bffKey, bffWindow))
		{
			moderation.POST("/reports", middleware.RateLimitByUser(1, 10), moderationHandler.CreateReport)
			moderation.GET("/blocks", moderationHandler.ListBlocks)
			moderation.POST("/blocks", middleware.RateLimitByUser(1, 20), moderationHandler.BlockUser)
			moderation.DELETE("/blocks/:userId", moderationHandler.UnblockUser)
		}

		// ChefBook — chef-authored culinary articles, stored in MongoDB.
		//
		// Reading is anonymous-friendly: an article is meant to be shareable to
		// someone who has never opened the app. Reacting and commenting check
		// for a userID inside the handler.
		chefbook := v1.Group("/chefbook")
		chefbook.Use(bffAuthOptional(bffKey, bffWindow))
		{
			chefbook.GET("/articles", chefBookHandler.GetFeed)
			chefbook.GET("/articles/:slug", chefBookHandler.GetArticle)
		}

		// Reactions and comments — a session is required, so these sit behind
		// bffAuth rather than the optional variant. Rate limited because an
		// unthrottled comment endpoint is a spam vector.
		chefbookWrite := v1.Group("/chefbook/articles")
		chefbookWrite.Use(bffAuth(bffKey, bffWindow))
		{
			chefbookWrite.POST("/:id/react", middleware.RateLimitByUser(1, 60), chefBookHandler.React)
			chefbookWrite.POST("/:id/comments", middleware.RateLimitByUser(1, 20), chefBookHandler.AddComment)
			chefbookWrite.DELETE("/:id/comments/:commentId", chefBookHandler.DeleteComment)
		}

		// ChefBook authoring (chef only).
		chefBookAuthor := v1.Group("/chef/chefbook/articles")
		chefBookAuthor.Use(bffAuth(bffKey, bffWindow), middleware.KitchenScope(), middleware.RequireChef())
		{
			chefBookAuthor.GET("", chefBookHandler.ListMine)
			chefBookAuthor.POST("", chefBookHandler.CreateArticle)
			chefBookAuthor.PUT("/:id", chefBookHandler.UpdateArticle)
			chefBookAuthor.DELETE("/:id", chefBookHandler.DeleteArticle)
		}

		// Catering routes
		catering := v1.Group("/catering")
		catering.Use(bffAuth(bffKey, bffWindow))
		{
			catering.POST("/requests", cateringHandler.CreateRequest)
			catering.GET("/requests", cateringHandler.GetMyRequests)
			catering.GET("/requests/:id", cateringHandler.GetRequest)
			catering.GET("/requests/:id/quotes", cateringHandler.GetQuotes)
			catering.POST("/requests/:id/cancel", cateringHandler.CancelRequest)
			catering.POST("/quotes/:id/accept", cateringHandler.AcceptQuote)
			catering.POST("/quotes/:id/decline", cateringHandler.DeclineQuote)
			// Deposit / advance payment (#55) — flag-gated (CATERING_DEPOSIT_ENABLED).
			catering.POST("/requests/:id/deposit", cateringHandler.CreateDeposit)
			catering.POST("/requests/:id/deposit/verify", cateringHandler.VerifyDeposit)
		}

		// Chef catering (chef only)
		chefCatering := v1.Group("/chef/catering")
		chefCatering.Use(bffAuth(bffKey, bffWindow), middleware.KitchenScope(), middleware.RequireChef())
		{
			chefCatering.GET("/requests", cateringHandler.GetAvailableRequests)
			chefCatering.POST("/requests/:id/quote", cateringHandler.SubmitQuote)
			chefCatering.GET("/quotes", cateringHandler.GetChefQuotes)
			chefCatering.GET("/bookings", cateringHandler.GetChefBookings)
			chefCatering.POST("/requests/:id/complete", cateringHandler.CompleteBooking)
		}

		// Tiffin meal plans — customer side (#195/#196). Scoped to the authed
		// customer inside the handlers (per-customer isolation).
		mealPlans := v1.Group("/meal-plans")
		mealPlans.Use(bffAuth(bffKey, bffWindow))
		{
			mealPlans.POST("", mealPlanHandler.CreateMealPlan)
			mealPlans.GET("", mealPlanHandler.GetMyMealPlans)
			mealPlans.GET("/:id", mealPlanHandler.GetMealPlan)
			mealPlans.PUT("/:id/approve", mealPlanHandler.ApproveMealPlan)
			mealPlans.PUT("/:id/reject", mealPlanHandler.RejectMealPlan)
			mealPlans.PUT("/:id/cancel", mealPlanHandler.CancelMealPlan)
			mealPlans.PUT("/:id/days/:dayId/skip", mealPlanHandler.SkipMealPlanDay)
			// v2 refund workflow: the customer's RBI-required medium choice (wallet | source).
			mealPlans.POST("/:id/days/:dayId/refund-medium", mealPlanHandler.CustomerChooseRefundMedium)
			mealPlans.POST("/:id/days/:dayId/confirm-received", payoutHoldHandler.ConfirmMealPlanDayReceived) // #387
			mealPlans.POST("/:id/verify-payment", mealPlanHandler.VerifyMealPlanPayment)
		}

		// Tiffin bulk confirm (#387) — its own group because a static segment can't
		// share the /orders/:id or /meal-plans/:id wildcard slot (httprouter).
		tiffin := v1.Group("/tiffin")
		tiffin.Use(bffAuth(bffKey, bffWindow))
		{
			tiffin.POST("/confirm-today", payoutHoldHandler.ConfirmTodaysTiffin) // #387
		}

		// Group / office orders (#46). Public invite preview by token + authed
		// accept; the rest scoped to participants inside the handlers.
		v1.GET("/group-invites/:token", groupOrderHandler.GroupJoinPreview)
		v1.POST("/group-invites/:token/accept", bffAuth(bffKey, bffWindow), groupOrderHandler.JoinGroupOrder)
		groupOrders := v1.Group("/group-orders")
		groupOrders.Use(bffAuth(bffKey, bffWindow))
		{
			groupOrders.POST("", groupOrderHandler.CreateGroupOrder)
			groupOrders.GET("", groupOrderHandler.GetMyGroupOrders)
			groupOrders.GET("/:id", groupOrderHandler.GetGroupOrder)
			groupOrders.POST("/:id/items", groupOrderHandler.AddGroupItem)
			groupOrders.DELETE("/:id/items/:itemId", groupOrderHandler.RemoveGroupItem)
			groupOrders.POST("/:id/lock", groupOrderHandler.LockGroupOrder)
			groupOrders.POST("/:id/pay", groupOrderHandler.PayGroupShare)
			groupOrders.POST("/:id/pay/verify", groupOrderHandler.VerifyGroupShare)
			groupOrders.POST("/:id/cancel", groupOrderHandler.CancelGroupOrder)
			groupOrders.POST("/:id/leave", groupOrderHandler.LeaveGroupOrder)
			groupOrders.POST("/:id/confirm-received", payoutHoldHandler.ConfirmGroupOrderReceived) // #456
		}

		// Tiffin meal plans — chef side (#195). Scoped to the authed chef.
		chefMealPlans := v1.Group("/chef/meal-plans")
		chefMealPlans.Use(bffAuth(bffKey, bffWindow), middleware.KitchenScope(), middleware.RequireChef())
		{
			chefMealPlans.GET("", mealPlanHandler.GetChefMealPlanRequests)
			// One plan in ANY status + its settlement breakdown. The list is
			// status-filtered, so without this the detail screen can only open a
			// plan the chef has not yet responded to (#1029).
			chefMealPlans.GET("/:id", mealPlanHandler.GetChefMealPlan)
			chefMealPlans.POST("/:id/respond", mealPlanHandler.RespondMealPlan)
		}

		// Day-level chef actions — own static-prefix group so :dayId doesn't collide with the
		// /chef/meal-plans/:id routes above. Refund-decision resolves a ≤12h skip/cancel (v2).
		chefMealPlanDays := v1.Group("/chef/meal-plan-days")
		chefMealPlanDays.Use(bffAuth(bffKey, bffWindow), middleware.KitchenScope(), middleware.RequireChef())
		{
			chefMealPlanDays.GET("/pending-refund-decisions", mealPlanHandler.GetChefPendingRefundDecisions)
			chefMealPlanDays.POST("/:dayId/refund-decision", mealPlanHandler.ChefRefundDecision)
		}

		// Bulk subscription prep view (#50) — own group so its static paths don't
		// collide with the meal-plans :id routes.
		chefPrep := v1.Group("/chef/prep")
		chefPrep.Use(bffAuth(bffKey, bffWindow), middleware.KitchenScope(), middleware.RequireChef())
		{
			chefPrep.GET("", mealPlanHandler.GetPrepManifest)
			// What the kitchen owes next, whether or not it has become an order yet
			// — the dashboard read /chef/orders only, so a plan day was invisible
			// until its order locked 12h before service.
			chefPrep.GET("/upcoming", mealPlanHandler.GetChefUpcoming)
			chefPrep.POST("/mark", mealPlanHandler.MarkPrepBulk)
			chefPrep.POST("/day/:dayId", mealPlanHandler.MarkDayPrepared)
		}

		// Delivery staff routes — enforced with granular staff permissions
		deliveryStaff := v1.Group("/delivery/staff")
		deliveryStaff.Use(bffAuth(bffKey, bffWindow), middleware.RequireDelivery())
		{
			deliveryStaff.GET("/me", staffHandler.GetMyStaffProfile) // No permission needed — own profile
			deliveryStaff.GET("/roles", staffHandler.GetStaffRoles)  // No permission needed — role definitions
			deliveryStaff.GET("", middleware.RequireStaffPermission(models.SPViewStaff), staffHandler.ListStaff)
			deliveryStaff.POST("/invitations", middleware.RequireStaffPermission(models.SPInviteStaff), staffHandler.CreateInvitation)
			deliveryStaff.GET("/invitations", middleware.RequireStaffPermission(models.SPViewStaff), staffHandler.ListInvitations)
			deliveryStaff.PUT("/invitations/:id/revoke", middleware.RequireStaffPermission(models.SPManageStaff), staffHandler.RevokeInvitation)
			deliveryStaff.PUT("/invitations/:id/resend", middleware.RequireStaffPermission(models.SPManageStaff), staffHandler.ResendInvitation)

			// Fleet management — third-party providers
			deliveryStaff.GET("/fleet/providers", middleware.RequireStaffPermission(models.SPViewFleet), providerHandler.ListProviders)
			deliveryStaff.GET("/fleet/providers/:id", middleware.RequireStaffPermission(models.SPViewFleet), providerHandler.GetProvider)

			// Fleet management
			deliveryStaff.GET("/fleet/overview", middleware.RequireStaffPermission(models.SPViewFleet), deliveryHandler.FleetOverview)
			deliveryStaff.GET("/fleet/partners", middleware.RequireStaffPermission(models.SPViewDeliveryPartners), deliveryHandler.AdminGetDeliveryPartners)
			deliveryStaff.GET("/fleet/partners/:id", middleware.RequireStaffPermission(models.SPViewDeliveryPartners), deliveryHandler.GetPartnerDetail)
		}

		registerDriverSelfService(v1, bffAuth(bffKey, bffWindow))

		// Individual delivery-driver self-service group (distinct from the
		// fleet/staff group above). Currently hosts the DPDP Act 2023
		// data-subject endpoints; future per-driver self endpoints attach here.
		driver := v1.Group("/driver")
		driver.Use(bffAuth(bffKey, bffWindow), middleware.RequireDelivery())
		{
			driverDPDPHandler := handlers.NewDriverDPDPHandler()
			driver.POST("/onboarding/assist", handlers.OnboardingAssist("vehicle"))
			driver.GET("/me/export", driverDPDPHandler.ExportMyData)
			driver.POST("/me/delete", accountLifecycle.DeleteAccount)
			driver.GET("/me/deletion-eligibility", accountLifecycle.DeletionEligibility)
			driver.POST("/me/deactivate", accountLifecycle.Deactivate)
			driver.POST("/me/reactivate", accountLifecycle.Reactivate)
		}

		// Chef promotion routes (featured ads)
		chefPromotion := v1.Group("/chef/promotion")
		chefPromotion.Use(bffAuth(bffKey, bffWindow), middleware.KitchenScope(), middleware.RequireChef())
		{
			chefPromotion.GET("/pricing", promotionHandler.GetFeaturedAdPricing)
			chefPromotion.POST("/purchase", promotionHandler.PurchaseFeaturedAd)
			chefPromotion.POST("/confirm", promotionHandler.ConfirmFeaturedAd)
			chefPromotion.GET("/history", promotionHandler.GetMyPromotions)
		}

		// Chef subscription routes (chef role required)
		chefSubscription := v1.Group("/chef/subscription")
		chefSubscription.Use(bffAuth(bffKey, bffWindow), middleware.KitchenScope(), middleware.RequireChef())
		{
			chefSubscription.GET("", subscriptionHandler.GetSubscription)
			chefSubscription.GET("/plans", subscriptionHandler.GetAvailablePlans)
			chefSubscription.POST("/choose-plan", subscriptionHandler.ChoosePlan)
			chefSubscription.POST("/plan", subscriptionHandler.ChoosePlan) // Alias
			chefSubscription.POST("/cancel", subscriptionHandler.CancelSubscription)
			chefSubscription.PUT("/change-plan", subscriptionHandler.ChangePlan)
			chefSubscription.PUT("/tier", subscriptionHandler.ChangeTier) // #44 premium upgrade/downgrade
			chefSubscription.GET("/invoices", subscriptionHandler.GetInvoices)
			chefSubscription.GET("/earnings", subscriptionHandler.GetEarningsSummary)
		}

		// Payment routes (authenticated). Rate-limited per-user to defend
		// against credential-theft abuse: stolen tokens shouldn't be able to
		// fire bulk refund/verify floods even though the gateway itself is
		// idempotent.
		paymentLimit := middleware.RateLimitByUser(2, 5) // 2 rps sustained, 5 burst per user
		orderPayments := v1.Group("/payments")
		orderPayments.Use(bffAuth(bffKey, bffWindow), paymentLimit)
		{
			orderPayments.POST("/order/:orderId/create", paymentHandler.CreateOrderPayment)
			orderPayments.POST("/order/:orderId/payto", paymentHandler.ResumePayTo)
			orderPayments.POST("/order/:orderId/verify", paymentHandler.VerifyPayment)
			orderPayments.POST("/order/:orderId/refund", paymentHandler.InitiateRefund)
			// Post-delivery tips (#45) — 100% pass-through to chef/rider.
			orderPayments.POST("/order/:orderId/tip", tipHandler.CreateOrderTip)
			orderPayments.POST("/tip/:tipId/verify", tipHandler.VerifyTip)
		}

		// Credit quoting is read-only and idempotent, and the checkout sliders call
		// it as the customer drags. It must NOT sit under the 2 rps limiter above,
		// which is sized for the money-moving endpoints and would throttle a normal
		// slider interaction into failure.
		quoteLimit := middleware.RateLimitByUser(20, 40)
		orderQuotes := v1.Group("/payments")
		orderQuotes.Use(bffAuth(bffKey, bffWindow), quoteLimit)
		{
			orderQuotes.POST("/order/:orderId/quote", paymentHandler.QuoteOrderCredit)
		}

		// Admin routes. Gated on BOTH the admin role AND the internal identity
		// pool (defense-in-depth): the role is a DB column, but the pool is bound
		// into the BFF signature, so an admin-role user who authenticated through
		// the customer/business pool cannot reach admin endpoints — only the
		// internal Keycloak realm can. (#468 LOW: RequirePool on /admin.)
		admin := v1.Group("/admin")
		admin.Use(bffAuth(bffKey, bffWindow), middleware.RequirePool(models.PoolInternal), middleware.RequireAdmin())
		{
			// Dashboard
			admin.POST("/onboarding/assist", middleware.RequireStaffPermission(models.SPInviteStaff), handlers.OnboardingAssist("staff"))
			admin.GET("/stats", adminHandler.GetStats)
			admin.GET("/activities", adminHandler.GetActivities)
			admin.GET("/analytics", adminHandler.GetAnalytics)

			// User management
			admin.GET("/users", adminHandler.GetUsers)
			admin.GET("/users/:id", adminHandler.GetUser)
			admin.PUT("/users/:id/suspend", adminHandler.SuspendUser)
			admin.PUT("/users/:id/activate", adminHandler.ActivateUser)

			// Chef management
			admin.GET("/chefs", adminHandler.GetChefs)
			admin.GET("/chefs/fssai-locked", adminHandler.GetFSSAILockedChefs)
			// FSSAI filing requests — the operator queue for the in-app service.
			adminFssai := handlers.NewAdminFssaiHandler()
			admin.GET("/fssai/requests", adminFssai.ListFssaiRequests)
			admin.GET("/fssai/requests/:id", adminFssai.GetFssaiRequest)
			admin.PATCH("/fssai/requests/:id", adminFssai.UpdateFssaiRequest)
			admin.POST("/fssai/requests/:id/license", adminFssai.UploadFssaiLicense)

			// Test-chef mode: flip a kitchen between live and sandbox, browse
			// and purge its debugging sessions, and manage who may see sandbox
			// kitchens at all.
			admin.PATCH("/chefs/:id/mode", testModeHandler.SetChefMode)
			admin.GET("/chefs/:id/test-sessions", testModeHandler.GetChefTestSessions)
			admin.DELETE("/test-sessions/:id", testModeHandler.PurgeTestSession)
			admin.GET("/test-mode-policy", testModeHandler.GetTestModePolicy)
			admin.PUT("/test-mode-policy", testModeHandler.UpdateTestModePolicy)

			// Customer wallet — admin view + audited adjustment (#33)
			admin.GET("/wallet/:userId", adminHandler.GetCustomerWallet)
			admin.POST("/wallet/:userId/adjust", adminHandler.AdjustWallet)

			// Wallet -> ledger migration (docs/wallet-ledger-plan.md): one-time opening
			// backfill (idempotent) + shadow-phase reconcile status (read-only). Audited.
			admin.POST("/ledger/backfill", adminHandler.BackfillLedger)
			admin.GET("/ledger/reconcile", adminHandler.LedgerReconcileStatus)

			// Payout release queue (#388) — list eligible holds + release / withhold
			// / reverse (single + bulk). Money stays behind the escrow flags; audited.
			// Cancellation arbitration queue (#480): disputes + vendor timeouts.
			admin.GET("/cancel-requests", cancellationHandler.GetAdminCancellationRequests)
			admin.POST("/cancel-requests/:id/resolve", cancellationHandler.ResolveCancellationAdmin)
			// Money-release surface — gated on the granular SPManagePayouts
			// staff-permission (super_admin only) on top of the group's
			// RequireAdmin + internal-pool checks (#515 / #461 step 2).
			payoutPerm := middleware.RequireStaffPermission(models.SPManagePayouts)
			admin.GET("/payouts/pending", payoutPerm, adminPayoutHandler.GetPendingPayouts)
			admin.POST("/payouts/:aggType/:id/release", payoutPerm, adminPayoutHandler.ReleasePayout)
			admin.POST("/payouts/:aggType/:id/withhold", payoutPerm, adminPayoutHandler.WithholdPayout)
			admin.POST("/payouts/:aggType/:id/reverse", payoutPerm, adminPayoutHandler.ReversePayout)
			admin.POST("/payouts/release-bulk", payoutPerm, adminPayoutHandler.BulkReleasePayouts)
			// Blocked-chef visibility + the per-chef automation switch (#747).
			admin.GET("/payouts/blocked-chefs", payoutPerm, adminPayoutHandler.GetBlockedChefs)

			// Cashfree Payouts rail — credentials, the approval queue, and the
			// auto-disburse flag. Behind the same payout permission as the
			// escrow-release queue above: both move money to chefs.
			payoutRailHandler := handlers.NewAdminPayoutRailHandler()
			admin.GET("/payouts/cashfree/status", payoutPerm, payoutRailHandler.GetCashfreePayoutStatus)
			admin.PUT("/payouts/cashfree/keys", payoutPerm, payoutRailHandler.UpdateCashfreePayoutKeys)
			admin.GET("/payouts/batches", payoutPerm, payoutRailHandler.ListPayoutBatches)
			admin.POST("/payouts/batches/:batchId/approve", payoutPerm, payoutRailHandler.ApprovePayoutBatch)
			admin.POST("/payouts/batches/:batchId/cancel", payoutPerm, payoutRailHandler.CancelPayoutBatch)
			// Moves real money. Deliberately separate from approve, so the act
			// that disburses is always an explicit call of its own.
			admin.POST("/payouts/batches/:batchId/execute", payoutPerm, payoutRailHandler.ExecutePayoutBatch)
			admin.POST("/payouts/statements/:statementId/prepare", payoutPerm, payoutRailHandler.PrepareStatementPayout)
			admin.GET("/payouts/settings", payoutPerm, payoutRailHandler.GetPayoutSettings)
			admin.PUT("/payouts/settings", payoutPerm, payoutRailHandler.UpdatePayoutSettings)
			admin.PUT("/chefs/:id/payout-automation", payoutPerm, adminPayoutHandler.SetPayoutAutomation)
			admin.PUT("/chefs/:id/disburse-automation", payoutPerm, payoutRailHandler.SetChefDisburseAutomation)
			admin.PUT("/chefs/:id/easy-split-mode", payoutPerm, payoutRailHandler.SetChefEasySplitMode)
			admin.PUT("/chefs/easy-split-mode", payoutPerm, payoutRailHandler.SetEasySplitModeBulk)
			// Reads behind the Easy Split control surface in tesserix-home (#1085):
			// who can be split-paid, and which rail settled each paid order.
			admin.GET("/payouts/easy-split/roster", payoutPerm, payoutRailHandler.GetEasySplitRoster)
			admin.GET("/payouts/easy-split/orders", payoutPerm, payoutRailHandler.GetEasySplitOrders)
			// Per-chef payout surface: destination + the rail's verdict on it,
			// a status re-read, and the sandbox-only test bank account seeder.
			admin.GET("/chefs/:id/payout-profile", payoutPerm, payoutRailHandler.GetChefPayoutProfile)
			admin.POST("/chefs/:id/payout-methods/refresh", payoutPerm, payoutRailHandler.RefreshChefPayoutMethod)
			admin.POST("/chefs/:id/payout-methods/test-bank", payoutPerm, payoutRailHandler.SeedChefTestBankAccount)
			// Easy Split: register the chef's destination as a split vendor and
			// re-read Cashfree's verification verdict on it.
			admin.POST("/chefs/:id/easy-split/register", payoutPerm, payoutRailHandler.RegisterChefEasySplitVendor)
			admin.POST("/chefs/:id/easy-split/refresh", payoutPerm, payoutRailHandler.RefreshChefEasySplitVendor)
			// The company's own settlement account — stored in Secret Manager,
			// always rendered masked.
			admin.GET("/platform/settlement-account", payoutPerm, payoutRailHandler.GetPlatformSettlementAccount)
			admin.PUT("/platform/settlement-account", payoutPerm, payoutRailHandler.SetPlatformSettlementAccount)

			// Review moderation (#35) — list, hide, unhide (audited; recomputes rating)
			admin.GET("/reviews", adminHandler.AdminListReviews)
			// User-report triage queue (App Review 1.2). Apple asks for reports
			// to be acted on, not merely collected — this is where that happens.
			admin.GET("/reports", moderationHandler.AdminListReports)
			admin.POST("/reports/:id/resolve", moderationHandler.AdminResolveReport)

			admin.PUT("/reviews/:id/hide", adminHandler.AdminHideReview)
			admin.PUT("/reviews/:id/unhide", adminHandler.AdminUnhideReview)
			admin.POST("/chefs/:id/fssai-override", adminHandler.OverrideFSSAILock)
			admin.DELETE("/chefs/:id/fssai-override", adminHandler.ClearFSSAILockOverride)
			admin.POST("/chefs/:id/fssai-reminder", adminHandler.SendFSSAIRenewalReminder)
			admin.GET("/fssai-expiry-backfill", adminHandler.FSSAIExpiryBackfill)
			admin.POST("/fssai-expiry-backfill", adminHandler.FSSAIExpiryBackfill)
			admin.PUT("/chefs/:id/verify", adminHandler.VerifyChef)
			admin.PUT("/chefs/:id/reject", adminHandler.RejectChef)
			admin.PUT("/chefs/:id/suspend", adminHandler.SuspendChef)
			admin.GET("/chefs/:id/documents", adminHandler.GetChefDocuments)
			admin.GET("/chefs/:id/expenses", adminChefExpensesHandler.GetChefExpenses)
			admin.PUT("/documents/:docId/verify", adminHandler.VerifyChefDocument)

			// Order management
			admin.GET("/orders", adminHandler.GetAllOrders)
			admin.GET("/orders/:id", adminHandler.GetOrderDetails)

			// Tiffin meal-plan oversight (#199) — read-only, platform-wide
			admin.GET("/meal-plans", mealPlanHandler.AdminListMealPlans)
			admin.GET("/meal-plans/:id", mealPlanHandler.AdminGetMealPlan)
			// Delivery-failed meal-plan day resolution (#393 slice B) — admin confirms
			// fault; money executes (chef paid vs full day refund) + plan completes.
			admin.POST("/meal-plan-days/:dayId/resolve-delivery-failure", mealPlanHandler.AdminResolveDayDeliveryFailure)
			// Customer day-skip review (#422) — admin approves (partial refund: food minus
			// the platform fee) or rejects (day returns to confirmed) a pending skip.
			admin.POST("/meal-plan-days/:dayId/approve-skip", mealPlanHandler.AdminApproveMealPlanDaySkip)
			admin.POST("/meal-plan-days/:dayId/reject-skip", mealPlanHandler.AdminRejectMealPlanDaySkip)
			// v2 refund workflow: list customer-chose-original days awaiting payout, and EXECUTE
			// the gateway refund. The customer chose the medium (RBI); the admin only executes.
			admin.GET("/meal-plan-days/pending-refunds", mealPlanHandler.GetAdminPendingRefunds)
			admin.POST("/meal-plan-days/:dayId/execute-refund", mealPlanHandler.AdminExecuteMealPlanDayRefund)

			// Refund policy v3 (#834). Chef cancellation levies: the queue plus the
			// waiver, which is what keeps an auto-fine defensible when a cancellation
			// was a genuine emergency. Credit notes: the GST reversal artefacts the
			// filing adjustment is built from.
			admin.GET("/chef-penalties", chefPenaltyHandler.ListChefPenalties)
			admin.POST("/chef-penalties/:id/waive", chefPenaltyHandler.WaiveChefPenalty)
			admin.GET("/credit-notes", chefPenaltyHandler.ListCreditNotes)

			// Promotions (featured ads)
			admin.GET("/promotions", promotionHandler.AdminListPromotions)
			admin.GET("/promotions/stats", promotionHandler.AdminGetPromotionStats)

			// Delivery management
			admin.GET("/delivery/stats", deliveryHandler.AdminGetDeliveryStats)
			admin.GET("/delivery/list", deliveryHandler.AdminListDeliveries)
			admin.GET("/delivery/partners", deliveryHandler.AdminGetDeliveryPartners)
			admin.GET("/delivery/partners/:id", deliveryHandler.GetPartnerDetail)

			// Delivery provider management
			admin.GET("/delivery/providers", providerHandler.ListProviders)
			admin.GET("/delivery/providers/:id", providerHandler.GetProvider)
			admin.POST("/delivery/providers", providerHandler.CreateProvider)
			admin.PUT("/delivery/providers/:id", providerHandler.UpdateProvider)
			admin.DELETE("/delivery/providers/:id", providerHandler.DeleteProvider)
			admin.PUT("/delivery/providers/:id/toggle", providerHandler.ToggleProvider)
			admin.POST("/delivery/providers/:id/test", providerHandler.TestConnection)
			admin.GET("/delivery/providers/:id/stats", providerHandler.GetProviderStats)

			// Delivery-intelligence cost/usage (#699) — requests, tiers, expenses.
			admin.GET("/delivery/intelligence", adminHandler.GetDeliveryIntelligence)

			// Delivery zone management
			admin.GET("/delivery/zones", deliveryHandler.ListZones)
			admin.POST("/delivery/zones", deliveryHandler.CreateZone)
			admin.PUT("/delivery/zones/:id", deliveryHandler.UpdateZone)
			admin.DELETE("/delivery/zones/:id", deliveryHandler.DeleteZone)

			// Staff management — enforced with granular staff permissions
			admin.GET("/staff/me", staffHandler.GetMyStaffProfile) // No permission needed — own profile
			admin.GET("/staff/roles", staffHandler.GetStaffRoles)  // No permission needed — role definitions
			admin.GET("/staff", middleware.RequireStaffPermission(models.SPViewStaff), staffHandler.ListStaff)
			admin.GET("/staff/:id", middleware.RequireStaffPermission(models.SPViewStaff), staffHandler.GetStaffMember)
			admin.PUT("/staff/:id/role", middleware.RequireStaffPermission(models.SPManageStaff), staffHandler.UpdateStaffRole)
			admin.PUT("/staff/:id/deactivate", middleware.RequireStaffPermission(models.SPManageStaff), staffHandler.DeactivateStaff)
			admin.PUT("/staff/:id/reactivate", middleware.RequireStaffPermission(models.SPManageStaff), staffHandler.ReactivateStaff)
			admin.POST("/staff/invitations", middleware.RequireStaffPermission(models.SPInviteStaff), staffHandler.CreateInvitation)
			admin.GET("/staff/invitations", middleware.RequireStaffPermission(models.SPViewStaff), staffHandler.ListInvitations)
			admin.PUT("/staff/invitations/:id/revoke", middleware.RequireStaffPermission(models.SPManageStaff), staffHandler.RevokeInvitation)
			admin.PUT("/staff/invitations/:id/resend", middleware.RequireStaffPermission(models.SPManageStaff), staffHandler.ResendInvitation)

			// Payment gateway — Cashfree (India)

			// Payment gateway — Cashfree (India, second gateway). Per-mode
			// credential slots like Cashfree: ?mode=live|test on the status read,
			// "mode" in the body on the write.
			admin.GET("/payment-gateway/cashfree/status", adminHandler.GetCashfreeGatewayStatus)
			admin.PUT("/payment-gateway/cashfree/keys", adminHandler.UpdateCashfreeGatewayKeys)

			// Payment gateway — Stripe (international)
			admin.GET("/payment-providers", adminHandler.ListPaymentProviders)
			admin.POST("/payment-providers/:provider/activate", adminHandler.ActivatePaymentProvider)
			admin.POST("/payment-providers/:provider/disable", adminHandler.DisablePaymentProvider)
			admin.GET("/payment-gateway/stripe/status", adminHandler.GetStripeGatewayStatus)
			admin.PUT("/payment-gateway/stripe/keys", adminHandler.UpdateStripeGatewayKeys)

			// Tax rule CRUD — per-country, optional per-region rules used
			// by the order pipeline and rendered on the invoice.
			admin.GET("/tax-rates", taxHandler.AdminListTaxRates)
			admin.POST("/tax-rates", taxHandler.AdminUpsertTaxRate)
			admin.DELETE("/tax-rates/:id", taxHandler.AdminDeleteTaxRate)

			// Pricing sandbox — models an order end to end at the CURRENT rates,
			// for every fulfilment mode and refund tier, using the same functions
			// that charge and refund. Read-only: it moves no money.
			admin.POST("/pricing/simulate", pricingSimulatorHandler.SimulatePricing)

			// Security policy + API keys
			admin.GET("/security/policy", securityHandler.AdminGetSecurityPolicy)
			admin.PUT("/security/policy", securityHandler.AdminUpdateSecurityPolicy)
			admin.GET("/security/api-keys", securityHandler.AdminListApiKeys)
			admin.POST("/security/api-keys", securityHandler.AdminCreateApiKey)
			admin.DELETE("/security/api-keys/:id", securityHandler.AdminRevokeApiKey)

			// Platform policy — commission, delivery fees, operating hours
			admin.GET("/platform/policy", platformHandler.AdminGetPolicy)
			admin.PUT("/platform/policy", platformHandler.AdminUpdatePolicy)

			// CSV exports for reporting / data review
			admin.GET("/exports/users.csv", exportsHandler.ExportUsers)
			admin.GET("/exports/orders.csv", exportsHandler.ExportOrders)
			admin.GET("/exports/revenue.csv", exportsHandler.ExportRevenue)

			// Audit log viewer
			admin.GET("/audit-logs", securityHandler.AdminListAuditLogs)

			// Settings
			admin.GET("/settings", adminHandler.GetSettings)
			admin.PUT("/settings", adminHandler.UpdateSettings)

			// Subscription pricing (#44) — structured editor over the
			// subscription.{CC}.chef.* settings keys (standard + premium).
			admin.GET("/subscription-pricing", adminHandler.GetSubscriptionPricing)
			admin.PUT("/subscription-pricing", adminHandler.UpdateSubscriptionPricing)

			// Referral program config (#38) — reward amounts + monthly spend cap.
			// Order issues (#37) — review queue + assisted refund approval + config.
			// #613 — read-only delivery-failure resolution queue: pending delivery_failed
			// OrderIssues + failed meal-plan days + failed group orders, for the admin surface
			// that drives the resolve-delivery-failure endpoints below.
			admin.GET("/delivery-failures", orderIssueHandler.AdminListDeliveryFailures)
			admin.GET("/order-issues", orderIssueHandler.AdminListIssues)
			admin.POST("/order-issues/:issueId/resolve", orderIssueHandler.AdminResolveIssue)
			admin.POST("/order-issues/:issueId/reject", orderIssueHandler.AdminRejectIssue)
			// #393 slice 3 — admin confirms fault on a delivery-failure issue → execute policy.
			admin.POST("/order-issues/:issueId/resolve-delivery-failure", orderIssueHandler.AdminResolveDeliveryFailure)
			// #594 slice B — admin confirms fault on a delivery-FAILED group order → refund
			// participants + reverse chef payout, or pay the chef, per fault.
			admin.POST("/group-orders/:groupId/resolve-delivery-failure", groupOrderHandler.AdminResolveGroupDeliveryFailure)
			admin.GET("/order-issue/config", adminHandler.GetOrderIssueConfig)
			admin.PUT("/order-issue/config", adminHandler.UpdateOrderIssueConfig)

			// Customer refund-abuse investigation queue (#937). Every order-scoped guard
			// on the issue path is blind to a customer claiming a little on many orders;
			// this is the customer-scoped view, and the only place an account is actioned.
			admin.GET("/customer-risk", adminHandler.GetCustomerRiskQueue)
			admin.GET("/customer-risk/config", adminHandler.GetCustomerRiskConfig)
			admin.PUT("/customer-risk/config", adminHandler.UpdateCustomerRiskConfig)
			admin.GET("/customer-risk/:userId", adminHandler.GetCustomerRiskDetail)
			admin.POST("/customer-risk/:userId/review", adminHandler.ReviewCustomerRisk)
			admin.POST("/customer-risk/:userId/recompute", adminHandler.RecomputeCustomerRiskProfile)

			admin.GET("/referral/config", adminHandler.GetReferralConfig)
			admin.PUT("/referral/config", adminHandler.UpdateReferralConfig)
			// Chef-refers-chef program + chef loyalty (points → cashback) config,
			// and the kitchen-referral oversight list.
			admin.GET("/chef-referral/config", adminHandler.GetChefReferralProgramConfig)
			admin.PUT("/chef-referral/config", adminHandler.UpdateChefReferralProgramConfig)
			admin.GET("/chef-referrals", adminHandler.ListChefReferrals)
			// Loyalty program (#40) — config + analytics.
			admin.GET("/loyalty/config", adminHandler.GetLoyaltyConfig)
			admin.PUT("/loyalty/config", adminHandler.UpdateLoyaltyConfig)
			admin.GET("/loyalty/analytics", adminHandler.GetLoyaltyAnalytics)
			admin.POST("/loyalty/grant", adminHandler.GrantLoyaltyPoints)
			// In-app messaging mediation (#53) — the relay inbox.
			admin.GET("/messages/inbox", messagingHandler.AdminInbox)
			admin.POST("/messages/:id/relay", messagingHandler.AdminRelayMessage)
			admin.POST("/messages/:id/block", messagingHandler.AdminBlockMessage)
			admin.POST("/conversations/:id/send", messagingHandler.AdminSendMessage)
			// Communications audit read (#312) — list all conversations + full
			// transcripts (every status) + compliance export. Admin-only.
			admin.GET("/conversations", messagingHandler.AdminListConversations)
			admin.GET("/conversations/:id", messagingHandler.AdminConversationTranscript)
			admin.GET("/conversations/:id/export", messagingHandler.AdminExportConversation)
			// Marketing campaigns (#56) — compose, segment, lifecycle.
			admin.GET("/campaigns", adminHandler.ListCampaigns)
			admin.POST("/campaigns", adminHandler.CreateCampaign)
			admin.POST("/campaigns/preview", adminHandler.PreviewCampaignSegment)
			admin.GET("/campaigns/:id", adminHandler.GetCampaign)
			admin.PUT("/campaigns/:id", adminHandler.UpdateCampaign)
			admin.DELETE("/campaigns/:id", adminHandler.DeleteCampaign)
			admin.POST("/campaigns/:id/cancel", adminHandler.CancelCampaign)
			admin.POST("/campaigns/:id/schedule", adminHandler.ScheduleCampaign)
			admin.POST("/campaigns/:id/send", adminHandler.SendCampaignNow)
			admin.POST("/campaigns/:id/test", adminHandler.TestSendCampaign)
			admin.GET("/campaigns/:id/metrics", adminHandler.GetCampaignMetrics)
			// Win-back program (#42) — config + reactivation analytics.
			admin.GET("/winback/config", adminHandler.GetWinbackConfig)
			admin.PUT("/winback/config", adminHandler.UpdateWinbackConfig)
			admin.GET("/winback/analytics", adminHandler.GetWinbackAnalytics)

			// Approval/Review workflow
			admin.GET("/approvals", approvalHandler.GetApprovalRequests)
			admin.GET("/approvals/counts", approvalHandler.GetApprovalCounts)
			admin.GET("/approvals/:id", approvalHandler.GetApprovalRequest)
			admin.PUT("/approvals/:id/approve", approvalHandler.ApproveRequest)
			admin.POST("/approvals/bulk-approve", approvalHandler.BulkApproveRequests)
			admin.PUT("/approvals/:id/reject", approvalHandler.RejectRequest)
			admin.PUT("/approvals/:id/request-info", approvalHandler.RequestMoreInfo)
			admin.GET("/approvals/:id/history", approvalHandler.GetApprovalHistory)
			admin.GET("/approvals/:id/documents/:docId", approvalHandler.GetDocumentDownload)

			// Support ticket management
			admin.GET("/support/tickets", supportHandler.AdminGetTickets)
			admin.GET("/support/tickets/:id", supportHandler.AdminGetTicket)
			admin.PUT("/support/tickets/:id/assign", supportHandler.AdminAssignTicket)
			admin.PUT("/support/tickets/:id/status", supportHandler.AdminUpdateTicketStatus)
			admin.POST("/support/tickets/:id/messages", supportHandler.AdminAddMessage)
			admin.GET("/support/stats", supportHandler.AdminGetSupportStats)

			// Promo code management
			admin.GET("/promos", promoHandler.AdminListPromos)
			admin.POST("/promos", promoHandler.AdminCreatePromo)
			admin.PUT("/promos/:id", promoHandler.AdminUpdatePromo)
			admin.DELETE("/promos/:id", promoHandler.AdminDeletePromo)
			admin.GET("/promos/:id/usage", promoHandler.AdminGetPromoUsage)
			admin.GET("/promos/:id/analytics", promoHandler.AdminGetPromoAnalytics)

			// Subscription management
			admin.GET("/subscriptions", subscriptionHandler.AdminGetSubscriptions)
			admin.GET("/subscriptions/stats", subscriptionHandler.AdminGetSubscriptionStats)
			admin.GET("/subscriptions/:id", subscriptionHandler.AdminGetSubscription)
			admin.GET("/invoices", subscriptionHandler.AdminListInvoices)
		}

		// Addresses
		addresses := v1.Group("/addresses")
		addresses.Use(bffAuth(bffKey, bffWindow))
		{
			addresses.GET("", addressHandler.GetAddresses)
			addresses.POST("", addressHandler.CreateAddress)
			addresses.POST("/:id/cart-availability", addressHandler.CartAvailability)
			addresses.PUT("/:id", addressHandler.UpdateAddress)
			addresses.DELETE("/:id", addressHandler.DeleteAddress)
		}

		// Payment methods
		payments := v1.Group("/payment-methods")
		payments.Use(bffAuth(bffKey, bffWindow))
		{
			// payments.GET("", paymentHandler.GetPaymentMethods)
			// payments.POST("", paymentHandler.AddPaymentMethod)
			// payments.DELETE("/:id", paymentHandler.RemovePaymentMethod)
			// payments.PUT("/:id/default", paymentHandler.SetDefaultPaymentMethod)
		}

		// Customer profile & onboarding
		customer := v1.Group("/customer")
		customer.Use(bffAuth(bffKey, bffWindow))
		{
			customer.GET("/profile", customerHandler.GetCustomerProfile)
			customer.PUT("/profile", customerHandler.UpdateCustomerProfile)
			customer.POST("/avatar", customerHandler.UploadAvatar)
			customer.PUT("/currency", currencyHandler.SetPreferredCurrency)
			customer.POST("/onboarding/assist", middleware.RequirePool(models.PoolCustomer), handlers.OnboardingAssist("customer"))
			customer.GET("/onboarding/status", customerHandler.GetOnboardingStatus)
			customer.POST("/onboarding/complete", customerHandler.CompleteOnboarding)
			customer.POST("/onboarding/skip", customerHandler.SkipOnboarding)

			// DPDP Act 2023 data-subject endpoints (parity with the chef flow):
			// /me/export dumps all rows tied to the customer; /me/delete
			// soft-deletes with a 30-day retention window.
			customerDPDPHandler := handlers.NewCustomerDPDPHandler()
			customer.GET("/me/export", customerDPDPHandler.ExportMyData)
			// /me/delete keeps its path (already shipped in the customer app)
			// but now runs the lifecycle handler: blocker checks, the
			// restore window and GIP credential teardown.
			customer.POST("/me/delete", accountLifecycle.DeleteAccount)
			customer.GET("/me/deletion-eligibility", accountLifecycle.DeletionEligibility)
			customer.POST("/me/deactivate", accountLifecycle.Deactivate)
			customer.POST("/me/reactivate", accountLifecycle.Reactivate)

			// Store-credit wallet (#33)
			// v2 refund workflow: the customer's refunds awaiting their medium choice.
			customer.GET("/meal-plan-refund-choices", mealPlanHandler.GetCustomerPendingRefundChoices)
			customer.GET("/wallet", walletHandler.GetWallet)
			customer.GET("/wallet/transactions", walletHandler.GetWalletTransactions)

			// Loyalty points & streaks (#40)
			customer.GET("/loyalty", loyaltyHandler.GetLoyalty)
			customer.GET("/loyalty/transactions", loyaltyHandler.GetLoyaltyTransactions)
			customer.POST("/loyalty/redeem", loyaltyHandler.RedeemLoyalty)

			// In-app messaging (#53) — admin-mediated, order-scoped.
			customer.POST("/orders/:id/messages", messagingHandler.CustomerSendMessage)
			customer.GET("/orders/:id/messages", messagingHandler.CustomerListMessages)
			customer.POST("/orders/:id/attachments", messagingHandler.CustomerUploadAttachment)

			// Referral program (#38)
			customer.GET("/referral", referralHandler.GetMyReferral)
			customer.GET("/referral/history", referralHandler.GetReferralHistory)
			customer.POST("/referral/accept", referralHandler.AcceptReferral)

			// Win-back offer (#42) — active offer for the in-app banner.
			customer.GET("/winback/active", winbackHandler.GetActiveWinback)
		}

		// Reviews (authenticated customers)
		reviews := v1.Group("/reviews")
		reviews.Use(bffAuth(bffKey, bffWindow))
		{
			reviews.POST("", reviewHandler.CreateReview)
			reviews.GET("/order/:orderId", reviewHandler.GetOrderReview)
			reviews.PATCH("/:id", reviewHandler.UpdateReview)
			reviews.DELETE("/:id", reviewHandler.DeleteReview)
		}

		// Favorites (authenticated customers)
		favorites := v1.Group("/favorites")
		favorites.Use(bffAuth(bffKey, bffWindow))
		{
			favorites.GET("/chefs", favoriteHandler.ListFavoriteChefs)
			favorites.GET("/chefs/ids", favoriteHandler.ListFavoriteChefIDs)
			favorites.POST("/chefs", favoriteHandler.AddFavoriteChef)
			favorites.DELETE("/chefs/:chefId", favoriteHandler.RemoveFavoriteChef)

			// Favorite dishes / menu items (#237)
			favorites.GET("/dishes", favoriteHandler.ListFavoriteDishes)
			favorites.GET("/dishes/ids", favoriteHandler.ListFavoriteDishIDs)
			favorites.POST("/dishes", favoriteHandler.AddFavoriteDish)
			favorites.DELETE("/dishes/:menuItemId", favoriteHandler.RemoveFavoriteDish)
		}

		// Kitchens the customer subscribes to (uncapped, unlike favorites).
		chefSubs := v1.Group("/me/chef-subscriptions")
		chefSubs.Use(bffAuth(bffKey, bffWindow))
		{
			chefSubs.GET("", chefAudienceHandler.ListSubscriptions)
		}

		// Realtime — mints the ticket a client spends on a /ws/* upgrade.
		realtime := v1.Group("/realtime")
		realtime.Use(bffAuth(bffKey, bffWindow))
		{
			realtime.POST("/ws-ticket", handlers.NewWSTicketHandler(bffKey).Mint)
		}

		// Notifications
		notifications := v1.Group("/notifications")
		notifications.Use(bffAuth(bffKey, bffWindow))
		{
			notifications.GET("", notificationHandler.GetNotifications)
			notifications.GET("/unread-count", notificationHandler.GetUnreadCount)
			notifications.GET("/ws", notificationHandler.StreamNotificationsWS)
			// Same stream over SSE, for clients whose network drops the WS upgrade.
			notifications.GET("/sse", notificationHandler.StreamNotificationsSSE)
			notifications.PUT("/:id/read", notificationHandler.MarkAsRead)
			notifications.PUT("/read-all", notificationHandler.MarkAllAsRead)
			// Per-user opt-in/out by category — dispatch checks these
			// before email/push so users can mute non-critical channels.
			notifications.GET("/preferences", notificationHandler.GetPreferences)
			notifications.PUT("/preferences", notificationHandler.UpdatePreference)
		}
	}

	return r
}

// RoleToPermissions returns permissions for debugging
func RoleToPermissions(role models.UserRole) []middleware.Permission {
	return middleware.RolePermissions[role]
}
