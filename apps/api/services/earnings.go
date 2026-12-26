package services

// earnings.go — single source of truth for the chef earnings math.
//
// India-specific settlement rules (shared by the live /chef/earnings/breakdown
// endpoint, the weekly settlement statement generator, and the TDS Form 16A
// certificate). Keeping the math in one place prevents the three surfaces
// drifting — a rate change here propagates everywhere.
//
//   - Platform commission on item revenue (subtotal only).
//   - gross = itemRevenue + Tax + chefTip (+ the delivery fee when the chef
//     carried the leg). The food GST (Tax) is the chef's income and enters
//     gross; a 3PL/platform delivery fee is the DRIVER's money and is EXCLUDED
//     (#390).
//   - GST 18% on the commission: CGST 9% + SGST 9% (intra-state) or
//     IGST 18% (inter-state). This GST is the platform's downstream remittance
//     obligation on its own commission — NOT deducted from the chef's payout and
//     NOT part of the customer's captured order total.
//   - TDS 1% under Section 194-O on gross order value.
//   - netPayout = gross − platformCommission − tds.

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/homechef/api/models"
)

// Earnings rate constants. Exported so every surface references the same
// values; defined as consts so they can be lifted to env/DB config later
// without touching call sites.
const (
	// DefaultCommissionRate is the flat platform commission on the food subtotal
	// (ADR-0001 / #390); runtime-tunable via GetCommissionRate. Every chef is
	// charged this by default — there is no premium reduced-rate tier in the
	// payout math.
	DefaultCommissionRate = 0.06

	// RateCommission is the platform's share of each order's item revenue. It is
	// the flat DefaultCommissionRate — a single source value that keeps the
	// display references (statement/earnings labels) showing the current rate.
	RateCommission = DefaultCommissionRate

	// RateGST is the total GST rate applied to the commission amount.
	RateGST = 0.18

	// RateTDS is the TDS rate deducted from gross payout under Section 194-O.
	RateTDS = 0.01

	// EarningsCurrency is the reporting currency for India-domiciled chefs.
	EarningsCurrency = "INR"
)

// EarningsInput is the per-order data the math operates on.
type EarningsInput struct {
	DirectCharge bool
	Currency     string
	TaxInclusive bool
	OrderID      uuid.UUID
	OrderNumber  string
	CompletedAt  time.Time
	ItemRevenue  float64
	DeliveryFee  float64
	// ChefEarnsDeliveryFee makes DeliveryFee the chef's income rather than the
	// driver's. True for a leg the chef carried themselves, where the fee was
	// priced from the chef's OWN published rates (models.Order.ChefEarnsDeliveryFee).
	ChefEarnsDeliveryFee bool
	// Tax is the order's food GST. The chef receives it, so it enters the chef's
	// gross (and thus TDS base) — unlike DeliveryFee, which is the driver's (#390).
	Tax     float64
	ChefTip float64
	// DriverTip is the checkout-time tip for whoever carried the order. It is the
	// chef's only when ChefEarnsDeliveryFee — the chef drove it themselves — and
	// is otherwise the driver's, settled on their own leg (#1081).
	DriverTip     float64
	DeliveryState string
	// CommissionRate is the resolved flat commission rate for this order; 0/unset
	// uses DefaultCommissionRate. Callers resolve it from PlatformSettings via
	// GetCommissionRate and inject it here, keeping the math pure.
	CommissionRate float64
	// ChefFundedDiscount is the chef-funded promo discount the chef bears (#39).
	// It reduces the chef's food revenue before commission/gross/TDS. Zero for
	// platform-funded promos and ordinary orders, so existing callers are unaffected.
	ChefFundedDiscount float64
}

// OrderEarnings is the computed per-order breakdown.
type OrderEarnings struct {
	OrderID            uuid.UUID
	OrderNumber        string
	CompletedAt        time.Time
	ItemRevenue        float64
	DeliveryFee        float64
	Tip                float64
	Gross              float64
	PlatformCommission float64
	CGST               float64
	SGST               float64
	IGST               float64
	TDS                float64
	NetPayout          float64
}

// EarningsTotals accumulates per-order earnings into period totals.
type EarningsTotals struct {
	GrossRevenue       float64
	PlatformCommission float64
	CGST               float64
	SGST               float64
	IGST               float64
	TDS                float64
	NetPayout          float64
	OrdersCount        int
}

// ComputeOrderEarnings applies the settlement rules to a single order.
//
//	commission = RateCommission × itemRevenue
//	gross      = itemRevenue + Tax + chefTip + delivery fee the chef carried
//	intra-state (order.state == chef.state): CGST 9% + SGST 9% on commission
//	inter-state (order.state != chef.state): IGST 18% on commission
//	tds        = RateTDS × gross
//	netPayout  = gross − commission − tds   (GST is not deducted from chef)
//
// isIntraState decides which GST head the commission is billed under.
//
// An UNKNOWN delivery state counts as intra-state, not inter. The comparison
// used to be a bare string equality, so a blank delivery_address_state never
// matched the chef's and every such order was billed IGST — a Karnataka chef
// cooking for a Karnataka customer saw "GST (IGST) 18%" on their statement.
//
// The total is the same 18% either way, so no money moves; the HEAD is what is
// wrong, and the head is what gets reported. Intra is the right default for a
// hyper-local home-tiffin service, where the customer is near the kitchen by
// construction and inter-state is the rare exception, not the fallback.
func isIntraState(deliveryState, chefState string) bool {
	delivery := NormaliseState(deliveryState)
	if delivery == "" {
		return true
	}
	return delivery == NormaliseState(chefState)
}

func ComputeOrderEarnings(in EarningsInput, chefState string) OrderEarnings {
	// The flat commission rate is injected per order; 0/unset (or out of range)
	// falls back to DefaultCommissionRate, except in AUD.
	rate := ResolveCommissionRate(in.CommissionRate, DefaultCommissionRate, in.Currency)
	if in.DirectCharge {
		rate = 0
	}
	// A chef-funded promo (#39) comes out of the chef's food revenue before
	// commission/gross/TDS — the chef bears the discount they funded. Floored at 0.
	itemRevenue := in.ItemRevenue - in.ChefFundedDiscount
	if itemRevenue < 0 {
		itemRevenue = 0
	}
	// Commission is on FOOD revenue only. The platform takes no cut of a delivery
	// leg it neither carried nor priced.
	commission := Round2(rate * itemRevenue)
	// Gross is the chef's income: food revenue + food GST (Tax) + chef tip, plus
	// the delivery fee when the chef carried the leg. A 3PL/platform leg is the
	// driver's money and stays out (#390).
	// A driver tip follows the leg it thanks: the chef's when they drove it
	// themselves, the driver's otherwise (#1081). It enters gross exactly as the
	// chef tip does — the same money, from the same customer, to the same person
	// on a chef-delivered order — so the two cannot be taxed differently.
	chefDelivery := 0.0
	if in.ChefEarnsDeliveryFee {
		chefDelivery = in.DeliveryFee + in.DriverTip
	}
	// Checkout stores net supply amounts even when menu prices include GST.
	gross := Round2(itemRevenue + in.Tax + in.ChefTip + chefDelivery)

	// GST on the platform's commission. Split so CGST+SGST reconciles EXACTLY to the
	// full GST liability (#462): compute the full GST once, then put the odd paise (if
	// any) on SGST via the remainder. For odd-paise commission the two heads can differ
	// by 1 paise — standard GST rounding — rather than the halves drifting off the
	// total (the old cgst=sgst=Round2(GST/2*commission) could sum ±1 paise off).
	var cgst, sgst, igst float64
	fullGST := Round2(RateGST * commission)
	if isIntraState(in.DeliveryState, chefState) {
		cgst = Round2(fullGST / 2)
		sgst = Round2(fullGST - cgst)
	} else {
		igst = fullGST
	}

	tds := Round2(RateTDS * gross)
	if currency := strings.ToUpper(strings.TrimSpace(in.Currency)); currency == "AUD" || currency == "NZD" {
		cgst, sgst, igst, tds = 0, 0, 0, 0
	}
	netPayout := Round2(gross - commission - tds)

	return OrderEarnings{
		OrderID:     in.OrderID,
		OrderNumber: in.OrderNumber,
		CompletedAt: in.CompletedAt,
		ItemRevenue: Round2(itemRevenue),
		// The charged fee, whoever it belongs to; ChefEarnsDeliveryFee decides
		// whether it also entered gross (#390).
		DeliveryFee:        Round2(in.DeliveryFee),
		Tip:                Round2(in.ChefTip),
		Gross:              gross,
		PlatformCommission: commission,
		CGST:               cgst,
		SGST:               sgst,
		IGST:               igst,
		TDS:                tds,
		NetPayout:          netPayout,
	}
}

// Add folds a single order's earnings into the running totals. The caller
// invokes Round once after the loop so intermediate sums don't compound
// rounding error.
func (t *EarningsTotals) Add(e OrderEarnings) {
	t.GrossRevenue += e.Gross
	t.PlatformCommission += e.PlatformCommission
	t.CGST += e.CGST
	t.SGST += e.SGST
	t.IGST += e.IGST
	t.TDS += e.TDS
	t.NetPayout += e.NetPayout
	t.OrdersCount++
}

// ChefNetPayoutFor is the chef's actual Route/Transfer payout for an order: NET
// of platform commission and TDS (#390). It is the SINGLE SOURCE OF TRUTH
// shared by the Route split, the Stripe transfer, the FSSAI-withhold audit
// (handlers/payment.go), and the payout release governor (services.BuildReleaseInput,
// #741) — moved here from handlers/payment.go's private chefNetPayout so all
// four read the identical figure and can never drift. It equals
// ComputeOrderEarnings(order).NetPayout, the exact number on the settlement
// statement.
//
//	gross = Subtotal + Tax + ChefTip (less any chef-funded promo the chef bears),
//	        plus the delivery fee AND the driver tip when the chef drove the leg;
//	net   = gross − commission − TDS.
//
// The driver tip is the chef's only on a leg they carried (#1081). Before that
// it was booked solely to the delivery partner's account, which a chef-delivered
// order does not have — so the tip the customer paid reached nobody. It enters
// gross the same way the chef tip does: neither attracts commission, both sit in
// the TDS base, and the two must not diverge when they are the same person's
// money on the same order.
//
// The commission rate is read from the FROZEN order.CommissionRate (stamped at
// checkout), so a mid-flight admin rate change cannot make the statement disagree
// with a transfer already sent. A legacy 0 falls back to DefaultCommissionRate
// inside ComputeOrderEarnings. Delivery is the DRIVER's money and is excluded.
// Requires order.Chef preloaded (for the intra/inter-state GST state).
// ChefAttributableTax is the GST on the FOOD — the only tax that is the chef's
// income. The tax on the platform fee and on a platform-arranged delivery is the
// platform's own output tax and must never reach a chef statement.
//
// This function exists because order.Tax was passed here directly, and order.Tax
// is the whole order's tax. Every chef was therefore credited the GST charged on
// the delivery fee and the platform fee as well as their own — ₹30.78 on a single
// pending statement in the July test run (D-02). It gets worse, not better, once
// the platform fee is rated above the food: on a ₹500 order the chef would be
// handed ₹28.81 where ₹25.00 is theirs.
//
// Orders placed before tax was split per supply have no snapshot to read, and
// their statements may already be settled, so they keep the figure they were
// reconciled against rather than being restated years later.
func ChefAttributableTax(order *models.Order) float64 {
	return ChefTaxOf(order.Tax, order.TaxFood, order.TaxService)
}

// ChefTaxOf is ChefAttributableTax for the SQL projections the statement, FY
// statement, TDS certificate and payout paths scan into. Every one of them must
// use it, or the four figures that are documented to never drift will.
//
// taxFood or taxService being non-zero is what proves the per-supply snapshot
// exists; without it the row predates the split and keeps its settled figure.
func ChefTaxOf(orderTax, taxFood, taxService float64) float64 {
	if taxFood > 0 || taxService > 0 {
		return taxFood
	}
	return orderTax
}

// SettledChefEarnsDeliveryFee is the row-level form of
// models.Order.ChefEarnsDeliveryFee for an order that has already been
// delivered. By then a carrier is assigned, so only a leg the chef drove
// themselves qualifies — the pre-Mark-Ready projection no longer applies.
func SettledChefEarnsDeliveryFee(fulfillmentType string) bool {
	return fulfillmentType == string(models.FulfillmentChefDelivery)
}

func ChefNetPayoutFor(order *models.Order) float64 {
	if order.StripeDirectAccount != "" {
		return order.Total // before Stripe processing fees
	}
	return ComputeOrderEarnings(EarningsInput{
		Currency:             order.Currency,
		TaxInclusive:         order.TaxInclusive,
		ItemRevenue:          order.Subtotal,
		Tax:                  ChefAttributableTax(order),
		ChefTip:              order.ChefTip,
		DriverTip:            order.DriverTip,
		DeliveryFee:          order.EffectiveDeliveryFee(),
		ChefEarnsDeliveryFee: order.ChefEarnsDeliveryFee(),
		ChefFundedDiscount:   order.ChefFundedDiscount,
		DeliveryState:        order.DeliveryAddressState,
		CommissionRate:       order.CommissionRate,
	}, order.Chef.State).NetPayout
}

// Round normalises every accumulated total to 2dp.
func (t *EarningsTotals) Round() {
	t.GrossRevenue = Round2(t.GrossRevenue)
	t.PlatformCommission = Round2(t.PlatformCommission)
	t.CGST = Round2(t.CGST)
	t.SGST = Round2(t.SGST)
	t.IGST = Round2(t.IGST)
	t.TDS = Round2(t.TDS)
	t.NetPayout = Round2(t.NetPayout)
}

// Round2 rounds a float64 to 2 decimal places (half-up). Monetary values
// here are non-negative on the hot path; the negative branch is retained
// for correctness.
func Round2(v float64) float64 {
	const factor = 100.0
	if v >= 0 {
		return float64(int64(v*factor+0.5)) / factor
	}
	return -float64(int64(-v*factor+0.5)) / factor
}

// NormaliseState lowercases and strips whitespace from a state name so
// "Maharashtra" == "maharashtra" and " MAHARASHTRA " == "maharashtra".
func NormaliseState(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == ' ' || r == '\t' {
			continue
		}
		if r >= 'A' && r <= 'Z' {
			out = append(out, r+32)
		} else {
			out = append(out, r)
		}
	}
	return string(out)
}
