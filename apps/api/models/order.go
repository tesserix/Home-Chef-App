package models

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// parseOrderItemModifiers decodes the JSON modifier snapshot on an order line,
// returning an empty slice for blank/invalid data (#232).
func parseOrderItemModifiers(s string) []OrderItemModifier {
	out := []OrderItemModifier{}
	if s == "" || s == "[]" {
		return out
	}
	_ = json.Unmarshal([]byte(s), &out)
	return out
}

// ParsedModifiers returns this line's selected add-ons (#232), for surfaces
// outside the models package (e.g. the invoice generator).
func (i *OrderItem) ParsedModifiers() []OrderItemModifier {
	return parseOrderItemModifiers(i.Modifiers)
}

// ResolveAcceptFulfillmentTime computes the chef's response to a customer's
// requested fulfilment time at accept (#709):
//   - chef supplied a time that differs from the request by >10 min → PROPOSED
//   - chef supplied a matching time (or the customer gave none) → CONFIRMED
//   - chef supplied no time but the customer requested one → CONFIRMED as-is
//   - neither → ("", nil): the order stays "as soon as ready"
//
// Pure + deterministic so the accept handshake is unit-testable.
func ResolveAcceptFulfillmentTime(requested, chefProvided *time.Time) (*time.Time, string) {
	if chefProvided != nil {
		t := chefProvided.UTC()
		if requested != nil {
			d := t.Sub(requested.UTC())
			if d < 0 {
				d = -d
			}
			if d > 10*time.Minute {
				return &t, "proposed"
			}
		}
		return &t, "confirmed"
	}
	if requested != nil {
		r := requested.UTC()
		return &r, "confirmed"
	}
	return nil, ""
}

// EffectiveDeliveryFee is the delivery fee the customer EFFECTIVELY paid — the
// chef's chosen figure (DeliveryFeeFinal) when they lowered it at accept (#703),
// otherwise the charged DeliveryFee. Refund, settlement, and payout paths must
// use THIS, not the raw DeliveryFee: after #703 already refunded the (estimate −
// final) difference, refunding the full estimate again would double-refund the
// delivery portion, and paying the chef the full estimate would over-pay them.
// ChefEarnsDeliveryFee reports whether the delivery fee on this order is the
// kitchen's money.
//
// It is, once the chef is recorded as the carrier. Before Mark Ready nobody has
// chosen a carrier yet, so a fee priced from the chef's OWN published rates is
// projected as theirs — that projection is the figure the chef accepts the order
// on, and omitting it showed a payout that contradicted the customer's receipt.
// A platform or 3PL fee is never the kitchen's, at any stage.
func (o *Order) ChefEarnsDeliveryFee() bool {
	switch o.FulfillmentType {
	case FulfillmentPickup:
		return false
	case FulfillmentChefDelivery:
		return true
	default:
		return o.DeliveryFeeSource == DeliveryFeeSourceChef && o.CarrierUnassigned()
	}
}

// CarrierUnassigned is true while the order is still in the kitchen — Mark Ready
// is where the delivery leg is handed to whoever carries it.
func (o *Order) CarrierUnassigned() bool {
	switch o.Status {
	case OrderStatusPending, OrderStatusAccepted, OrderStatusPreparing:
		return true
	default:
		return false
	}
}

func (o *Order) EffectiveDeliveryFee() float64 {
	if o.DeliveryFeeFinal != nil {
		return *o.DeliveryFeeFinal
	}
	return o.DeliveryFee
}

type OrderStatus string

const (
	// Who priced an order's delivery fee (Order.DeliveryFeeSource).
	DeliveryFeeSourceChef     = "chef"
	DeliveryFeeSourcePlatform = "platform"
	DeliveryFeeSourceProvider = "provider"

	OrderStatusPending    OrderStatus = "pending"
	OrderStatusAccepted   OrderStatus = "accepted"
	OrderStatusPreparing  OrderStatus = "preparing"
	OrderStatusReady      OrderStatus = "ready"
	OrderStatusPickedUp   OrderStatus = "picked_up"
	OrderStatusDelivering OrderStatus = "delivering"
	OrderStatusDelivered  OrderStatus = "delivered"
	OrderStatusCancelled  OrderStatus = "cancelled"
	// OrderStatusRejected is a chef declining a pending order — semantically a
	// chef-initiated cancellation (releases reserved capacity + triggers the
	// cancellation/refund path). The vendor app sends this status; without the
	// enum it was stored as an invalid string and skipped the cancel side-effects.
	OrderStatusRejected OrderStatus = "rejected"
	OrderStatusRefunded OrderStatus = "refunded"
)

type PaymentStatus string

const (
	PaymentPending   PaymentStatus = "pending"
	PaymentCompleted PaymentStatus = "completed"
	PaymentFailed    PaymentStatus = "failed"
	PaymentRefunded  PaymentStatus = "refunded"
)

// FulfillmentType is how an order reaches the customer.
type FulfillmentType string

const (
	FulfillmentDelivery     FulfillmentType = "delivery"      // 3PL rider (default)
	FulfillmentChefDelivery FulfillmentType = "chef_delivery" // chef delivers (Phase 2)
	FulfillmentPickup       FulfillmentType = "pickup"        // customer collects
)

type Order struct {
	// Live/test data partition. See models.ModePartition.
	ModePartition

	ID              uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	OrderNumber     string          `gorm:"uniqueIndex;not null" json:"orderNumber"`
	CustomerID      uuid.UUID       `gorm:"type:uuid;not null;index" json:"customerId"`
	ChefID          uuid.UUID       `gorm:"type:uuid;not null;index" json:"chefId"`
	DeliveryID      *uuid.UUID      `gorm:"type:uuid;index" json:"deliveryId,omitempty"`
	Status          OrderStatus     `gorm:"type:varchar(20);default:'pending'" json:"status"`
	PaymentStatus   PaymentStatus   `gorm:"type:varchar(20);default:'pending'" json:"paymentStatus"`
	PaymentMethod   string          `gorm:"" json:"paymentMethod"`
	FulfillmentType FulfillmentType `gorm:"type:varchar(16);default:'delivery'" json:"fulfillmentType"`

	// Pricing
	Subtotal float64 `gorm:"not null" json:"subtotal"`
	// DeliveryFee is the amount CHARGED, from the chef's published pricing or the
	// carrier's quote. It is settled at checkout and stays frozen as the billed
	// figure on the invoice.
	DeliveryFee float64 `gorm:"default:0" json:"deliveryFee"`
	// DeliveryFeeSource records WHOSE price this was — the chef's own rates, the
	// platform's flat fee, or a 3PL quote. It is the only way to know, before a
	// carrier is chosen at Mark Ready, whether the fee is the kitchen's to earn.
	// Empty on orders placed before the column existed.
	DeliveryFeeSource string `gorm:"type:varchar(10)" json:"deliveryFeeSource,omitempty"`
	// DeliveryFeeFinal is the fee the CHEF chose at accept (#703): 0 ≤ it ≤
	// DeliveryFee. When set below DeliveryFee, the difference was refunded to the
	// customer (tracked in RefundAmount) and the chef is settled on this figure.
	// Nil = the chef confirmed the charged fee as-is.
	DeliveryFeeFinal *float64 `gorm:"" json:"deliveryFeeFinal,omitempty"`
	// PlatformFee is the platform's own charge on the order (subtotal ×
	// PlatformFeePercent), shown to the customer as "Platform fee". The DB column is
	// still `service_fee` — the Go/API name was corrected but the column is pinned here
	// so no migration is needed (schemas live in tesserix-k8s).
	PlatformFee float64 `gorm:"column:service_fee;default:0" json:"platformFee"`
	Tax         float64 `gorm:"default:0" json:"tax"`
	// TaxRate / TaxName freeze the rule applied when the order was placed so
	// that later edits to TaxRate rows don't retroactively change historical
	// invoices. TaxName is the label shown on the invoice ("GST", "VAT", ...).
	TaxRate float64 `gorm:"default:0" json:"taxRate"`
	TaxName string  `gorm:"type:varchar(40);default:''" json:"taxName"`
	// Per-supply snapshot: the amount and the rate each component was taxed at,
	// frozen so a later rate change cannot restate a historical invoice or a
	// refund. All zero on orders placed before tax became per-component — those
	// are one supply at TaxRate, which is how they were charged.
	TaxFood         float64 `gorm:"default:0" json:"taxFood"`
	TaxService      float64 `gorm:"default:0" json:"taxService"`
	TaxDelivery     float64 `gorm:"default:0" json:"taxDelivery"`
	TaxRateFood     float64 `gorm:"default:0" json:"taxRateFood"`
	TaxRateService  float64 `gorm:"default:0" json:"taxRateService"`
	TaxRateDelivery float64 `gorm:"default:0" json:"taxRateDelivery"`
	// TaxInclusive freezes whether the rate was already inside the charged base
	// (EU VAT and friends) or added on top (Indian GST). Without it a receipt
	// cannot tell whether the tax line is part of the total or additional to it.
	// Defaults false, which is correct for every order placed before it existed.
	TaxInclusive bool `gorm:"default:false" json:"taxInclusive"`
	// TaxServiceInclusive freezes whether the platform fee was quoted all-in with
	// the GST backed out of it, separately from the food — the two can differ.
	TaxServiceInclusive bool `gorm:"default:false" json:"taxServiceInclusive"`
	// TaxDeliveryByPlatform freezes WHICH delivery rule applied: a platform-arranged
	// rider is a notified §9(5) local-delivery supply, a chef carrying their own
	// food is arguable as part of the composite restaurant supply. The carrier is
	// chosen at Mark Ready, so the decision is recorded at checkout and never
	// re-derived — otherwise a later carrier switch would restate a tax invoice.
	TaxDeliveryByPlatform bool `gorm:"default:false" json:"taxDeliveryByPlatform"`
	// CommissionRate freezes the platform commission rate applied when the order
	// was placed, so a later admin retune of the runtime rate cannot make the
	// settlement statement disagree with the Route transfer already sent (#390).
	// 0/unset for legacy rows → callers fall back to the live rate/default.
	CommissionRate float64 `gorm:"default:0" json:"commissionRate"`
	Tip            float64 `gorm:"default:0" json:"tip"`       // Legacy: total tip (kept for backward compat)
	ChefTip        float64 `gorm:"default:0" json:"chefTip"`   // Tip for the chef/kitchen
	DriverTip      float64 `gorm:"default:0" json:"driverTip"` // Tip for the delivery driver
	Discount       float64 `gorm:"default:0" json:"discount"`
	// ChefFundedDiscount is the portion of Discount funded by the chef via a
	// chef-funded promo (#39). It is billed to the chef at settlement (subtracted
	// from their Route payout + earnings); platform-funded promos leave it 0 and
	// the platform absorbs the discount. Always 0 ≤ ChefFundedDiscount ≤ Discount.
	ChefFundedDiscount float64 `gorm:"default:0" json:"chefFundedDiscount"`
	Total              float64 `gorm:"not null" json:"total"`
	// WalletApplied is the store credit applied at checkout (#141). The customer
	// is charged (Total − WalletApplied) at the gateway; the chef/driver splits are
	// still settled in full (the wallet-covered slice is topped up from the platform
	// balance). Recorded at payment-create, debited from the wallet on capture.
	WalletApplied float64 `gorm:"default:0" json:"walletApplied"`
	// GatewaySplitPaise is the chef share attached as a Cashfree Easy Split at
	// capture — settled by the gateway directly to the chef, so the weekly
	// statement must NOT pay it again. 0 means full platform capture.
	GatewaySplitPaise int `gorm:"default:0" json:"-"`
	// LoyaltyApplied is the rupee value of loyalty points spent on this order at
	// checkout, and LoyaltyPointsSpent the points debited to fund it. Like
	// WalletApplied these shrink the gateway capture but never the chef or driver
	// payout — the platform funds the difference.
	LoyaltyApplied     float64 `gorm:"default:0" json:"loyaltyApplied"`
	LoyaltyPointsSpent float64 `gorm:"default:0" json:"loyaltyPointsSpent"`
	// WalletRefunded / LoyaltyRefunded track how much of each funding source has
	// ALREADY been returned to the customer. Without them, two successive partial
	// refunds would each compute their share of the ORIGINAL slice and together
	// return more than that source ever funded.
	WalletRefunded  float64 `gorm:"default:0" json:"walletRefunded"`
	LoyaltyRefunded float64 `gorm:"default:0" json:"loyaltyRefunded"`
	PromoCode       string  `gorm:"" json:"promoCode,omitempty"`
	// Currency is the 3-letter ISO code the customer is charged in. Frozen
	// at order creation from the chef's settlement currency so later edits
	// on the chef profile don't invalidate an in-flight payment.
	Timezone string `gorm:"type:varchar(64)" json:"timezone"`
	Currency string `gorm:"type:varchar(3);default:'INR'" json:"currency"`

	// Delivery Address
	DeliveryAddressLine1 string `gorm:"" json:"deliveryAddressLine1"`
	DeliveryAddressLine2 string `gorm:"" json:"deliveryAddressLine2"`
	// PII companions (#710 P1) — the address snapshot frozen at order time.
	DeliveryAddressLine1Enc   EncryptedString `gorm:"column:delivery_address_line1_enc;type:text" json:"-"`
	DeliveryAddressLine2Enc   EncryptedString `gorm:"column:delivery_address_line2_enc;type:text" json:"-"`
	DeliveryAddressCity       string          `gorm:"" json:"deliveryAddressCity"`
	DeliveryAddressState      string          `gorm:"" json:"deliveryAddressState"`
	DeliveryAddressPostalCode string          `gorm:"" json:"deliveryAddressPostalCode"`
	// ISO-3166 alpha-2 country used to pick the tax rule and for invoicing.
	DeliveryAddressCountry string  `gorm:"type:varchar(2);default:'IN'" json:"deliveryAddressCountry"`
	DeliveryLatitude       float64 `gorm:"" json:"deliveryLatitude"`
	DeliveryLongitude      float64 `gorm:"" json:"deliveryLongitude"`
	DeliveryInstructions   string  `gorm:"type:text" json:"deliveryInstructions"`

	// Timing
	EstimatedPrepTime     int        `gorm:"" json:"estimatedPrepTime"` // minutes
	EstimatedDeliveryTime int        `gorm:"" json:"estimatedDeliveryTime"`
	ReservedCapacityDay   *time.Time `gorm:"type:date" json:"-"`
	ScheduledFor          *time.Time `gorm:"" json:"scheduledFor,omitempty"`
	// DeliverySlot is the named scheduled-delivery slot this order was placed
	// for (#51): "" (ASAP / unscheduled), "lunch", or "dinner". When set,
	// ScheduledFor holds the slot window start on the chosen IST day and the
	// chef's per-slot daily capacity was reserved at order time.
	DeliverySlot string `gorm:"type:varchar(8)" json:"deliverySlot,omitempty"`
	// Home-tiffin scheduling handshake (#709). Unlike a restaurant with fixed
	// slots, a home cook cooks to order: the customer SUGGESTS a time and the chef
	// APPROVES or PROPOSES a different one at accept.
	//   RequestedFulfillmentAt — the time the customer asked for (delivery arrival
	//     or pickup collection). Nil = "as soon as ready" (let the chef decide).
	//   ConfirmedFulfillmentAt — the time the chef agreed to / proposed at accept.
	//   FulfillmentTimeStatus  — requested | confirmed | proposed | declined.
	RequestedFulfillmentAt *time.Time `gorm:"" json:"requestedFulfillmentAt,omitempty"`
	ConfirmedFulfillmentAt *time.Time `gorm:"" json:"confirmedFulfillmentAt,omitempty"`
	FulfillmentTimeStatus  string     `gorm:"type:varchar(12)" json:"fulfillmentTimeStatus,omitempty"`
	AcceptedAt             *time.Time `gorm:"" json:"acceptedAt,omitempty"`
	// AcceptReminderCount / LastAcceptReminderAt track the pre-close nudges (#694):
	// from 2h before the kitchen closes, every 30 minutes, the chef is reminded of
	// an order still not accepted. The count is how many have fired; the sweep uses
	// it to know whether the next scheduled nudge is owed, so a 5-minute sweep tick
	// cannot double-send within one 30-minute slot.
	AcceptReminderCount  int        `gorm:"not null;default:0" json:"acceptReminderCount"`
	LastAcceptReminderAt *time.Time `gorm:"" json:"lastAcceptReminderAt,omitempty"`
	// StaleReminderCount / LastStaleReminderAt track the nudges for an order the chef
	// ACCEPTED and then never finished. Separate from the accept nudges above: those
	// chase an order nobody has taken, these chase one somebody took and dropped.
	StaleReminderCount  int        `gorm:"not null;default:0" json:"staleReminderCount"`
	LastStaleReminderAt *time.Time `gorm:"" json:"lastStaleReminderAt,omitempty"`
	PreparedAt          *time.Time `gorm:"" json:"preparedAt,omitempty"`
	PickedUpAt          *time.Time `gorm:"" json:"pickedUpAt,omitempty"`
	DeliveredAt         *time.Time `gorm:"" json:"deliveredAt,omitempty"`
	CancelledAt         *time.Time `gorm:"" json:"cancelledAt,omitempty"`
	CancelReason        string     `gorm:"" json:"cancelReason,omitempty"`

	// Special Instructions
	SpecialInstructions string `gorm:"type:text" json:"specialInstructions"`

	// Lifecycle photos (public GCS URLs). The chef must attach these at the
	// matching transition (enforced in the vendor app):
	//   ReadyPhotoURL    — the prepared dish, captured when the chef marks the
	//                      order ready. Shown to the customer for trust/appetite.
	//   HandoverPhotoURL — proof-of-handover at pickup, captured when the chef
	//                      marks a pickup order handed over (dispute evidence).
	ReadyPhotoURL    string `gorm:"type:text" json:"-"`
	HandoverPhotoURL string `gorm:"type:text" json:"-"`

	// Payment gateway. PaymentProvider records which gateway handled this
	// order so refunds, reconciliation, and webhooks read the correct
	// provider-specific ID below. Inherited from ChefProfile.PaymentProvider
	// at order creation time so late-switching a chef doesn't invalidate
	// already-placed orders.
	PaymentProvider string `gorm:"type:varchar(20);default:'cashfree'" json:"paymentProvider"`
	// Gateway ids. Each is covered by a PARTIAL unique index (WHERE col <> '') created in
	// database.go's postMigrate block (#395·1) — a plain GORM uniqueIndex tag can't be used
	// because wallet-only/unpaid/Stripe/meal-plan-day-shell orders share the empty default.
	StripeDirectAccount string `gorm:"default:''" json:"-"` // frozen account for direct charges, empty for platform charges
	StripePaymentIntentID string     `gorm:"" json:"-"` // Stripe PaymentIntent ID (unique when set)
	GatewayOrderID        string     `gorm:"" json:"-"` // Gateway order ID (unique when set)
	GatewayPaymentID      string     `gorm:"" json:"-"` // Gateway payment ID (unique when set)
	RefundID              string     `gorm:"" json:"-"` // Gateway refund ID (if refunded)
	RefundedAt            *time.Time `gorm:"" json:"refundedAt,omitempty"`
	RefundAmount          float64    `gorm:"default:0" json:"refundAmount"`
	RefundReason          string     `gorm:"" json:"refundReason,omitempty"`
	RefundInitiatedBy     string     `gorm:"type:varchar(20)" json:"refundInitiatedBy,omitempty"` // chef, admin, system

	// Payout hold (#387). Independent of Status: on delivery the hold becomes
	// awaiting_customer_confirmation (no money moves); the customer confirming
	// advances it to release_eligible, which the admin payout queue (#388)
	// consumes to drive the real payout release. release_eligible itself moves
	// no money. Empty for meal-plan/consolidated orders (they settle their own).
	PayoutHoldStatus    PayoutHoldStatus `gorm:"type:varchar(32);default:''" json:"payoutHoldStatus,omitempty"`
	CustomerConfirmedAt *time.Time       `gorm:"" json:"customerConfirmedAt,omitempty"`

	// PayoutSettledAt marks that the money seam actually completed (#459) — stamped
	// only AFTER releaseMoney/reverseMoney returns nil. It decouples
	// status-committed (payout_hold_status flipped in the primary tx) from
	// money-confirmed-moved: a released/reversed row with settled_at NULL is drift
	// the payout-reconcile cron re-drives. PayoutSettleAttempts bounds those
	// re-drives (alert + stop at the cap for a permanently-bad transfer).
	PayoutSettledAt      *time.Time `gorm:"" json:"payoutSettledAt,omitempty"`
	PayoutSettleAttempts int        `gorm:"default:0" json:"-"`

	// BilledStatementID is the WeeklyStatement this order has been settled to the
	// chef on (#927). Set when a statement bills it, or when the catch-up credit
	// settles an order its own week's statement had to skip.
	//
	// It exists because "has this order already paid the chef?" was previously only
	// INFERABLE — statements store frozen totals and re-derive their line items, so
	// nothing recorded which orders a statement actually covered. That is precisely
	// why the escrow hold machine and the statement batch could not be reconciled:
	// neither could tell whether the other had already paid. Making it a recorded
	// fact is what lets an order be paid at most once across both paths.
	BilledStatementID *uuid.UUID `gorm:"type:uuid;index" json:"-"`

	// SettledNetPayout is how much of this order's net payout the chef has actually
	// been credited, across the statement that billed it and any later catch-up.
	//
	// BilledStatementID answers "has this order paid the chef?" but not "for how
	// much" — so an order billed for LESS than it is now worth was indistinguishable
	// from one billed in full, and the catch-up (which selects on an unset stamp)
	// could never see it. That is D-15: a tip landed on an order after its week had
	// frozen and nothing would ever pay it.
	//
	// NULL means "not recorded" — orders stamped by BackfillBilledStatementIDs, whose
	// statements predate this column. The under-billed sweep skips them rather than
	// guessing, because a wrong guess pays twice.
	SettledNetPayout *float64 `gorm:"" json:"-"`

	// ChefTipAt is when the chef's tip was written. Without it, a tip that appears on
	// an already-billed order cannot be told apart from one the statement builder
	// dropped — the two have opposite fixes (D-15).
	ChefTipAt *time.Time `gorm:"" json:"-"`

	CreatedAt time.Time      `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime" json:"updatedAt"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	// Customer/Chef are loadable for handlers that need to render names
	// or look up profile fields, but NEVER serialized as raw User/ChefProfile
	// structs. Inlining them previously leaked the customer's
	// EmailVerified/PhoneVerified/TOTPEnabled/AuthProvider/LastLoginAt to
	// any chef who fetched the order, and the chef's profile to the
	// customer. Handlers must add explicit name/email fields they want to
	// expose (the admin orders endpoint already does this via customerName).
	Customer Customer    `gorm:"foreignKey:CustomerID;references:ID" json:"-"`
	Chef     ChefProfile `gorm:"foreignKey:ChefID" json:"-"`
	Items    []OrderItem `gorm:"foreignKey:OrderID" json:"items,omitempty"`
	Delivery *Delivery   `gorm:"foreignKey:OrderID" json:"delivery,omitempty"`
	Review   *Review     `gorm:"foreignKey:OrderID" json:"review,omitempty"`
}

// Customer is an alias for User for clarity in Order relationships
type Customer = User

type OrderItem struct {
	// Live/test data partition. See models.ModePartition.
	ModePartition

	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	OrderID    uuid.UUID `gorm:"type:uuid;not null;index" json:"orderId"`
	MenuItemID uuid.UUID `gorm:"type:uuid;not null" json:"menuItemId"`
	Name       string    `gorm:"not null" json:"name"`
	Price      float64   `gorm:"not null" json:"price"`
	Quantity   int       `gorm:"not null" json:"quantity"`
	Subtotal   float64   `gorm:"not null" json:"subtotal"`
	Notes      string    `gorm:"" json:"notes,omitempty"`
	// Modifiers is a JSON snapshot of the selected add-ons for this line (#232) —
	// []OrderItemModifier{groupName, optionName, priceDelta}. Subtotal already
	// includes their deltas; this is the immutable breakdown for the order + invoice.
	Modifiers string `gorm:"type:jsonb;default:'[]'" json:"-"`
	// BakeryDetails is the JSON snapshot of a configured bakery line (#1065) —
	// weight, shape, flavour, egg/sugar choice, message. Empty for ordinary
	// dishes. Subtotal already includes its deltas. See OrderItemBakery.
	//
	// A pointer because an ordinary dish must write SQL NULL: an empty Go string
	// reaches jsonb as '' and Postgres rejects it (22P02), which failed every
	// order that carried a non-bakery line.
	BakeryDetails *string   `gorm:"type:jsonb" json:"-"`
	CreatedAt     time.Time `gorm:"autoCreateTime" json:"createdAt"`

	// Per-line cancellation — set when the chef marks a single line item
	// as unfulfillable mid-prep. The order itself stays accepted /
	// preparing so the remaining lines continue; only this line's
	// subtotal (+ proportional tax) is refunded to the customer.
	// RefundID is the gateway refund identifier returned by Cashfree /
	// Stripe; used as the idempotency anchor so retries of the same
	// per-line cancel don't double-refund.
	IsCancelled     bool       `gorm:"default:false" json:"isCancelled"`
	CancelledReason string     `gorm:"type:varchar(40)" json:"cancelledReason,omitempty"`
	CancelledAt     *time.Time `gorm:"" json:"cancelledAt,omitempty"`
	RefundID        string     `gorm:"" json:"-"`
	RefundAmount    float64    `gorm:"default:0" json:"refundAmount,omitempty"`

	Order    Order    `gorm:"foreignKey:OrderID" json:"-"`
	MenuItem MenuItem `gorm:"foreignKey:MenuItemID" json:"menuItem,omitempty"`
}

// CancelReason enumerates the reason values mobile + admin send when
// cancelling an order or per-line item. Kept narrow on purpose — open-
// ended free-text reasons read worse on the customer email + harder
// to bucket in analytics.
type CancelReason string

const (
	CancelReasonOutOfIngredient  CancelReason = "out_of_ingredient"
	CancelReasonEquipmentFailure CancelReason = "equipment_failure"
	CancelReasonCustomerRequest  CancelReason = "customer_request"
	CancelReasonOther            CancelReason = "other"
)

// customerCancelReason is what each reason reads as to the customer. The chef
// picked a labelled button; showing them the database value behind it is D-17.
// Deliberately not the chef's own wording — "I'm out of an ingredient" is the
// chef's first person and makes no sense on the customer's screen.
var customerCancelReason = map[CancelReason]string{
	CancelReasonOutOfIngredient:  "The chef ran out of an ingredient",
	CancelReasonEquipmentFailure: "The chef had an equipment problem",
	CancelReasonCustomerRequest:  "You asked for this order to be cancelled",
	CancelReasonOther:            "The chef wasn't able to complete this order",
}

// CustomerCancelReason renders a stored cancel reason for the customer.
//
// The column holds two different things: one of the four chef-picked enum values,
// and free apology text written by the platform's own void paths ("payment not
// completed"). Anything not in the enum is already prose and passes through
// unchanged, so this can be applied to the column without knowing which wrote it.
func CustomerCancelReason(raw string) string {
	if label, ok := customerCancelReason[CancelReason(raw)]; ok {
		return label
	}
	return raw
}

// IsValid reports whether r is one of the four allowed cancel reasons.
// Handlers should reject anything else with 400 so the column stays
// queryable for ops dashboards.
func (r CancelReason) IsValid() bool {
	switch r {
	case CancelReasonOutOfIngredient, CancelReasonEquipmentFailure,
		CancelReasonCustomerRequest, CancelReasonOther:
		return true
	}
	return false
}

// DTOs
// OrderSource tags where an order originated so the vendor feed can group it
// (#435). Derived at response time from the reverse links (meal-plan day,
// subscription fulfilment, group order) — not a stored column.
type OrderSource string

const (
	OrderSourceAlacarte     OrderSource = "alacarte"
	OrderSourceMealPlan     OrderSource = "meal_plan"
	OrderSourceSubscription OrderSource = "subscription"
	OrderSourceGroup        OrderSource = "group"
)

// TipEligibility reports which tip legs an order can actually pay out (#1029).
// The rule that fills it is services.TipEligibilityFor — it needs the gateway
// constants, so only the shape lives here. A nil TipEligibility on a response
// means "not computed" and callers should fall back to their previous
// behaviour; false means "we checked, and this leg cannot be paid".
type TipEligibility struct {
	Chef  bool `json:"chef"`
	Rider bool `json:"rider"`
}

// Any reports whether a tip can reach anyone on this order — the gate for
// showing the tip entry point at all.
func (t TipEligibility) Any() bool { return t.Chef || t.Rider }

type OrderResponse struct {
	PaymentMethod   string          `json:"paymentMethod,omitempty"`
	ID              uuid.UUID       `json:"id"`
	OrderNumber     string          `json:"orderNumber"`
	Status          OrderStatus     `json:"status"`
	FulfillmentType FulfillmentType `json:"fulfillmentType"`
	PaymentStatus   PaymentStatus   `json:"paymentStatus"`
	PaymentProvider string          `json:"paymentProvider,omitempty"`
	Currency        string          `json:"currency"`
	Timezone        string          `json:"timezone"`
	// Which tip legs this order can actually pay out (#1029). Populated by the
	// handlers that preload Chef + Delivery; nil elsewhere, meaning "unknown".
	TipEligibility *TipEligibility `json:"tipEligibility,omitempty"`
	// Source groups the order in the vendor feed (à-la-carte / meal-plan day /
	// subscription day / group). Set by the chef-orders handler (#435).
	Source OrderSource `json:"source,omitempty"`
	// DeliveryFailureReported flags a row under an OPEN delivery-failure review
	// (#393): the chef reported "couldn't deliver" and an admin hasn't yet ruled
	// on the money. The status stays picked_up, so the vendor app uses this to
	// route the order to History instead of the live queue. Set by the chef-orders
	// handler (absent from the base DTO / ToResponse).
	DeliveryFailureReported bool `json:"deliveryFailureReported,omitempty"`
	// OffersSelfDelivery is the chef's self-delivery CAPABILITY (the "I deliver
	// myself" toggle) — the authoritative gate for offering the carrier choice,
	// NOT the distance fields (which are 0 when no radius is set and so cannot
	// tell "can't self-deliver" apart from "no radius configured").
	//
	// RiderDispatchAvailable is COMPUTED: whether any 3PL provider is enabled,
	// i.e. whether "hand to a rider" is a real option at all. With every provider
	// disabled a `delivery` order at `ready` has NO carrier coming for it, so the
	// chef surfaces must offer self-delivery or the order can never complete.
	//
	// Both are set by the chef-facing handlers (list + detail) and absent from
	// the base DTO, so customer endpoints never carry chef configuration.
	OffersSelfDelivery     bool `json:"offersSelfDelivery,omitempty"`
	RiderDispatchAvailable bool `json:"riderDispatchAvailable,omitempty"`
	// CustomerName and CustomerPhone are populated by handlers that load the
	// Customer relation (e.g. chef order list, chef order detail). They are
	// intentionally absent from the base DTO so customer-facing endpoints
	// cannot accidentally return chef-side data.
	CustomerName  string  `json:"customerName,omitempty"`
	CustomerPhone string  `json:"customerPhone,omitempty"`
	Subtotal      float64 `json:"subtotal"`
	DeliveryFee   float64 `json:"deliveryFee"`
	// DeliveryFeeFinal is the chef's chosen fee at accept (#703) when they reduced
	// it; the difference vs DeliveryFee was refunded. Nil = charged as-is.
	DeliveryFeeFinal *float64 `json:"deliveryFeeFinal,omitempty"`
	// ChefPayout is what the CHEF is paid for this order — food + delivery (only
	// when they carried it) + tip − penalty. Status `pending` once the row is
	// written at delivery, `estimated` before that: a chef decides whether to take
	// an order when it arrives, so the figure has to exist from the moment they
	// first see it. Same formula either way.
	//
	// The chef's screens render this and never the customer-facing figures below,
	// which carry the platform's fee and GST (D-21). Set by the chef-facing and
	// admin handlers; absent from the base DTO so customer endpoints never carry it.
	HasStripeReceipt bool `json:"hasStripeReceipt,omitempty"`
	ChefPayout  *ChefPayoutResponse `json:"chefPayout,omitempty"`
	PlatformFee float64             `json:"platformFee"`
	Tax         float64             `json:"tax"`
	TaxRate     float64             `json:"taxRate"`
	TaxName     string              `json:"taxName,omitempty"`
	// TaxLines is the statutory split every surface renders — CGST+SGST, IGST, or
	// a single foreign tax line. Built here so the app, the web page and the PDF
	// cannot each reach a different answer; clients print Label and Amount as-is.
	TaxLines []TaxLine `json:"taxLines,omitempty"`
	// TaxBreakdown is the same tax stated per RATE, naming what each is charged
	// on — the form a tax invoice must take when one bill carries two rates. The
	// PDF and the admin render this; the apps render the summary above.
	TaxBreakdown []TaxLine `json:"taxBreakdown,omitempty"`
	// Rounding is the paise needed to make the lines above sum to Total. Non-zero
	// only for orders placed before the money was rounded at creation.
	Rounding        float64             `json:"rounding,omitempty"`
	Tip             float64             `json:"tip"`
	ChefTip         float64             `json:"chefTip,omitempty"`
	DriverTip       float64             `json:"driverTip,omitempty"`
	Discount        float64             `json:"discount"`
	Total           float64             `json:"total"`
	Items           []OrderItemResponse `json:"items"`
	DeliveryAddress AddressResponse     `json:"deliveryAddress"`
	// Chef is populated when the handler preloads the Chef relation
	// (customer order list/detail). Omitted otherwise so chef-facing
	// endpoints don't carry a redundant self-reference.
	Chef *OrderChefResponse `json:"chef,omitempty"`
	// Scheduled delivery slot (#51) — surfaced so the customer order
	// list/detail can show "Lunch · Mon 12:00" instead of "ASAP". Both omit
	// when the order is unscheduled (ASAP).
	ScheduledFor *time.Time `json:"scheduledFor,omitempty"`
	DeliverySlot string     `json:"deliverySlot,omitempty"`
	// Home-tiffin scheduling handshake (#709): the customer's requested time, the
	// chef's confirmed/proposed time, and the status the order detail renders.
	RequestedFulfillmentAt *time.Time `json:"requestedFulfillmentAt,omitempty"`
	ConfirmedFulfillmentAt *time.Time `json:"confirmedFulfillmentAt,omitempty"`
	FulfillmentTimeStatus  string     `json:"fulfillmentTimeStatus,omitempty"`
	// Lifecycle photos (public URLs) — the food-ready photo is shown to the
	// customer; the handover photo is dispute evidence for pickup orders.
	ReadyPhotoURL    string    `json:"readyPhotoUrl,omitempty"`
	HandoverPhotoURL string    `json:"handoverPhotoUrl,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	// Escrow payout-hold state (#387/#617). Surfaced so the customer app can render the
	// "Confirm received" CTA on a delivered order awaiting confirmation, plus the confirmed /
	// disputed states. Empty (and omitted) when there is no hold — i.e. whenever the escrow
	// flags are off — so the customer CTA degrades to nothing pre-launch.
	PayoutHoldStatus    PayoutHoldStatus `json:"payoutHoldStatus,omitempty"`
	CustomerConfirmedAt *time.Time       `json:"customerConfirmedAt,omitempty"`
	// Cancellation + refund, surfaced so a cancelled order can explain ITSELF
	// (#694). Without these the customer app renders an auto-void as a bare grey
	// "Cancelled" with no reason and no visible refund — reading as "they took my
	// money and cancelled my dinner". CancelReason carries the apology text; a
	// non-zero RefundAmount with RefundedAt set is the "refunded ₹X" the customer
	// is owed on screen, not just in a push.
	CancelReason string     `json:"cancelReason,omitempty"`
	RefundAmount float64    `json:"refundAmount,omitempty"`
	RefundedAt   *time.Time `json:"refundedAt,omitempty"`

	// How the refund was divided across the rails that funded the order
	// (SplitRefundByFunding). RefundAmount alone cannot tell the customer where
	// their money went: an order part-paid with credit refunds part to the card
	// and part to the wallet, and the app was stating the whole figure reached
	// whichever single destination the request recorded — "₹377 refunded to your
	// card" when ₹132.22 reached the card and ₹244.85 the wallet.
	WalletRefunded  float64 `json:"walletRefunded,omitempty"`
	LoyaltyRefunded float64 `json:"loyaltyRefunded,omitempty"`

	// And which rails PAID for it. Total is deliberately pre-rail — it is the
	// order's value, not the card charge — so a receipt showing Total alone cannot
	// be reconciled against the customer's bank statement (D-12: Total 393.05
	// against a 391.45 charge, with the 1.60 of loyalty applied at checkout
	// appearing nowhere). Gateway charge = Total − WalletApplied − LoyaltyApplied.
	WalletApplied  float64 `json:"walletApplied,omitempty"`
	LoyaltyApplied float64 `json:"loyaltyApplied,omitempty"`
}

// OrderChefResponse is the minimal chef identity the customer order
// list/detail render (business name + image). Kept small on purpose — the
// full chef profile is fetched separately when a detail view needs it.
type OrderChefResponse struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// BusinessName is the kitchen's registered name; Name mirrors it for
	// backward-compat. OwnerName is the proprietor (the actual home chef), shown
	// on the official receipt alongside the business. Regulatory IDs (FSSAI, GSTIN)
	// are printed on the customer's receipt for their records (see chef.go).
	BusinessName       string `json:"businessName,omitempty"`
	OwnerName          string `json:"ownerName,omitempty"`
	ImageURL           string `json:"imageUrl,omitempty"`
	FSSAILicenseNumber string `json:"fssaiLicenseNumber,omitempty"`
	GSTIN              string `json:"gstin,omitempty"`
	// State is the chef's (supplier's) state — the receipt uses it vs the delivery
	// state to split GST into CGST+SGST (intra) or IGST (inter) for compliance.
	State string `json:"state,omitempty"`
}

type OrderItemResponse struct {
	ID         uuid.UUID `json:"id"`
	MenuItemID uuid.UUID `json:"menuItemId"`
	Name       string    `json:"name"`
	Price      float64   `json:"price"`
	Quantity   int       `json:"quantity"`
	Subtotal   float64   `json:"subtotal"`
	Notes      string    `json:"notes,omitempty"`
	// Modifiers (#232) — the selected add-ons for this line.
	Modifiers []OrderItemModifier `json:"modifiers"`
	// Bakery (#1065) — the configuration a bakery line was ordered with. The
	// chef bakes from it and the customer's receipt prints it. Nil for a dish.
	Bakery *OrderItemBakery `json:"bakery,omitempty"`
	// BakerySummary is the same configuration as one line of display text, so
	// every surface renders it identically.
	BakerySummary string `json:"bakerySummary,omitempty"`
	// SpecialInstructions is an alias for Notes exposed in the vendor detail view.
	SpecialInstructions string `json:"specialInstructions,omitempty"`
	// IsVeg is resolved live from the MenuItem at response time. Omitted when nil
	// (legacy items predating the column, or items with no veg flag).
	IsVeg *bool `json:"isVeg,omitempty"`
	// Per-line cancellation state. Surfaced so the mobile order detail
	// can render the cancelled line with strikethrough + "Refunded ₹X"
	// while the rest of the order continues prep. Mirror of the same-
	// named columns on the OrderItem GORM model.
	IsCancelled     bool       `json:"isCancelled,omitempty"`
	CancelledReason string     `json:"cancelledReason,omitempty"`
	CancelledAt     *time.Time `json:"cancelledAt,omitempty"`
	RefundAmount    float64    `json:"refundAmount,omitempty"`
}

type AddressResponse struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2,omitempty"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postalCode"`
}

// ChefOrderDetailResponse is the full order shape returned by GET /chef/orders/:orderId.
// It extends OrderResponse with fields the vendor needs for kitchen operations.
type ChefOrderDetailResponse struct {
	OrderResponse
	StripeReceipt *StripeReceipt `json:"stripeReceipt,omitempty"`
	// Timing
	AcceptedAt            *time.Time `json:"acceptedAt,omitempty"`
	PreparedAt            *time.Time `json:"preparedAt,omitempty"`
	PickedUpAt            *time.Time `json:"pickedUpAt,omitempty"`
	DeliveredAt           *time.Time `json:"deliveredAt,omitempty"`
	CancelledAt           *time.Time `json:"cancelledAt,omitempty"`
	CancelReason          string     `json:"cancelReason,omitempty"`
	ScheduledFor          *time.Time `json:"scheduledFor,omitempty"`
	EstimatedPrepTime     int        `json:"estimatedPrepTime,omitempty"`
	EstimatedDeliveryTime int        `json:"estimatedDeliveryTime,omitempty"`
	// Instructions
	SpecialInstructions  string `json:"specialInstructions,omitempty"`
	DeliveryInstructions string `json:"deliveryInstructions,omitempty"`
	// Payment method
	PaymentMethod string `json:"paymentMethod,omitempty"`
	// OffersSelfDelivery and RiderDispatchAvailable are carried on the embedded
	// OrderResponse (the chef order LIST needs them too, to offer the same
	// carrier escape from a card) — see their doc there.
	//
	// Chef self-delivery distance gate (chef_delivery only). DistanceKm is the
	// chef→drop straight-line distance; MaxDistanceKm is the chef's configured
	// comfort radius. The vendor app shows a soft "beyond your range" warning
	// when DistanceKm > MaxDistanceKm > 0. Both 0/omitted for other fulfillment
	// modes (or when coords are missing — distance unknown).
	SelfDeliveryDistanceKm    float64 `json:"selfDeliveryDistanceKm,omitempty"`
	SelfDeliveryMaxDistanceKm float64 `json:"selfDeliveryMaxDistanceKm,omitempty"`
	// DeliveryFailureReported is true while the order has an OPEN delivery-failure
	// review (#393) — the chef reported "couldn't deliver" and an admin hasn't yet
	// confirmed fault. The order status stays picked_up (the admin decides the
	// money), but the vendor app uses this to close the order off for the chef:
	// no more Mark-delivered/Couldn't-deliver actions, a terminal "under review"
	// footer, and it drops out of the active list.
	DeliveryFailureReported bool `json:"deliveryFailureReported,omitempty"`
	// DisputeSignal is a neutral heads-up when this customer has an elevated dispute
	// history (#937): a band word and one action. Omitted for almost every order, and it
	// carries no numbers — the chef is told to photograph the handover, not who to
	// distrust. Only ever populated once risk enforcement is switched on.
	DisputeSignal *DisputeSignal `json:"disputeSignal,omitempty"`
	// CancellationRequested is set while the customer has asked to cancel and the
	// request is awaiting THIS chef's decision (#475). Nil at every other time.
	// The vendor app freezes the order on it: the stage-advance button greys out
	// and a red banner names the request, so a chef cannot keep cooking an order
	// the customer is trying to cancel. UpdateOrderStatus enforces the same rule
	// server-side — this field only lets the app say so before the tap.
	CancellationRequested *PendingCancellation `json:"cancellationRequested,omitempty"`
}

// PendingCancellation is the chef-facing view of a cancellation request awaiting
// their decision. Deliberately a SUBSET of CancellationRequest: the refund
// snapshot is not decided until the chef picks a tier, so exposing those zeroed
// paise fields here would show the chef a ₹0 refund that is not yet a fact.
type PendingCancellation struct {
	ID uuid.UUID `json:"id"`
	// Reason is the customer's own words, shown verbatim in the banner.
	Reason      string     `json:"reason,omitempty"`
	RequestedAt time.Time  `json:"requestedAt"`
	RespondBy   *time.Time `json:"respondBy,omitempty"`
}

// SnapshotRates is the rule this order was charged under, rebuilt from the
// frozen columns rather than the live tax_rates row — a rate the admin changes
// tomorrow must not restate an invoice issued today. Orders written before tax
// became per-component fall back to the single TaxRate, which is how they were
// charged.
func (o *Order) SnapshotRates() TaxRates {
	or := func(v float64) float64 {
		if v > 0 {
			return v
		}
		return o.TaxRate
	}
	return TaxRates{
		Name:               o.TaxName,
		Food:               or(o.TaxRateFood),
		FoodInclusive:      o.TaxInclusive,
		Service:            or(o.TaxRateService),
		ServiceInclusive:   o.TaxServiceInclusive,
		Delivery:           or(o.TaxRateDelivery),
		DeliveryByPlatform: o.TaxDeliveryByPlatform,
	}
}

// TaxSnapshot is the tax this order was charged, per supply.
func (o *Order) TaxSnapshot() TaxSnapshot {
	return TaxSnapshot{Total: o.Tax, Food: o.TaxFood, Service: o.TaxService, Delivery: o.TaxDelivery}
}

func (o *Order) ToResponse() OrderResponse {
	items := make([]OrderItemResponse, len(o.Items))
	for i, item := range o.Items {
		items[i] = OrderItemResponse{
			ID:              item.ID,
			MenuItemID:      item.MenuItemID,
			Name:            item.Name,
			Price:           item.Price,
			Quantity:        item.Quantity,
			Subtotal:        item.Subtotal,
			Notes:           item.Notes,
			Modifiers:       parseOrderItemModifiers(item.Modifiers),
			IsCancelled:     item.IsCancelled,
			CancelledReason: item.CancelledReason,
			CancelledAt:     item.CancelledAt,
			RefundAmount:    item.RefundAmount,
		}
		if b := item.ParsedBakery(); b != nil {
			items[i].Bakery = b
			items[i].BakerySummary = b.Summary()
		}
	}

	currency := o.Currency
	if currency == "" {
		currency = "INR"
	}

	// Chef identity — only when the relation was preloaded (Chef.ID set).
	// Prefer the profile image, fall back to the banner.
	var chef *OrderChefResponse
	if o.Chef.ID != uuid.Nil {
		image := o.Chef.ProfileImage
		if image == "" {
			image = o.Chef.BannerImage
		}
		chef = &OrderChefResponse{
			ID:                 o.Chef.ID,
			Name:               o.Chef.BusinessName,
			BusinessName:       o.Chef.BusinessName,
			OwnerName:          strings.TrimSpace(o.Chef.User.FirstName + " " + o.Chef.User.LastName),
			ImageURL:           image,
			FSSAILicenseNumber: o.Chef.FSSAILicenseNumber,
			GSTIN:              o.Chef.GSTIN,
			State:              o.Chef.State,
		}
	}

	// One breakdown for every surface (pricing.go). Reconciled to the total the
	// customer was actually charged, so the lines on a receipt always add up to
	// the figure underneath them.
	pricing := PresentOrderPricing(PricingInput{
		Subtotal:    o.Subtotal,
		DeliveryFee: o.DeliveryFee,
		PlatformFee: o.PlatformFee,
		Discount:    o.Discount,
		Tip:         o.Tip,
		Rates:       o.SnapshotRates(),
		Country:     o.DeliveryAddressCountry,
		IntraState:  IntraStateSupply(o.Chef.State, o.DeliveryAddressState),
	}, o.TaxSnapshot(), o.Total)

	return OrderResponse{
		ID:          o.ID,
		OrderNumber: o.OrderNumber,
		Status:      o.Status,
		FulfillmentType: func() FulfillmentType {
			if o.FulfillmentType == "" {
				return FulfillmentDelivery
			}
			return o.FulfillmentType
		}(),
		PaymentMethod:    o.PaymentMethod,
		PaymentStatus:    o.PaymentStatus,
		PaymentProvider:  o.PaymentProvider,
		Currency:         currency,
		Timezone:         o.Timezone,
		Subtotal:         pricing.Subtotal,
		DeliveryFee:      pricing.DeliveryFee,
		DeliveryFeeFinal: o.DeliveryFeeFinal,
		PlatformFee:      pricing.PlatformFee,
		Tax:              pricing.Tax,
		TaxRate:          o.TaxRate,
		TaxName:          o.TaxName,
		TaxLines:         pricing.TaxLines,
		TaxBreakdown:     pricing.TaxBreakdown,
		Rounding:         pricing.Rounding,
		Tip:              pricing.Tip,
		ChefTip:          o.ChefTip,
		DriverTip:        o.DriverTip,
		Discount:         pricing.Discount,
		Total:            pricing.Total,
		Items:            items,
		DeliveryAddress: AddressResponse{
			Line1:      o.DeliveryAddressLine1,
			Line2:      o.DeliveryAddressLine2,
			City:       o.DeliveryAddressCity,
			State:      o.DeliveryAddressState,
			PostalCode: o.DeliveryAddressPostalCode,
		},
		Chef:                   chef,
		ScheduledFor:           o.ScheduledFor,
		DeliverySlot:           o.DeliverySlot,
		RequestedFulfillmentAt: o.RequestedFulfillmentAt,
		ConfirmedFulfillmentAt: o.ConfirmedFulfillmentAt,
		FulfillmentTimeStatus:  o.FulfillmentTimeStatus,

		CreatedAt:           o.CreatedAt,
		PayoutHoldStatus:    o.PayoutHoldStatus,
		CustomerConfirmedAt: o.CustomerConfirmedAt,
		// Resolved here, on the wire, so every customer surface reads the same
		// sentence — and builds already in customers' hands stop showing the enum.
		CancelReason:    CustomerCancelReason(o.CancelReason),
		RefundAmount:    o.RefundAmount,
		RefundedAt:      o.RefundedAt,
		WalletRefunded:  o.WalletRefunded,
		LoyaltyRefunded: o.LoyaltyRefunded,
		WalletApplied:   o.WalletApplied,
		LoyaltyApplied:  o.LoyaltyApplied,
	}
}

// ToChefResponse builds the order response for the CHEF / vendor view. It starts
// from the customer DTO but redacts customer PII so a chef can never see the
// exact delivery address or contact the customer directly (an off-platform
// bypass risk): the street address is reduced to the delivery AREA (city/state),
// the phone is dropped, and only the customer's first name is kept (enough to
// label the packed order). The 3PL rider still receives the precise address +
// phone server-to-server — they, not the chef, perform the delivery.
//
// Food/special instructions are preserved (the chef needs them to cook
// correctly); navigation/delivery instructions are handled by the caller for
// the detail view, since they can leak building-level address detail.
//
// Requires the Customer relation to be preloaded for the first name; when it
// isn't, CustomerName is simply empty (omitempty), never the full name.
func (o *Order) ToChefResponse() OrderResponse {
	resp := o.ToResponse()
	// chef_delivery: the chef delivers themselves, so they need the customer's
	// FULL address + phone + name to reach the door. ToResponse already populated
	// the full address; keep it and add contact. (Intentional contact exposure
	// scoped to chef_delivery — masked calling, #321, can replace it later.)
	if o.FulfillmentType == FulfillmentChefDelivery {
		resp.CustomerName = strings.TrimSpace(o.Customer.FirstName + " " + o.Customer.LastName)
		resp.CustomerPhone = o.Customer.Phone
		return resp
	}
	// delivery + pickup: area only (city/state), first name, no phone (privacy).
	resp.DeliveryAddress = AddressResponse{
		City:  o.DeliveryAddressCity,
		State: o.DeliveryAddressState,
	}
	resp.CustomerName = o.Customer.FirstName
	resp.CustomerPhone = ""
	return resp
}

// BeforeSave mirrors the delivery address snapshot into its encrypted
// companions (#710 P1).
func (o *Order) BeforeSave(*gorm.DB) error {
	o.DeliveryAddressLine1Enc = encOf(o.DeliveryAddressLine1)
	o.DeliveryAddressLine2Enc = encOf(o.DeliveryAddressLine2)
	return nil
}

// StripeReceipt is only returned to the vendor in order detail.
type StripeReceipt struct {
	Status string   `json:"status"`
	Gross  float64  `json:"gross,omitempty"`
	Fee    *float64 `json:"fee,omitempty"`
	Net    *float64 `json:"net,omitempty"`
}
