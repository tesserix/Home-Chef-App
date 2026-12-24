package config

import (
	"encoding/base64"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type StripeCredentials struct{ SecretKey, PublishableKey, WebhookSecret, KeyID string }
type StripeMarketSlots struct{ Live, Test StripeCredentials }

func stripeMarketSlotsFromEnvironment() map[string]StripeMarketSlots {
	result := map[string]StripeMarketSlots{}
	for _, country := range []string{"AU", "NZ"} {
		read := func(prefix string) StripeCredentials {
			return StripeCredentials{SecretKey: getEnv(prefix+"SECRET_KEY", ""), PublishableKey: getEnv(prefix+"PUBLISHABLE_KEY", ""), WebhookSecret: getEnv(prefix+"WEBHOOK_SECRET", ""), KeyID: getEnv(prefix+"KEY_ID", "")}
		}
		prefix := "STRIPE_" + country + "_"
		result[country] = StripeMarketSlots{Live: read(prefix), Test: read(prefix + "TEST_")}
	}
	return result
}

type Config struct {
	// Server
	Port        string
	Environment string

	// Database
	DatabaseURL string
	DBHost      string
	DBPort      string
	DBUser      string
	DBPassword  string
	DBName      string
	DBSSLMode   string

	// BFF trust — apps/auth-bff signs every inbound request with this
	// shared HMAC; the API rejects anything missing or stale.
	BFFInternalHMACKey []byte
	BFFAuthTSWindow    time.Duration

	// BFFSessionURL, when set, enables a Bearer-token fallback in the
	// BFFAuth middleware. Dev convenience for mobile/SPA clients that
	// haven't been rebuilt to route every request through the BFF proxy.
	// Leave empty in production: enforces HMAC-only access.
	BFFSessionURL string

	// OAuth (public client IDs only — the OIDC handshake lives in
	// apps/auth-bff via Google Identity Platform). Kept here because
	// some frontends still receive the public ID from server config.
	GoogleClientID string

	// GCS Storage
	GCSProjectID    string
	StorageProvider string
	S3PublicBaseURL string
	// Legacy field names remain the shared bucket references for both backends.
	GCSPublicBucket  string
	GCSPrivateBucket string

	StripeMarkets map[string]StripeMarketSlots

	// Stripe credential slots
	StripeSecretKey          string
	StripeWebhookSecret      string
	StripePublishableKey     string
	StripeKeyID              string
	StripeTestSecretKey      string
	StripeTestPublishableKey string
	StripeTestWebhookSecret  string
	StripeTestKeyID          string

	// Google Identity Platform tenants. GIP accounts are tenant-scoped, so any
	// admin-side identity operation (password reset, account deletion) has to
	// target the tenant the account actually lives in — a customer's address
	// simply does not exist in the vendor tenant, and vice versa.
	GIPCustomerTenantID string
	GIPBusinessTenantID string
	GIPDeliveryTenantID string

	// Sign in with Apple — the service-account half of the integration.
	//
	// Apple's App Review guideline 5.1.1(v) requires an app that offers Sign in
	// with Apple to call the token-revocation REST endpoint when the user
	// deletes their account. Deleting the Identity Platform user is not enough:
	// Apple keeps its own record of the app-to-Apple-ID grant, which stays live
	// under Settings → Apple ID → Sign in with Apple until it is revoked.
	//
	// AppleTeamID and AppleSignInPrivateKey are shared across every app on the
	// team — one Apple Developer team, one Sign in with Apple key. The
	// client_id is NOT shared: a native authorization code is bound to the App
	// ID that issued it, so Apple's /auth/token and /auth/revoke reject a
	// customer-app code presented with the vendor app's client_id and vice
	// versa (confirmed against Apple's Sign in with Apple docs — App ID
	// grouping shares the Team ID, not the client_id). There are two apps with
	// Sign in with Apple enabled (apps/mobile-customer, apps/mobile-vendor), so
	// there are two client ids: AppleServicesClientID for the customer app
	// (kept under its original name for backward compatibility with the
	// already-provisioned env var) and AppleServicesClientIDVendor for the
	// vendor app. A role this doesn't have a mapped client id for (delivery,
	// admin — neither offers Sign in with Apple) degrades to "not configured"
	// for that role.
	//
	// AppleSignInPrivateKey is the contents of the .p8 key downloaded from the
	// Apple Developer portal (PKCS#8 ECDSA P-256), supplied base64-encoded so
	// it survives a single-line env var / Secret Manager value.
	// Leave any of these empty to disable revocation cleanly.
	AppleTeamID                 string
	AppleKeyID                  string
	AppleServicesClientID       string // customer app (apps/mobile-customer)
	AppleServicesClientIDVendor string // vendor app (apps/mobile-vendor)
	AppleSignInPrivateKey       []byte

	// PublicAPIBaseURL is this API's externally reachable origin. Used to build
	// links we put in emails, so recipients see a hostname they recognise
	// instead of a raw provider URL.
	PublicAPIBaseURL string

	// Cashfree — the India gateway. Local-dev fallback only: production reads
	// these from GCP Secret Manager (see services.CashfreeSecretNames). LIVE slot
	// only — one set of env vars cannot describe two environments, and serving
	// them to the test slot would point sandbox orders at live credentials.
	CashfreeAppID         string
	CashfreeSecretKey     string
	CashfreeWebhookSecret string

	// Cashfree PAYOUTS — a separate product from the PG above, with its own
	// dashboard keys and hosts. Local-dev fallback only, live slot only, for the
	// same reasons; the stakes are higher here because this rail sends money OUT.
	CashfreePayoutClientID      string
	CashfreePayoutClientSecret  string
	CashfreePayoutWebhookSecret string

	// Shadowfax 3PL (from Secret Manager; empty leaves the provider disabled)
	ShadowfaxAPIToken      string
	ShadowfaxWebhookSecret string

	// Email — Resend only (the sole provider tesserix.app is SPF/DKIM-aligned for)
	ResendAPIKey string
	FromEmail    string
	FromName     string

	// Twilio
	TwilioAccountSID  string
	TwilioAuthToken   string
	TwilioPhoneNumber string

	// Redis
	RedisURL string

	// MongoDB — backs in-app chat (admin-mediated messaging) + document uploads
	// (#53). Optional: empty MongoURI disables the Mongo-backed features.
	MongoURI    string
	MongoDBName string

	// Otto support-chat (Phase 5) — the mobile support-chat proxy
	// (handlers/support_chat.go) forwards to the shared otto storefront surface.
	// OTTOURL is otto's in-cluster address; OTTOInternalAuth is the shared
	// X-Internal-Auth secret. BOTH empty ⇒ the proxy returns 503 (feature dark).
	// OTTOWSPublicBase is the public WebSocket origin the mobile app dials
	// directly (e.g. "wss://fe3dr.com"); empty ⇒ derived per-request from the
	// forwarded host.
	OTTOURL          string
	OTTOInternalAuth string
	OTTOWSPublicBase string

	// Support staff queue (otto.support.* NATS events → SupportQueueWorkflow).
	// SupportHookSecret gates the slm-router escalation/chat-started hook
	// endpoint (/internal/support/tickets/from-conversation); empty ⇒ 503.
	// SupportStaffEmail receives queue notices; AdminLiveChatURL is linked
	// from those notices.
	SupportHookSecret string
	SupportStaffEmail string
	AdminLiveChatURL  string

	// NATS
	NATSURL string
	// NATSCreds is the path to a NATS user credentials (.creds) file. Empty for
	// anonymous connections (current default); set once the cluster enforces
	// operator/JWT auth so this service authenticates as its account. See
	// Home-Chef-App#758.
	NATSCreds string

	// PostHog project key (public, write-only); empty disables server analytics.
	PostHogKey string
	// NATSStreamReplicas is the JetStream stream replica factor. 1 for local /
	// single-node dev; set to 3 in prod (3-node JetStream HA cluster).
	NATSStreamReplicas int
	// OutboxRelayInterval is how often the transactional-outbox relay scans for
	// pending events to publish.
	OutboxRelayInterval time.Duration
	// OutboxBatchSize is the max number of outbox rows claimed per scan.
	OutboxBatchSize int
	// OutboxMaxAttempts is the publish attempt cap before a row is dead-lettered
	// (kept as status='failed' for inspection/replay).
	OutboxMaxAttempts int

	// Exchange Rates APIs
	OpenExchangeRatesAppID string
	ExchangeRatesAPIKey    string

	// Feature Flags
	EnableMockMode bool
	// WalletCheckoutEnabled gates applying wallet store-credit at checkout (#141),
	// and LoyaltyCheckoutEnabled gates spending loyalty points there.
	//
	// Both default ON: a customer should always be able to spend the credit they
	// hold. The chef/driver direct-transfer top-up these rely on is now verified,
	// and credit can no longer exceed food + delivery, so the capture always still
	// covers the platform fee and GST. Each remains an emergency kill switch via
	// WALLET_CHECKOUT_ENABLED / LOYALTY_CHECKOUT_ENABLED.
	WalletCheckoutEnabled  bool
	LoyaltyCheckoutEnabled bool
	// GroupOrdersEnabled gates the group / office orders feature (#46): shared
	// cart, split payment, and consolidation. Default OFF — the multi-payer money
	// flow should be verified in the gateway sandbox before going live.
	GroupOrdersEnabled bool
	// OrderPayoutAutoReleaseEnabled gates auto-releasing a delivered regular
	// order's held chef/rider payout (#217). Default OFF — moves live
	// settlement; verify in the gateway sandbox (#218) before enabling.
	OrderPayoutAutoReleaseEnabled bool
	// MealPlanEscrowEnabled gates the tiffin meal-plan ESCROW money flow (#194):
	// upfront advance capture, refund of declined/expired days, and per-day payout
	// release on delivery. Default OFF — the negotiation handshake (#195/#196) works
	// without it; flip on only after the escrow paths are sandbox-verified.
	MealPlanEscrowEnabled bool
	// LedgerShadowEnabled dual-writes every wallet credit/debit into the double-entry
	// ledger (same DB tx) so the ledger can be reconciled against the legacy float
	// balance before reads flip over. Default OFF — enable only after the ledger schema
	// is deployed (tesserix-k8s) and opening balances are backfilled. See
	// docs/wallet-ledger-plan.md.
	LedgerShadowEnabled bool
	// MealPlanRefundFlowV2Enabled gates the v2 meal-plan / group-order refund workflow
	// (docs/meal-plan-refund-flow-design.md): 12h auto-approve vs chef Full/Half/None,
	// admin pay to wallet or original method, and the fee/GST-excluded refund base.
	// Default OFF — the current skip/cancel behaviour is unchanged until this is on.
	MealPlanRefundFlowV2Enabled bool
	// WalletPaymentFlowEnabled gates the durable mixed wallet + external payment
	// Temporal workflow (docs/wallet-ledger-plan.md, Phase 5): reserve the wallet
	// portion as a ledger hold, await the gateway leg, then capture on success or
	// release on failure/timeout. Default OFF — it settles LEDGER holds, so it is
	// inert until the ledger is live (also requires LedgerShadowEnabled + Temporal).
	WalletPaymentFlowEnabled bool
	// MealSubscriptionAutoActivate gates whether a new tiffin subscription starts
	// ACTIVE (so the daily-order generator + pause/resume/skip work end-to-end) vs
	// TRIALING. Default OFF: real recurring CHARGING (UPI-Autopay mandate,
	// #281) isn't wired yet, so an auto-activated sub would generate daily orders
	// WITHOUT auto-charging the customer. Turn ON in test/staging to exercise the
	// full flow; keep OFF in prod until #281 billing is live.
	MealSubscriptionAutoActivate bool
	// MealSubscriptionsEnabled gates the RECURRING tiffin subscription product as
	// a whole (#1052). Default OFF: #1035 removed every customer-facing surface —
	// signup, management, the Plans-tab row — so nothing in the app can create a
	// subscription or cancel one. Rows and endpoints outliving that UI is a
	// billing trap: the moment UPI-Autopay (#281) is switched on, a legacy
	// active/trialing row would start charging a customer who has no in-app way
	// to stop it. With this off, creation is refused and no subscription can
	// generate orders, so the trap cannot spring. Turn ON only together with a
	// customer-reachable cancel path.
	MealSubscriptionsEnabled bool
	// CateringDepositEnabled gates the catering deposit/advance money flow (#55):
	// creating a gateway deposit order to confirm a catering booking. Default OFF —
	// the request → quote → accept flow works without it; flip on only after the
	// deposit path is sandbox-verified (#218).
	CateringDepositEnabled bool
	// OrderSagaEnabled gates orchestrating the post-payment order lifecycle as a
	// durable Temporal saga (#122): notify chef → await accept → await ready →
	// dispatch → await delivered → settle, with refund compensation. Default OFF —
	// the existing synchronous handlers are authoritative until ops validates the
	// saga end-to-end on the cluster; the saga's activities are idempotent so
	// enabling it never double-acts alongside residual handler logic.
	OrderSagaEnabled bool

	// PaymentResolutionEnabled gates the durable per-order payment poll
	// (temporal/workflows/payment_resolution.go). Default OFF: with it off the
	// reconcile + stale sweeps are unchanged and authoritative.
	PaymentResolutionEnabled bool
	// ConfirmReceiptFlowEnabled gates running the auto-confirm-delivery reminder
	// flow as a durable Temporal workflow: up to 3 reminders (10 min apart) after
	// a delivery, then auto-confirms on the customer's behalf via the existing
	// ConfirmOrderHold transition. Default OFF — the existing 24h
	// payout-auto-confirm cron remains the fallback either way; this flow only
	// shortens the wait when Temporal + this flag are both on.
	ConfirmReceiptFlowEnabled bool
	// PickupReadyFlowEnabled gates the durable ready-to-collect flow for PICKUP
	// orders (temporal/workflows/pickup.go): the ready notice, then up to 3
	// reminders 20 min apart, then an escalation to the chef if the food was never
	// collected. Default ON — unlike the delivery flows this one has no cron
	// fallback to fall back TO (there was never any follow-up for an uncollected
	// pickup at all), and it only ever sends messages, so the blast radius of it
	// running is a few extra notifications. Set PICKUP_READY_FLOW_ENABLED=false to
	// hard-disable; the ordinary `ready` status push is unaffected either way.
	PickupReadyFlowEnabled bool
	// DeferredRefundFlowEnabled gates firing the durable Temporal retry
	// (workflows.DeferredRefundWorkflow) the instant a chef-cancel gateway
	// refund is deferred (gateway unreachable/erroring), instead of waiting
	// for the next services.RetryDeferredCancelRefunds cron tick (up to ~12
	// minutes). On by default; set DEFERRED_REFUND_FLOW_ENABLED=false to
	// hard-disable. The cron sweep remains the fallback either way, so
	// disabling this only slows down (never breaks) a deferred refund.
	DeferredRefundFlowEnabled bool
	// OnboardingWorkflowEnabled gates running chef-onboarding activation as a
	// durable Temporal workflow (#126) instead of the inline approval side
	// effects. Default OFF — the inline activation stays authoritative until ops
	// validates the workflow; the activation op is idempotent so the durable path
	// re-runs safely. Closes the gap where a crash mid-approval left a chef
	// "approved" but never actually verified/activated.
	OnboardingWorkflowEnabled bool
	// PIIEncryptionEnabled gates application-level encryption of PII columns
	// (#710) via GCP KMS envelope + AES-GCM, with blind indexes for searchable
	// fields. Default OFF — EncryptedString is a pass-through until this is on AND
	// the *_enc/*_bidx columns + backfill are in place; flipping it on requires the
	// KMS key + secrets (prod-homechef-pii-*) to be reachable at boot.
	PIIEncryptionEnabled bool
	// EmailOTPEnabled gates enforcing a 6-digit email OTP before onboarding.
	// On by default; set EMAIL_OTP_ENABLED=false to disable enforcement.
	EmailOTPEnabled bool
	// DocAuthenticityEnabled gates rejecting document uploads that fail the
	// genuineness check (wrong type / invalid number). Default off; the check
	// always runs and is returned, only hard-rejection is gated.
	DocAuthenticityEnabled bool
	// MFAEnabled gates the opt-in login second factor. Default OFF. Even once
	// on, nothing changes for a user until they enrol — the feature is opt-in
	// per account, so flipping this cannot lock anyone out.
	MFAEnabled bool
	// FirebaseProjectID is the GIP/Firebase project whose ID tokens the phone
	// second factor is verified against. Empty disables the phone channel.
	FirebaseProjectID string
	// MFABackupCodeKey is the HMAC key protecting recovery codes at rest.
	// Required before backup codes can be issued or redeemed; without it those
	// endpoints error rather than falling back to a weaker scheme.
	MFABackupCodeKey string
	// LoyaltyEnabled gates the loyalty points program (#40) — earning on
	// delivered orders and redeeming to wallet credit. On by default; set
	// LOYALTY_ENABLED=false to disable enforcement.
	LoyaltyEnabled bool

	// DeliveryDistancePricePerCallUSD / DeliveryWeatherPricePerCallUSD are the
	// per-call prices of the metered delivery-intelligence providers (#699), used
	// ONLY to estimate spend for the admin cost view — they don't affect what a
	// customer is charged. Defaults track Google Maps Platform list pricing
	// (Routes ~$5 / 1000 = $0.005; Weather ~$0.001 / call). Override per provider.
	DeliveryDistancePricePerCallUSD float64
	DeliveryWeatherPricePerCallUSD  float64

	// GoogleMapsAPIKey enables the real Google Routes distance provider (#701/#700).
	// When set, self-delivery distances come from the Routes API (road distance,
	// cached so it's paid at most once per trip); when empty, the winding-factor
	// haversine fallback is used — so this is a pure accuracy upgrade, opt-in by key.
	GoogleMapsAPIKey string

	// GoogleWeatherAPIKey enables the Google Weather provider for weather surge in
	// the self-delivery ESTIMATE (#706). A SEPARATE, Weather-restricted key from
	// GoogleMapsAPIKey (independent blast radius + quota). Empty ⇒ weather factor
	// stays neutral 1.0, so this is opt-in and never affects the charged amount.
	GoogleWeatherAPIKey string

	// MapplsClientID / MapplsClientSecret enable Mappls (MapmyIndia) as the primary
	// address-autocomplete provider (#address-search). Mappls is India-native and has
	// flat/house-level data + precise coordinates ("eLoc") that Photon (OSM) lacks, so
	// a real drop point → the RIGHT delivery distance/fee — and it's cheaper + more
	// durable than Google Places for India. OAuth2 client-credentials (token cached
	// ~24h). Both empty ⇒ fall back to Photon.
	MapplsClientID     string
	MapplsClientSecret string

	// DeliveryDefaultMaxRadiusKm is the platform's default serviceable self-delivery
	// radius (#709): the max straight-line distance from the chef a delivery order
	// may go when the chef has NOT set their own SelfDeliveryMaxDistanceKm. Enforced
	// at checkout (Delivery hidden beyond it) and hard at order creation (rejected).
	// Default 10 km; override with DELIVERY_DEFAULT_MAX_RADIUS_KM.
	DeliveryDefaultMaxRadiusKm float64

	// DeliverySurgeChargeEnabled makes the live fuel/traffic/weather surge apply to
	// the CHARGED delivery fee, not just the displayed estimate (#704-706). Off by
	// default: turning it on reprices every self-delivery order, so it is a
	// deliberate operator action rather than a side effect of deploying.
	DeliverySurgeChargeEnabled bool

	// DeliverySurgePinKey signs the quoted-surge pin (delivery_quote_pin.go). It
	// must be stable across replicas and restarts, or a pin signed by one pod is
	// rejected by another. Empty disables surge-charging outright: charging a live
	// multiplier without being able to pin it is exactly the quote/charge drift
	// this feature must not introduce.
	DeliverySurgePinKey string

	// DeliveryFuelSourceURL is the page the fuel cron reads the pump price from.
	// Empty disables the refresh and the fuel factor stays neutral 1.0.
	DeliveryFuelSourceURL string

	// DeliveryFuelBaselinePerLitre is the ₹/litre the chefs' per-km rates assume.
	// The fuel multiplier is currentPrice / baseline, so this is what "no surge"
	// means. Overridable at runtime via the delivery.fuel_baseline_per_litre setting.
	DeliveryFuelBaselinePerLitre float64

	// SLMInferenceURL / SLMInferenceModel point at the support-platform SLM, used
	// ONLY by the fuel cron to read a price off a page when the regex finds nothing.
	// Empty disables that fallback; the model never touches the checkout path.
	SLMInferenceURL   string
	SLMInferenceModel string
}

var AppConfig *Config

func Load() {
	// Load .env file if it exists
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, using environment variables")
	}

	enableMock, _ := strconv.ParseBool(getEnv("ENABLE_MOCK_MODE", "false"))
	walletCheckout, _ := strconv.ParseBool(getEnv("WALLET_CHECKOUT_ENABLED", "true"))
	loyaltyCheckout, _ := strconv.ParseBool(getEnv("LOYALTY_CHECKOUT_ENABLED", "true"))
	mealPlanEscrow, _ := strconv.ParseBool(getEnv("MEAL_PLAN_ESCROW_ENABLED", "false"))
	ledgerShadow, _ := strconv.ParseBool(getEnv("LEDGER_SHADOW_ENABLED", "false"))
	walletPaymentFlow, _ := strconv.ParseBool(getEnv("WALLET_PAYMENT_FLOW_ENABLED", "false"))
	mealPlanRefundV2, _ := strconv.ParseBool(getEnv("MEALPLAN_REFUND_FLOW_V2_ENABLED", "false"))
	mealSubAutoActivate, _ := strconv.ParseBool(getEnv("MEAL_SUBSCRIPTION_AUTO_ACTIVATE", "false"))
	mealSubsEnabled, _ := strconv.ParseBool(getEnv("MEAL_SUBSCRIPTIONS_ENABLED", "false"))
	groupOrders, _ := strconv.ParseBool(getEnv("GROUP_ORDERS_ENABLED", "false"))
	orderPayoutAutoRelease, _ := strconv.ParseBool(getEnv("ORDER_PAYOUT_AUTO_RELEASE_ENABLED", "false"))
	cateringDeposit, _ := strconv.ParseBool(getEnv("CATERING_DEPOSIT_ENABLED", "false"))
	orderSaga, _ := strconv.ParseBool(getEnv("ORDER_SAGA_ENABLED", "false"))
	paymentResolution, _ := strconv.ParseBool(getEnv("PAYMENT_RESOLUTION_ENABLED", "false"))
	confirmReceiptFlow, _ := strconv.ParseBool(getEnv("CONFIRM_RECEIPT_FLOW_ENABLED", "true"))
	pickupReadyFlow, _ := strconv.ParseBool(getEnv("PICKUP_READY_FLOW_ENABLED", "true"))
	deferredRefundFlow, _ := strconv.ParseBool(getEnv("DEFERRED_REFUND_FLOW_ENABLED", "true"))
	onboardingWorkflow, _ := strconv.ParseBool(getEnv("ONBOARDING_WORKFLOW_ENABLED", "false"))
	piiEncryption, _ := strconv.ParseBool(getEnv("PII_ENCRYPTION_ENABLED", "false"))
	emailOTP, _ := strconv.ParseBool(getEnv("EMAIL_OTP_ENABLED", "true"))
	docAuthenticity, _ := strconv.ParseBool(getEnv("DOC_AUTHENTICITY_ENABLED", "false"))
	loyaltyEnabled, _ := strconv.ParseBool(getEnv("LOYALTY_ENABLED", "true"))
	mfaEnabled, _ := strconv.ParseBool(getEnv("MFA_ENABLED", "false"))
	distancePricePerCall, _ := strconv.ParseFloat(getEnv("DELIVERY_DISTANCE_PRICE_PER_CALL_USD", "0.005"), 64)
	weatherPricePerCall, _ := strconv.ParseFloat(getEnv("DELIVERY_WEATHER_PRICE_PER_CALL_USD", "0.001"), 64)
	deliveryMaxRadiusKm, _ := strconv.ParseFloat(getEnv("DELIVERY_DEFAULT_MAX_RADIUS_KM", "10"), 64)
	surgeChargeEnabled, _ := strconv.ParseBool(getEnv("DELIVERY_SURGE_CHARGE_ENABLED", "false"))
	fuelBaselinePerLitre, _ := strconv.ParseFloat(getEnv("DELIVERY_FUEL_BASELINE_PER_LITRE", "100"), 64)
	env := getEnv("ENVIRONMENT", "development")
	isProd := env == "production"

	dbPassword := os.Getenv("DB_PASSWORD")
	dbURL := os.Getenv("DATABASE_URL")
	if isProd && dbPassword == "" && dbURL == "" {
		log.Fatal("DB_PASSWORD or DATABASE_URL is required in production")
	}

	// BFF HMAC key — required in every environment. apps/auth-bff and the
	// API must share the exact same value; the k8s ExternalSecret
	// (prod-homechef-bff-internal-hmac-key) wires the same secret into
	// both pods.
	hmacRaw := os.Getenv("BFF_INTERNAL_HMAC_KEY")
	if hmacRaw == "" {
		log.Fatal("BFF_INTERNAL_HMAC_KEY required (base64, 16+ bytes)")
	}
	hmacKey, err := base64.StdEncoding.DecodeString(hmacRaw)
	if err != nil {
		log.Fatalf("BFF_INTERNAL_HMAC_KEY must be valid base64: %v", err)
	}
	if len(hmacKey) < 16 {
		log.Fatal("BFF_INTERNAL_HMAC_KEY must decode to at least 16 bytes")
	}

	// Sign in with Apple signing key. Optional: an unset or malformed key
	// disables revocation rather than taking the API down, because every other
	// auth path (Google, email) is unaffected by it. A malformed value is worth
	// a loud log line though — it means store-compliance revocation is silently
	// off, which is exactly the kind of thing that is only discovered during
	// App Review.
	var applePrivateKey []byte
	if raw := os.Getenv("APPLE_SIGNIN_PRIVATE_KEY_B64"); raw != "" {
		decoded, decErr := base64.StdEncoding.DecodeString(raw)
		if decErr != nil {
			log.Printf("config: APPLE_SIGNIN_PRIVATE_KEY_B64 is not valid base64 (%v) — Sign in with Apple token revocation is DISABLED", decErr)
		} else {
			applePrivateKey = decoded
		}
	}

	// Clock-skew window for the X-Auth-Ts header. Default 60s — same as
	// what auth-bff stamps with. Operators can widen it for laggy
	// cross-region environments.
	windowSecs := 60
	if v := os.Getenv("BFF_AUTH_TS_WINDOW_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			log.Fatal("BFF_AUTH_TS_WINDOW_SECONDS must be a positive integer")
		}
		windowSecs = n
	}

	AppConfig = &Config{
		// Server
		Port:        getEnv("PORT", "8080"),
		Environment: env,

		// Database
		DatabaseURL: dbURL,
		DBHost:      getEnv("DB_HOST", "localhost"),
		DBPort:      getEnv("DB_PORT", "5432"),
		DBUser:      getEnv("DB_USER", "postgres"),
		DBPassword:  dbPassword,
		DBName:      getEnv("DB_NAME", "homechef"),
		DBSSLMode:   getEnv("DB_SSLMODE", "disable"),

		// BFF trust
		BFFInternalHMACKey: hmacKey,
		BFFAuthTSWindow:    time.Duration(windowSecs) * time.Second,
		BFFSessionURL:      getEnv("BFF_SESSION_URL", ""),

		// OAuth public IDs (secrets removed — owned by auth-bff/GIP)
		GoogleClientID:      getEnv("GOOGLE_CLIENT_ID", ""),
		GoogleMapsAPIKey:    getEnv("GOOGLE_MAPS_API_KEY", ""),
		GoogleWeatherAPIKey: getEnv("GOOGLE_WEATHER_API_KEY", ""),
		MapplsClientID:      getEnv("MAPPLS_CLIENT_ID", ""),
		MapplsClientSecret:  getEnv("MAPPLS_CLIENT_SECRET", ""),

		// GCS Storage
		GCSProjectID:     getEnv("GCS_PROJECT_ID", "tesseracthub-480811"),
		StorageProvider:  getEnv("STORAGE_PROVIDER", "gcs"),
		S3PublicBaseURL:  getEnv("S3_PUBLIC_BASE_URL", ""),
		GCSPublicBucket:  getEnv("GCS_PUBLIC_BUCKET", "homechef-prod-assets-in"),
		GCSPrivateBucket: getEnv("GCS_PRIVATE_BUCKET", "homechef-prod-docs-in"),

		// Stripe credential slots
		StripeMarkets:            stripeMarketSlotsFromEnvironment(),
		StripeSecretKey:          getEnv("STRIPE_SECRET_KEY", ""),
		StripeWebhookSecret:      getEnv("STRIPE_WEBHOOK_SECRET", ""),
		StripePublishableKey:     getEnv("STRIPE_PUBLISHABLE_KEY", ""),
		StripeKeyID:              getEnv("STRIPE_KEY_ID", ""),
		StripeTestSecretKey:      getEnv("STRIPE_TEST_SECRET_KEY", ""),
		StripeTestPublishableKey: getEnv("STRIPE_TEST_PUBLISHABLE_KEY", ""),
		StripeTestWebhookSecret:  getEnv("STRIPE_TEST_WEBHOOK_SECRET", ""),
		StripeTestKeyID:          getEnv("STRIPE_TEST_KEY_ID", ""),

		GIPCustomerTenantID: getEnv("GIP_CUSTOMER_TENANT_ID", "HomeChef-Customer-rqg8a"),
		GIPBusinessTenantID: getEnv("GIP_BUSINESS_TENANT_ID", "HomeChef-Business-8s8ql"),
		GIPDeliveryTenantID: getEnv("GIP_DELIVERY_TENANT_ID", "HomeChef-Customer-rqg8a"),
		PublicAPIBaseURL:    getEnv("PUBLIC_API_BASE_URL", "https://api.fe3dr.com"),

		// Sign in with Apple (5.1.1(v) token revocation on account deletion).
		// Two client ids, one per app — see the struct field comments above.
		AppleTeamID:                 getEnv("APPLE_TEAM_ID", ""),
		AppleKeyID:                  getEnv("APPLE_KEY_ID", ""),
		AppleServicesClientID:       getEnv("APPLE_SERVICES_CLIENT_ID", ""),
		AppleServicesClientIDVendor: getEnv("APPLE_SERVICES_CLIENT_ID_VENDOR", ""),
		AppleSignInPrivateKey:       applePrivateKey,

		// Cashfree
		CashfreeAppID:         getEnv("CASHFREE_APP_ID", ""),
		CashfreeSecretKey:     getEnv("CASHFREE_SECRET_KEY", ""),
		CashfreeWebhookSecret: getEnv("CASHFREE_WEBHOOK_SECRET", ""),

		// Cashfree Payouts
		CashfreePayoutClientID:      getEnv("CASHFREE_PAYOUT_CLIENT_ID", ""),
		CashfreePayoutClientSecret:  getEnv("CASHFREE_PAYOUT_CLIENT_SECRET", ""),
		CashfreePayoutWebhookSecret: getEnv("CASHFREE_PAYOUT_WEBHOOK_SECRET", ""),

		ShadowfaxAPIToken:      getEnv("SHADOWFAX_API_TOKEN", ""),
		ShadowfaxWebhookSecret: getEnv("SHADOWFAX_WEBHOOK_SECRET", ""),

		// Email — Resend only.
		//
		// SENDS FROM tesserix.app, DISPLAYS AS Fe3dr — deliberately. The sending
		// domain must be VERIFIED in Resend (DKIM CNAMEs + an SPF include), and
		// tesserix.app is. fe3dr.com publishes only Cloudflare's inbound routing
		// — "v=spf1 include:_spf.mx.cloudflare.net ~all" — which does NOT
		// authorise Resend to send as @fe3dr.com, so pointing this at fe3dr.com
		// would fail SPF and land mail in spam.
		//
		// Recipients see the FromName, not the envelope domain, so the brand
		// reads correctly without needing a second verified domain.
		ResendAPIKey: getEnv("RESEND_API_KEY", ""),
		FromEmail:    getEnv("FROM_EMAIL", "noreply@fe3dr.com"),
		FromName:     getEnv("FROM_NAME", "Fe3dr"),

		// Twilio
		TwilioAccountSID:  getEnv("TWILIO_ACCOUNT_SID", ""),
		TwilioAuthToken:   getEnv("TWILIO_AUTH_TOKEN", ""),
		TwilioPhoneNumber: getEnv("TWILIO_PHONE_NUMBER", ""),

		// Redis
		RedisURL:    getEnv("REDIS_URL", "redis://localhost:6379"),
		MongoURI:    getEnv("MONGODB_URI", ""),
		MongoDBName: getEnv("MONGODB_DB", "homechef_chat"),

		// Otto support-chat (Phase 5)
		OTTOURL:          getEnv("OTTO_URL", ""),
		OTTOInternalAuth: getEnv("OTTO_INTERNAL_AUTH", ""),
		OTTOWSPublicBase: getEnv("OTTO_WS_PUBLIC_BASE", ""),

		// Support staff queue + slm-router hooks
		SupportHookSecret: getEnv("SUPPORT_HOOK_SECRET", ""),
		SupportStaffEmail: getEnv("SUPPORT_STAFF_EMAIL", "support@fe3dr.com"),
		AdminLiveChatURL:  getEnv("ADMIN_LIVE_CHAT_URL", "https://tesserix.app/admin/support/live-chat"),

		// NATS
		NATSURL:             getEnv("NATS_URL", "nats://localhost:4222"),
		NATSCreds:           getEnv("NATS_CREDS", ""),
		PostHogKey:          getEnv("POSTHOG_API_KEY", ""),
		NATSStreamReplicas:  getEnvInt("NATS_STREAM_REPLICAS", 1),
		OutboxRelayInterval: time.Duration(getEnvInt("OUTBOX_RELAY_INTERVAL_MS", 1000)) * time.Millisecond,
		OutboxBatchSize:     getEnvInt("OUTBOX_BATCH_SIZE", 100),
		OutboxMaxAttempts:   getEnvInt("OUTBOX_MAX_ATTEMPTS", 10),

		// Exchange Rates APIs
		OpenExchangeRatesAppID: getEnv("OPENEXCHANGERATES_APP_ID", ""),
		ExchangeRatesAPIKey:    getEnv("EXCHANGERATES_API_KEY", ""),

		// Feature Flags
		EnableMockMode:                  enableMock,
		WalletCheckoutEnabled:           walletCheckout,
		LoyaltyCheckoutEnabled:          loyaltyCheckout,
		MealPlanEscrowEnabled:           mealPlanEscrow,
		LedgerShadowEnabled:             ledgerShadow,
		WalletPaymentFlowEnabled:        walletPaymentFlow,
		MealPlanRefundFlowV2Enabled:     mealPlanRefundV2,
		MealSubscriptionAutoActivate:    mealSubAutoActivate,
		MealSubscriptionsEnabled:        mealSubsEnabled,
		GroupOrdersEnabled:              groupOrders,
		DeliveryDistancePricePerCallUSD: distancePricePerCall,
		DeliveryWeatherPricePerCallUSD:  weatherPricePerCall,
		DeliveryDefaultMaxRadiusKm:      deliveryMaxRadiusKm,
		DeliverySurgeChargeEnabled:      surgeChargeEnabled,
		DeliverySurgePinKey:             getEnv("DELIVERY_SURGE_PIN_KEY", ""),
		DeliveryFuelSourceURL:           getEnv("DELIVERY_FUEL_SOURCE_URL", ""),
		DeliveryFuelBaselinePerLitre:    fuelBaselinePerLitre,
		SLMInferenceURL:                 getEnv("SLM_INFERENCE_URL", ""),
		SLMInferenceModel:               getEnv("SLM_INFERENCE_MODEL", "qwen2.5-1.5b-instruct"),
		OrderPayoutAutoReleaseEnabled:   orderPayoutAutoRelease,
		CateringDepositEnabled:          cateringDeposit,
		OrderSagaEnabled:                orderSaga,
		PaymentResolutionEnabled:        paymentResolution,
		ConfirmReceiptFlowEnabled:       confirmReceiptFlow,
		PickupReadyFlowEnabled:          pickupReadyFlow,
		DeferredRefundFlowEnabled:       deferredRefundFlow,
		OnboardingWorkflowEnabled:       onboardingWorkflow,
		PIIEncryptionEnabled:            piiEncryption,
		EmailOTPEnabled:                 emailOTP,
		DocAuthenticityEnabled:          docAuthenticity,
		LoyaltyEnabled:                  loyaltyEnabled,
		MFAEnabled:                      mfaEnabled,
		MFABackupCodeKey:                getEnv("MFA_BACKUP_CODE_KEY", ""),
		FirebaseProjectID:               getEnv("FIREBASE_PROJECT_ID", getEnv("GCS_PROJECT_ID", "")),
	}

	if AppConfig.StorageProvider == "s3" {
		AppConfig.GCSPublicBucket = os.Getenv("S3_PUBLIC_BUCKET")
		AppConfig.GCSPrivateBucket = os.Getenv("S3_PRIVATE_BUCKET")
	}

	warnIfAppleSignInIncomplete(AppConfig)
}

// warnIfAppleSignInIncomplete logs exactly which Sign in with Apple vars are
// missing, and for which app(s) revocation is therefore disabled.
//
// Before this, an absent (as opposed to malformed — see the
// APPLE_SIGNIN_PRIVATE_KEY_B64 check above) set of vars logged nothing at
// all: AppleSignInConfiguredForRole degraded to a silent no-op by design (a
// misconfigured deployment must never fail account deletion), which is
// correct at request time but meant nobody found out revocation was off
// until an App Reviewer deleted the test account and still saw the app
// listed under Settings → Apple ID → Sign in with Apple.
//
// Logged unconditionally in every environment, not gated on IsProduction():
// this fires once at process startup (config.Load is called only from
// main.go and cmd/worker/main.go, never per-request or per-test), matching
// the unconditional style of the malformed-key warning above, and
// store-readiness should be visible from local/staging startup logs too —
// not discovered for the first time against production.
func warnIfAppleSignInIncomplete(cfg *Config) {
	var missingShared []string
	if cfg.AppleTeamID == "" {
		missingShared = append(missingShared, "APPLE_TEAM_ID")
	}
	if cfg.AppleKeyID == "" {
		missingShared = append(missingShared, "APPLE_KEY_ID")
	}
	if len(cfg.AppleSignInPrivateKey) == 0 {
		missingShared = append(missingShared, "APPLE_SIGNIN_PRIVATE_KEY_B64")
	}

	var missingApps []string
	if cfg.AppleServicesClientID == "" {
		missingApps = append(missingApps, "customer (APPLE_SERVICES_CLIENT_ID)")
	}
	if cfg.AppleServicesClientIDVendor == "" {
		missingApps = append(missingApps, "vendor (APPLE_SERVICES_CLIENT_ID_VENDOR)")
	}

	if len(missingShared) == 0 && len(missingApps) == 0 {
		return
	}
	log.Printf("config: Sign in with Apple token revocation (App Review 5.1.1(v)) is NOT fully configured — "+
		"missing shared vars: %v; app client ids missing for: %v — revocation silently no-ops for any affected "+
		"app until these are set (see docs/store-release/README.md §1)", missingShared, missingApps)
}

func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}

// getEnvInt reads an integer env var, falling back to defaultValue when unset or
// unparseable.
func getEnvInt(key string, defaultValue int) int {
	if value, exists := os.LookupEnv(key); exists {
		if n, err := strconv.Atoi(value); err == nil {
			return n
		}
	}
	return defaultValue
}

func IsDevelopment() bool {
	return AppConfig.Environment == "development"
}

func IsProduction() bool {
	return AppConfig.Environment == "production"
}
