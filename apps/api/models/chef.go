package models

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

type ChefProfile struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID       uuid.UUID `gorm:"type:uuid;uniqueIndex;not null" json:"userId"`
	BusinessName string    `gorm:"uniqueIndex;not null" json:"businessName"`
	// Slug is the URL-safe identifier for SEO chef pages + app universal links
	// (#58). Derived from BusinessName by BeforeSave; resolvable via GetChef.
	Slug           string         `gorm:"index" json:"slug"`
	Description    string         `gorm:"type:text" json:"description"`
	ProfileImage   string         `gorm:"" json:"profileImage"`
	BannerImage    string         `gorm:"" json:"bannerImage"`
	Cuisines       pq.StringArray `gorm:"type:text[]" json:"cuisines"`
	Specialties    pq.StringArray `gorm:"type:text[]" json:"specialties"`
	PrepTime       string         `gorm:"" json:"prepTime"` // e.g., "30-45 min"
	MinimumOrder   float64        `gorm:"default:0" json:"minimumOrder"`
	DeliveryRadius float64        `gorm:"default:10" json:"deliveryRadius"` // in km
	ServiceRadius  float64        `gorm:"default:10" json:"serviceRadius"`  // in km
	OffersPickup   bool           `gorm:"default:false" json:"offersPickup"`
	// Chef self-delivery: the chef delivers the order themselves.
	//
	// SelfDeliveryTiers is the chef's published distance→fee ladder ("up to 5 km
	// ₹75, up to 10 km ₹150") and is the price the customer pays — it overrides
	// the platform base fee and the base/per-km columns below, which remain only
	// for kitchens that never set a ladder. Fee = BaseFee + max(0, distanceKm −
	// FreeRadiusKm) × PerKm, capped at MaxFee (0 = uncapped). All default 0.
	// Either way the platform's own ceiling for the distance applies.
	SelfDeliveryTiers        string  `gorm:"type:jsonb;default:'[]'" json:"-"`
	OffersSelfDelivery       bool    `gorm:"default:false" json:"offersSelfDelivery"`
	SelfDeliveryBaseFee      float64 `gorm:"default:0" json:"selfDeliveryBaseFee"`
	SelfDeliveryFreeRadiusKm float64 `gorm:"default:0" json:"selfDeliveryFreeRadiusKm"`
	SelfDeliveryPerKm        float64 `gorm:"default:0" json:"selfDeliveryPerKm"`
	SelfDeliveryMaxFee       float64 `gorm:"default:0" json:"selfDeliveryMaxFee"`
	// SelfDeliveryMaxDistanceKm is the chef's comfortable self-delivery radius.
	// It does NOT block chef_delivery at checkout — it only drives a soft,
	// per-order warning in the vendor app when a drop is farther than this.
	// 0 = no warning (chef will deliver any distance).
	SelfDeliveryMaxDistanceKm float64 `gorm:"default:0" json:"selfDeliveryMaxDistanceKm"`
	Rating                    float64 `gorm:"default:0" json:"rating"`
	TotalReviews              int     `gorm:"default:0" json:"totalReviews"`
	TotalOrders               int     `gorm:"default:0" json:"totalOrders"`
	// IssueCount is the number of customer-reported order issues (#37); the issue
	// rate (issues/orders) feeds the chef's quality signal.
	IssueCount int `gorm:"default:0" json:"issueCount"`

	// Denormalised social counters. Kept in the same transaction as the like /
	// subscription row so discovery can rank by them without a join per chef.
	LikeCount       int `gorm:"default:0;index" json:"likeCount"`
	SubscriberCount int `gorm:"default:0;index" json:"subscriberCount"`
	// Reactions across the kitchen's published ChefBook articles. Counted here
	// because the articles live in Mongo and discovery ranks in Postgres; its
	// contribution to ranking is capped, since a chef controls how many articles
	// they post but not how many customers subscribe.
	ArticleReactionCount int        `gorm:"default:0;index" json:"articleReactionCount"`
	IsVerified           bool       `gorm:"default:false" json:"verified"`
	VerifiedAt           *time.Time `gorm:"" json:"verifiedAt"`

	// Docs-deadline guardrail: OnboardedAt is stamped when the chef submits the
	// onboarding application (documents may be skipped at that point). Required
	// documents must land within services.DocsUploadWindow of this stamp or the
	// pending application is withdrawn and the chef must re-apply; the sweep
	// clears the stamp on withdrawal. DocsWarningSentAt makes the "5 days left"
	// nudge exactly-once.
	OnboardedAt       *time.Time `gorm:"" json:"onboardedAt,omitempty"`
	DocsWarningSentAt *time.Time `gorm:"" json:"-"`
	// PayoutReminderSentAt — exactly-once stamp for the day-25 "add your
	// payout details" nudge. Unlike documents, missing payout details never
	// remove the application — they only hold payouts (payout gate #739).
	PayoutReminderSentAt *time.Time `gorm:"" json:"-"`

	// Mode selects which gateway credential set, which visibility rules and
	// which data partition apply to this kitchen. Defaults to live so every
	// existing chef and every new onboarding is a real kitchen unless an admin
	// explicitly says otherwise.
	Mode string `gorm:"type:varchar(4);not null;default:'live';index" json:"mode"`

	// FirstLiveAt is stamped the first time this chef becomes live and is never
	// cleared. It distinguishes a born-test kitchen (nil — hidden from customers
	// entirely, since nobody has heard of it) from an established kitchen
	// temporarily flipped to test for debugging (set — still listed, shown as
	// closed, so its regulars don't think it shut down).
	FirstLiveAt *time.Time `gorm:"" json:"firstLiveAt,omitempty"`

	// ActiveTestSessionID points at the open ChefTestSession while Mode is
	// "test", and is nil while live.
	ActiveTestSessionID *uuid.UUID `gorm:"type:uuid" json:"activeTestSessionId,omitempty"`
	IsActive            bool       `gorm:"default:true" json:"isActive"`
	AcceptingOrders     bool       `gorm:"default:true" json:"acceptingOrders"`
	// AutoScheduleEnabled opts the kitchen into schedule-driven open/close: when
	// true, a cron flips AcceptingOrders on/off to match the chef's operating
	// hours (ChefSchedule) for the current IST day, so the chef doesn't have to
	// toggle it manually. Default false — the chef manages open/close by hand.
	AutoScheduleEnabled bool `gorm:"default:false" json:"autoScheduleEnabled"`
	// PausedUntil powers "Back in {15,30,60} min": when set in the future the
	// kitchen is temporarily closed (AcceptingOrders is flipped false alongside
	// it). The auto-resume cron clears it + reopens once the time passes.
	PausedUntil   *time.Time     `gorm:"" json:"pausedUntil,omitempty"`
	KitchenPhotos pq.StringArray `gorm:"type:text[]" json:"kitchenPhotos"`

	// KitchenType is always home_kitchen. Fe3dr is exclusively for individual
	// home chefs cooking from their own home — it does NOT onboard commercial
	// vendors (cloud kitchens, shared/commercial kitchens, restaurants). The
	// column is kept queryable so admin tooling can audit it and the
	// onboarding-approval gate can hard-block anything that isn't a home kitchen
	// (defense in depth). Defaults to home_kitchen so chefs created before the
	// column existed read as home.
	KitchenType string `gorm:"type:varchar(20);default:'home_kitchen'" json:"kitchenType"`

	// Vertical is what this home kitchen sells (#1065): "kitchen" (meals, the
	// default) or "bakery" (cakes, breads, pastries). Both are home chefs on the
	// same orders/payments/payout rails — the vertical only changes discovery
	// (a Bakery tab and occasion filters) and the menu editor (a bakery product
	// gets a size/shape/flavour configurator instead of a spice level).
	Vertical string `gorm:"type:varchar(16);default:'kitchen';index" json:"vertical"`

	// SellsBakery lets a meals kitchen ALSO sell cakes and breads — one store,
	// both shelves. Vertical stays the primary identity (how the store is listed
	// and branded); this is the capability that opens the configurator.
	SellsBakery bool `gorm:"default:false" json:"sellsBakery"`

	// Address
	AddressLine1 string `gorm:"" json:"addressLine1"`
	AddressLine2 string `gorm:"" json:"addressLine2"`
	// PII companions (#710 P1) — addresses are not searched, ciphertext only.
	AddressLine1Enc EncryptedString `gorm:"column:address_line1_enc;type:text" json:"-"`
	AddressLine2Enc EncryptedString `gorm:"column:address_line2_enc;type:text" json:"-"`
	City            string          `gorm:"" json:"city"`
	State           string          `gorm:"" json:"state"`
	PostalCode      string          `gorm:"" json:"postalCode"`
	Latitude        float64         `gorm:"" json:"latitude"`
	Longitude       float64         `gorm:"" json:"longitude"`

	// Featured/Promoted
	IsFeatured    bool       `gorm:"default:false" json:"isFeatured"`
	FeaturedUntil *time.Time `gorm:"" json:"featuredUntil,omitempty"`

	// Payment gateway linked accounts
	StripeAccountID string `gorm:"" json:"-"`
	// PaymentProvider picks which gateway a customer's order gets routed
	// through: "cashfree" (India), "stripe" (international). A retired-gateway value is still
	// READ off historical rows but can no longer be configured (#1086).
	//
	// The column default only shapes a row inserted without an explicit provider;
	// every existing row already carries one, so nothing historical is reinterpreted
	// by it. It defaults to cashfree because a retired-gateway row minted today is money
	// that cannot be captured — verify refuses it (#1101, #1125).
	PaymentProvider string `gorm:"type:varchar(20);default:'cashfree'" json:"paymentProvider"`
	// PayoutCountry is the ISO-3166 alpha-2 country for Stripe Connect
	// onboarding (US, GB, AE, …). Unused for INR chefs.
	Timezone      string `gorm:"type:varchar(64)" json:"timezone"`
	PayoutCountry string `gorm:"type:varchar(2);default:'IN'" json:"payoutCountry"`
	// StripeChargesEnabled / StripePayoutsEnabled mirror the Connect
	// account flags — we cache them here so the UI doesn't have to round-
	// trip Stripe on every page view. Refreshed on webhook + on demand.
	StripeChargesEnabled bool `gorm:"default:false" json:"stripeChargesEnabled"`
	StripePayoutsEnabled bool `gorm:"default:false" json:"stripePayoutsEnabled"`

	// PayoutAutoRelease is the admin's per-chef automation switch: "on",
	// "off", or "" to follow payout.auto_release_default. A tri-state rather
	// than a boolean because rollout wants opt-in and steady state wants
	// opt-out, and a boolean would need live money config migrated to swap.
	PayoutAutoRelease string `gorm:"type:varchar(8);default:''" json:"payoutAutoRelease"`

	// PayoutAutoDisburse is the same tri-state for the disbursement stage:
	// whether this chef's prepared Cashfree batches may land pre-approved.
	// "" follows the global payout_auto_disburse_enabled flag.
	PayoutAutoDisburse string `gorm:"type:varchar(8);default:''" json:"payoutAutoDisburse"`

	// EasySplitMode is the same tri-state for the settlement rail itself:
	// whether this chef's orders pay them straight from the capture. ""
	// follows easy_split_enabled. Per-chef because switching the rail changes
	// where money lands, so it rolls out one chef at a time (#1084).
	EasySplitMode string `gorm:"type:varchar(8);default:''" json:"easySplitMode"`

	// CashfreeVendorID / CashfreeVendorStatus — the chef's Easy Split vendor
	// registration, the destination split-at-capture settles to. Distinct from
	// the Payouts-rail beneficiary: splits prevent the platform holding vendor
	// money; the payout rail moves money it already holds.
	// Both are gateway-internal: a chef reads services.PayoutRegistrationFor
	// instead, and operators get the raw string from the admin API (#1082).
	// The pair below is the LIVE registration. Sandbox and production vendor IDs
	// are separate Cashfree namespaces, so a kitchen borrowed as a sandbox keeps
	// its sandbox registration apart — otherwise the return to live would carry a
	// vendor ID the live account has never heard of, marked ACTIVE (#1145).
	// Read both through VendorID/VendorStatus, never the fields directly.
	CashfreeVendorID     string `gorm:"default:''" json:"-"`
	CashfreeVendorStatus string `gorm:"default:''" json:"-"`

	CashfreeTestVendorID     string `gorm:"default:''" json:"-"`
	CashfreeTestVendorStatus string `gorm:"default:''" json:"-"`

	// Payout details
	PayoutMethod      string `gorm:"default:''" json:"-"`
	BankAccountNumber string `gorm:"default:''" json:"-"`
	BankIFSC          string `gorm:"default:''" json:"-"`
	BankAccountName   string `gorm:"default:''" json:"-"`
	UpiID             string `gorm:"default:''" json:"-"`

	// Regulatory IDs. Stored as plain strings (not -) because admin
	// tooling + the customer-facing invoice (Wave 3) need to render
	// them. PAN remains internal-only (`json:"-"`) per existing
	// pattern; FSSAI license number is intentionally exposed because
	// the invoice prints it for the customer's records.
	//
	// FSSAILicenseNumber: 14-digit numeric Food Safety license id.
	// Validated client-side on submit; backend just stores the value
	// so admins can pivot the field for FoSCoS API verification later.
	PanNumber          string `gorm:"type:varchar(10)" json:"-"`
	FSSAILicenseNumber string `gorm:"type:varchar(14)" json:"fssaiLicenseNumber,omitempty"`
	// GSTIN — 15-character Goods & Services Tax Identification Number.
	// Optional (chefs below the threshold of ~₹20L turnover don't need
	// one). When set, printed on customer invoices alongside the FSSAI
	// number, and the chef can claim input tax credit. Stored as
	// varchar(15) without format enforcement at the DB level —
	// validation lives in the handler so future format changes don't
	// require a migration.
	GSTIN string `gorm:"type:varchar(15)" json:"gstin,omitempty"`

	// FSSAI lockout override (#93). For genuine edge cases — e.g. a government
	// renewal backlog where a chef's paperwork is filed but not yet processed —
	// an admin can grant a time-boxed, reason-logged reprieve from the FSSAI
	// expiry lockout. While FSSAIOverrideUntil is in the future the lockout is
	// suspended; once it passes the expiry gate re-applies automatically with no
	// cleanup. Every grant/clear is written to the audit log for compliance
	// evidence. Reason + granting admin are retained for that paper trail.
	FSSAIOverrideUntil  *time.Time `gorm:"index" json:"fssaiOverrideUntil,omitempty"`
	FSSAIOverrideReason string     `gorm:"type:text" json:"fssaiOverrideReason,omitempty"`
	FSSAIOverrideBy     *uuid.UUID `gorm:"type:uuid" json:"fssaiOverrideBy,omitempty"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updatedAt"`

	// Relationships
	User      User           `gorm:"foreignKey:UserID" json:"user,omitempty"`
	MenuItems []MenuItem     `gorm:"foreignKey:ChefID" json:"menuItems,omitempty"`
	Schedules []ChefSchedule `gorm:"foreignKey:ChefID" json:"schedules,omitempty"`
	Orders    []Order        `gorm:"foreignKey:ChefID" json:"orders,omitempty"`
	Reviews   []Review       `gorm:"foreignKey:ChefID" json:"reviews,omitempty"`
}

type ChefSchedule struct {
	// Live/test data partition. See models.ModePartition.
	ModePartition

	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChefID    uuid.UUID `gorm:"type:uuid;not null;index" json:"chefId"`
	DayOfWeek int       `gorm:"not null" json:"dayOfWeek"` // 0-6, Sunday-Saturday
	OpenTime  string    `gorm:"" json:"openTime"`          // HH:MM format
	CloseTime string    `gorm:"" json:"closeTime"`         // HH:MM format
	IsClosed  bool      `gorm:"default:false" json:"isClosed"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updatedAt"`

	Chef ChefProfile `gorm:"foreignKey:ChefID" json:"-"`
}

// ChefSettings stores vendor preferences (notifications, auto-accept, etc.)
type ChefSettings struct {
	ID                  uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChefID              uuid.UUID `gorm:"type:uuid;uniqueIndex;not null" json:"chefId"`
	AutoAcceptOrders    bool      `gorm:"default:false" json:"autoAcceptOrders"`
	AutoAcceptThreshold float64   `gorm:"default:0" json:"autoAcceptThreshold"`
	PushNewOrder        bool      `gorm:"default:true" json:"pushNewOrder"`
	PushOrderUpdate     bool      `gorm:"default:true" json:"pushOrderUpdate"`
	EmailDailySummary   bool      `gorm:"default:true" json:"emailDailySummary"`
	EmailWeeklyReport   bool      `gorm:"default:true" json:"emailWeeklyReport"`
	SmsNewOrder         bool      `gorm:"default:false" json:"smsNewOrder"`
	CreatedAt           time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt           time.Time `gorm:"autoUpdateTime" json:"updatedAt"`

	Chef ChefProfile `gorm:"foreignKey:ChefID" json:"-"`
}

// slugApostrophes are stripped (not dashed) so "amma's" → "ammas"; slugNonWord
// collapses every other run of non-alphanumerics to a single dash.
var (
	slugApostrophes = regexp.MustCompile(`['’]`)
	slugNonWord     = regexp.MustCompile(`[^a-z0-9]+`)
)

// ChefSlug builds a URL-safe slug from a chef's business name for SEO landing
// pages and app universal links (#58). e.g. "Amma's Kitchen!" → "ammas-kitchen".
func ChefSlug(businessName string) string {
	s := strings.ToLower(strings.TrimSpace(businessName))
	s = slugApostrophes.ReplaceAllString(s, "")
	s = slugNonWord.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// EffectiveSlug returns the stored slug, falling back to one derived from the
// business name so API responses always carry a slug even before backfill.
func (c *ChefProfile) EffectiveSlug() string {
	if c.Slug != "" {
		return c.Slug
	}
	return ChefSlug(c.BusinessName)
}

// BeforeSave stamps a slug on create/update when one isn't set, so SEO pages and
// app universal links can resolve a chef by slug (#58). Stored (not derived on
// read) so the lookup is a simple indexed equality. Collisions are rare
// (BusinessName is unique) and resolve to the oldest chef; uniqueness hardening
// is a follow-up.
func (c *ChefProfile) BeforeSave(*gorm.DB) error {
	if c.Slug == "" && c.BusinessName != "" {
		c.Slug = ChefSlug(c.BusinessName)
	}
	// Mirror the address lines into their encrypted companions (#710 P1).
	c.AddressLine1Enc = encOf(c.AddressLine1)
	c.AddressLine2Enc = encOf(c.AddressLine2)
	return nil
}

// KitchenTypeHome is the only kitchen type the platform accepts — an individual
// home kitchen. Commercial kitchen types (cloud/shared) are intentionally not
// defined as constants: Fe3dr onboards home chefs only.
const KitchenTypeHome = "home_kitchen"

// IsHomeKitchen reports whether this profile is an individual home kitchen — the
// only kind Fe3dr accepts. A blank value (rows created before the column existed)
// is treated as a home kitchen for backward compatibility.
func (c *ChefProfile) IsHomeKitchen() bool {
	return c.KitchenType == "" || c.KitchenType == KitchenTypeHome
}

// Verticals a home kitchen can trade in (#1065).
const (
	VerticalKitchen = "kitchen"
	VerticalBakery  = "bakery"
)

// Verticals is the canonical vocabulary, for validation and for the picker in
// vendor onboarding.
var Verticals = []string{VerticalKitchen, VerticalBakery}

// EffectiveVertical treats a blank column (rows created before the vertical
// existed) as a meals kitchen.
func (c *ChefProfile) EffectiveVertical() string {
	if c.Vertical == VerticalBakery {
		return VerticalBakery
	}
	return VerticalKitchen
}

// OffersBakery reports whether this kitchen sells bakery products at all —
// either as its whole trade or alongside its meals.
func (c *ChefProfile) OffersBakery() bool {
	return c.EffectiveVertical() == VerticalBakery || c.SellsBakery
}

// IsTestMode reports whether this kitchen currently inhabits the test partition.
func (c *ChefProfile) IsTestMode() bool { return IsTestMode(c.Mode) }

// VendorID and VendorStatus resolve the Cashfree Easy Split registration for
// the partition this kitchen is currently in — the one and only way to read it.
// A sandbox vendor ID means nothing to the production account, so a kitchen
// borrowed for debugging must never inherit the other partition's registration
// (#1145).
func (c *ChefProfile) VendorID() string {
	if c.IsTestMode() {
		return c.CashfreeTestVendorID
	}
	return c.CashfreeVendorID
}

func (c *ChefProfile) VendorStatus() string {
	if c.IsTestMode() {
		return c.CashfreeTestVendorStatus
	}
	return c.CashfreeVendorStatus
}

// VendorColumns names the id and status columns backing the current partition,
// so a write targets the same pair the reads resolve to.
func (c *ChefProfile) VendorColumns() (idCol, statusCol string) {
	if c.IsTestMode() {
		return "cashfree_test_vendor_id", "cashfree_test_vendor_status"
	}
	return "cashfree_vendor_id", "cashfree_vendor_status"
}

// SQLVendorID and SQLVendorStatus are VendorID/VendorStatus expressed in SQL,
// for the queries that must filter on the registration of whichever partition
// each row is in. Kept beside the accessors so the two cannot disagree.
const (
	SQLVendorID = `CASE WHEN LOWER(COALESCE(chef_profiles.mode, 'live')) = 'test' ` +
		`THEN COALESCE(chef_profiles.cashfree_test_vendor_id, '') ` +
		`ELSE COALESCE(chef_profiles.cashfree_vendor_id, '') END`

	SQLVendorStatus = `CASE WHEN LOWER(COALESCE(chef_profiles.mode, 'live')) = 'test' ` +
		`THEN COALESCE(chef_profiles.cashfree_test_vendor_status, '') ` +
		`ELSE COALESCE(chef_profiles.cashfree_vendor_status, '') END`
)

// SetVendorIdentity writes the pair for the current partition in memory.
func (c *ChefProfile) SetVendorIdentity(id, status string) {
	if c.IsTestMode() {
		c.CashfreeTestVendorID, c.CashfreeTestVendorStatus = id, status
		return
	}
	c.CashfreeVendorID, c.CashfreeVendorStatus = id, status
}

// IsBornTest reports whether this kitchen has never been live. A born-test
// kitchen is hidden from customers outright — nobody has heard of it, so it
// should not exist for them. A kitchen that HAS been live and is currently in
// test is shown as closed instead, because its regulars would read a sudden
// disappearance as "they shut down", which is worse than "closed today".
func (c *ChefProfile) IsBornTest() bool { return c.FirstLiveAt == nil }

// DTOs
type ChefProfileResponse struct {
	ID           uuid.UUID `json:"id"`
	UserID       uuid.UUID `json:"userId"`
	BusinessName string    `json:"businessName"`
	Slug         string    `json:"slug"`
	Description  string    `json:"description"`
	ProfileImage string    `json:"profileImage"`
	BannerImage  string    `json:"bannerImage"`
	Cuisines     []string  `json:"cuisines"`
	Specialties  []string  `json:"specialties"`
	PrepTime     string    `json:"prepTime"`
	MinimumOrder float64   `json:"minimumOrder"`
	// DeliveryFee is the LOWEST this chef's delivery can cost (the fee at zero
	// distance), not a quote — the real fee is distance-based and settled at
	// checkout. Server-computed per response by services.DeliveryFeeFrom; it was
	// hardcoded to 0, so every kitchen advertised "Free delivery" while the order
	// charged a real fee (D-01).
	DeliveryFee float64 `json:"deliveryFee"`
	// DeliveryFeeFlat marks a fee with no distance component, so DeliveryFee holds
	// however far away the customer is. Only a flat 0 may be called free outright.
	DeliveryFeeFlat bool    `json:"deliveryFeeFlat"`
	PriceRange      string  `json:"priceRange"`
	ServiceRadius   float64 `json:"serviceRadius"`
	OffersPickup    bool    `json:"offersPickup"`
	// OffersDelivery is a COMPUTED capability (not persisted): whether this chef
	// can fulfil a "delivery" order at all right now = the chef self-delivers OR a
	// 3PL provider is currently enabled. It is the single flag the customer app
	// gates the "Delivery" checkout option on, so no unfulfillable delivery order
	// can be placed. Set by the handler (needs the live provider state); defaults
	// false on responses that don't compute it (e.g. the chef's own profile).
	OffersDelivery bool `json:"offersDelivery"`
	// DeliverableToYou is per-customer (not persisted): whether THIS chef can
	// deliver to the coordinates the customer supplied on the request — own-fleet
	// within delivery_radius, or any coordinate when a 3PL provider is live. It is
	// nil (omitted) when the request carried no coordinates; the app then falls
	// back to OffersDelivery. A self-delivering chef the customer is outside the
	// radius of comes back false, so the app shows delivery as read-only and
	// offers pickup only (the chef is only listed at all because they offer
	// pickup — delivery-only chefs out of range are filtered out of discovery).
	DeliverableToYou *bool `json:"deliverableToYou,omitempty"`
	// Chef self-delivery offering + pricing (Phase 2). Surfaced so the customer
	// checkout selector can show the mode and compute its fee.
	OffersSelfDelivery        bool             `json:"offersSelfDelivery"`
	SelfDeliveryTiers         DeliveryFeeTiers `json:"selfDeliveryTiers"`
	SelfDeliveryBaseFee       float64          `json:"selfDeliveryBaseFee"`
	SelfDeliveryFreeRadiusKm  float64          `json:"selfDeliveryFreeRadiusKm"`
	SelfDeliveryPerKm         float64          `json:"selfDeliveryPerKm"`
	SelfDeliveryMaxFee        float64          `json:"selfDeliveryMaxFee"`
	SelfDeliveryMaxDistanceKm float64          `json:"selfDeliveryMaxDistanceKm"`
	Rating                    float64          `json:"rating"`
	TotalReviews              int              `json:"totalReviews"`
	LikeCount                 int              `json:"likeCount"`
	SubscriberCount           int              `json:"subscriberCount"`
	ArticleReactionCount      int              `json:"articleReactionCount"`
	TotalOrders               int              `json:"totalOrders"`
	IsVerified                bool             `json:"verified"`
	// FoodSafetyBadge: chef holds a verified, non-expired FSSAI licence (#35).
	// Set by the handler (needs a DB lookup), so it's false on the bare model.
	FoodSafetyBadge bool `json:"foodSafetyBadge"`
	// ProBadge: chef has an active premium subscription — the Verified-Pro badge
	// (#44). Like FoodSafetyBadge it needs a DB lookup, so the handler populates it.
	ProBadge            bool                   `json:"proBadge"`
	IsFeatured          bool                   `json:"isFeatured"`
	IsOnline            bool                   `json:"isOnline"`
	AcceptingOrders     bool                   `json:"acceptingOrders"`
	AutoScheduleEnabled bool                   `json:"autoScheduleEnabled"`
	PausedUntil         *time.Time             `json:"pausedUntil,omitempty"`
	KitchenPhotos       []string               `json:"kitchenPhotos"`
	KitchenType         string                 `json:"kitchenType"`
	Vertical            string                 `json:"vertical"`
	SellsBakery         bool                   `json:"sellsBakery"`
	City                string                 `json:"city"`
	State               string                 `json:"state"`
	Timezone            string                 `json:"timezone"`
	Country             string                 `json:"country"`  // chef's PayoutCountry (ISO alpha-2)
	Currency            string                 `json:"currency"` // ISO-4217, derived from country
	Latitude            float64                `json:"latitude"`
	Longitude           float64                `json:"longitude"`
	OperatingHours      map[string]interface{} `json:"operatingHours,omitempty"`
	// Availability is the chef's REAL-TIME open/closed status (computed by
	// services.ComputeChefAvailability), mirroring the exact gates the order path
	// enforces — accepting flag + live schedule window + daily cutoff + platform
	// hours — plus the next open/close so the app can show "opening/closing soon"
	// pills. nil on responses that don't compute it (older callers); the app then
	// falls back to acceptingOrders.
	Availability *ChefAvailability `json:"availability,omitempty"`
	// UnavailableMessage is ready-to-render copy explaining why this kitchen
	// cannot be ordered from right now. Set only on the reduced closed payload
	// (see ToClosedResponse); empty and omitted everywhere else, where the
	// ordinary open/closed presentation already says enough.
	UnavailableMessage string `json:"unavailableMessage,omitempty"`
	// TestMode marks a sandbox kitchen so the app can badge it. Set ONLY for a
	// viewer the test-mode allowlist admits — for everyone else the kitchen is
	// already collapsed to the closed payload, and saying "test" there would
	// disclose the very thing that payload exists to withhold.
	TestMode  bool      `json:"testMode,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// ClosedForMaintenanceMessage is what a customer reads on a kitchen an admin has
// flipped into test mode. It commits to nothing we cannot honour — there is no
// notify-me feature, so it does not offer one.
const ClosedForMaintenanceMessage = "Sorry for the inconvenience. This kitchen is temporarily unavailable due to maintenance and will reopen soon."

// ChefAvailability is the customer-facing real-time availability of a kitchen. Its Status is one of
// the services.Avail* constants ("open" | "closing_soon" | "opening_soon" | "paused" | "closed").
// Lives in models (not services) so it can hang off ChefProfileResponse without an import cycle;
// services.ComputeChefAvailability builds it.
type ChefAvailability struct {
	// Orderable — can a customer place an order right now (same predicate CreateOrder applies).
	Orderable bool `json:"orderable"`
	// Status — drives the dot colour + pill.
	Status string `json:"status"`
	// Label — ready-to-render, e.g. "Open", "Closing soon · 20 min", "Opens at 6:00 pm".
	Label string `json:"label"`
	// MinutesToChange — minutes to the next open/close when Status is *_soon (0 otherwise).
	MinutesToChange int `json:"minutesToChange,omitempty"`
}

// priceRangeFromMinOrder derives a display-friendly price range string.
func priceRangeFromMinOrder(min float64) string {
	if min >= 500 {
		return "$$$$"
	}
	if min >= 200 {
		return "$$$"
	}
	if min >= 100 {
		return "$$"
	}
	return "$"
}

func (c *ChefProfile) ToResponse() ChefProfileResponse {
	cuisines := []string{}
	if c.Cuisines != nil {
		cuisines = c.Cuisines
	}
	specialties := []string{}
	if c.Specialties != nil {
		specialties = c.Specialties
	}

	kitchenPhotos := []string{}
	if c.KitchenPhotos != nil {
		kitchenPhotos = c.KitchenPhotos
	}

	// Always render a kitchen type; blank legacy rows are home kitchens.
	kitchenType := c.KitchenType
	if kitchenType == "" {
		kitchenType = KitchenTypeHome
	}

	country := c.PayoutCountry
	if country == "" {
		country = "IN"
	}
	// currencyForCountryLocal keeps this model file free of service-layer
	// imports (avoids a circular dep). The full map lives in
	// services.CurrencyForCountry and should stay in sync — do NOT diverge.
	currency := strings.ToUpper(currencyForCountryLocal(country))

	return ChefProfileResponse{
		ID:           c.ID,
		UserID:       c.UserID,
		BusinessName: c.BusinessName,
		Slug:         c.EffectiveSlug(),
		Description:  c.Description,
		ProfileImage: c.ProfileImage,
		BannerImage:  c.BannerImage,
		Cuisines:     cuisines,
		Specialties:  specialties,
		PrepTime:     c.PrepTime,
		MinimumOrder: c.MinimumOrder,
		// DeliveryFee/DeliveryFeeFlat are filled by the handler (services.DeliveryFeeFrom
		// reads platform policy, which models must not import).
		PriceRange:                priceRangeFromMinOrder(c.MinimumOrder),
		ServiceRadius:             c.ServiceRadius,
		OffersPickup:              c.OffersPickup,
		OffersSelfDelivery:        c.OffersSelfDelivery,
		SelfDeliveryTiers:         c.DeliveryTiers(),
		SelfDeliveryBaseFee:       c.SelfDeliveryBaseFee,
		SelfDeliveryFreeRadiusKm:  c.SelfDeliveryFreeRadiusKm,
		SelfDeliveryPerKm:         c.SelfDeliveryPerKm,
		SelfDeliveryMaxFee:        c.SelfDeliveryMaxFee,
		SelfDeliveryMaxDistanceKm: c.SelfDeliveryMaxDistanceKm,
		Rating:                    c.Rating,
		TotalReviews:              c.TotalReviews,
		LikeCount:                 c.LikeCount,
		SubscriberCount:           c.SubscriberCount,
		ArticleReactionCount:      c.ArticleReactionCount,
		TotalOrders:               c.TotalOrders,
		IsVerified:                c.IsVerified,
		IsFeatured:                c.IsFeatured && c.FeaturedUntil != nil && c.FeaturedUntil.After(time.Now()),
		IsOnline:                  c.AcceptingOrders,
		AcceptingOrders:           c.AcceptingOrders,
		AutoScheduleEnabled:       c.AutoScheduleEnabled,
		PausedUntil:               c.PausedUntil,
		KitchenPhotos:             kitchenPhotos,
		KitchenType:               kitchenType,
		Vertical:                  c.EffectiveVertical(),
		SellsBakery:               c.OffersBakery(),
		City:                      c.City,
		State:                     c.State,
		Country:                   country,
		Currency:                  currency,
		Timezone:                  c.Timezone,
		Latitude:                  c.Latitude,
		Longitude:                 c.Longitude,
		CreatedAt:                 c.CreatedAt,
	}
}

// currencyForCountryLocal mirrors services.CurrencyForCountry. It exists
// here only so the model's ToResponse can derive a currency without
// importing the services package (which would create a cycle —
// services imports models).
func currencyForCountryLocal(country string) string {
	switch strings.ToUpper(country) {
	case "US":
		return "usd"
	case "GB":
		return "gbp"
	case "CA":
		return "cad"
	case "AU":
		return "aud"
	case "NZ":
		return "nzd"
	case "SG":
		return "sgd"
	case "HK":
		return "hkd"
	case "AE":
		return "aed"
	case "JP":
		return "jpy"
	case "KR":
		return "krw"
	case "MY":
		return "myr"
	case "TH":
		return "thb"
	case "CH":
		return "chf"
	case "SE":
		return "sek"
	case "NO":
		return "nok"
	case "DK":
		return "dkk"
	case "DE", "FR", "IT", "ES", "NL", "BE", "AT", "PT", "IE", "FI", "GR", "LU", "SK", "SI", "EE", "LV", "LT", "CY", "MT":
		return "eur"
	case "IN", "":
		return "inr"
	default:
		return "inr"
	}
}

// ToPublicResponse builds a response that includes operating hours from schedules.
func (c *ChefProfile) ToPublicResponse(schedules []ChefSchedule) ChefProfileResponse {
	resp := c.ToResponse()

	dayNames := map[int]string{
		0: "sunday", 1: "monday", 2: "tuesday", 3: "wednesday",
		4: "thursday", 5: "friday", 6: "saturday",
	}

	operatingHours := make(map[string]interface{})
	for _, s := range schedules {
		name, ok := dayNames[s.DayOfWeek]
		if !ok || s.IsClosed {
			continue
		}
		operatingHours[name] = map[string]string{
			"open":  s.OpenTime,
			"close": s.CloseTime,
		}
	}
	resp.OperatingHours = operatingHours
	return resp
}

// ToClosedResponse is the reduced payload for an established kitchen that an
// admin has currently flipped into test mode for debugging.
//
// It carries the kitchen's identity — name, slug, images, cuisines — and
// nothing else: no menu, no prices, no minimum order, no delivery options, no
// rating, and AcceptingOrders forced false. Its regulars see a kitchen that is
// closed today, which is true and reassuring, rather than a kitchen that has
// disappeared, which reads as "they shut down".
//
// Built as a fresh struct rather than by blanking fields on ToResponse, so a
// field added to the full response later cannot silently start leaking here.
func (c *ChefProfile) ToClosedResponse() ChefProfileResponse {
	return ChefProfileResponse{
		ID:              c.ID,
		UserID:          c.UserID,
		BusinessName:    c.BusinessName,
		Slug:            c.EffectiveSlug(),
		ProfileImage:    c.ProfileImage,
		BannerImage:     c.BannerImage,
		Cuisines:        []string(c.Cuisines),
		Vertical:        c.EffectiveVertical(),
		SellsBakery:     c.OffersBakery(),
		City:            c.City,
		State:           c.State,
		AcceptingOrders: false,
		IsOnline:        false,
		// Say why, rather than leaving the app to guess from two false flags.
		// Only ever reached for a test-mode kitchen (services.ChefVisibility
		// returns VisibilityClosed for nothing else), so "maintenance" is
		// honest without disclosing that the kitchen is being debugged.
		UnavailableMessage: ClosedForMaintenanceMessage,
	}
}
