package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
)

// wsUpgrader upgrades HTTP connections to WebSocket.
//
// Browsers always send Origin on WS upgrade; mobile/native clients omit it.
// We accept the request when EITHER:
//   - Origin is empty (native client), OR
//   - Origin matches the API CORS allowlist (browser).
//
// Anything else is rejected to prevent cross-site WS hijacking.
var wsUpgrader = websocket.Upgrader{
	CheckOrigin:     allowedWSOrigin,
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

func allowedWSOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // native / curl / non-browser
	}
	host := r.Host
	// Same-origin (proxied via Cloudflare/Istio) is always fine.
	if strings.EqualFold(origin, "https://"+host) || strings.EqualFold(origin, "http://"+host) {
		return true
	}
	// Trusted production + dev origins. Keep in sync with routes.allowedOrigins().
	for _, allowed := range []string{
		"https://fe3dr.com",
		"https://www.fe3dr.com",
		"https://vendors.fe3dr.com",
		"https://admin.fe3dr.com",
		"https://auth.fe3dr.com",
		"https://delivery.fe3dr.com",
		"http://localhost:5173",
		"http://localhost:3000",
	} {
		if strings.EqualFold(origin, allowed) {
			return true
		}
	}
	return false
}

type OrderHandler struct{}

func NewOrderHandler() *OrderHandler {
	return &OrderHandler{}
}

// CreateOrderRequest represents the order creation payload
type CreateOrderRequest struct {
	QuotedTotal *float64 `json:"quotedTotal"`
	PayAtReader          bool                  `json:"payAtReader,omitempty"`
	CheckoutID           *uuid.UUID            `json:"checkoutId,omitempty"`
	ChefID               uuid.UUID             `json:"chefId" binding:"required"`
	Items                []CreateOrderItem     `json:"items" binding:"required,min=1"`
	DeliveryAddressID    *uuid.UUID            `json:"deliveryAddressId"`
	DeliveryAddress      *CreateAddressRequest `json:"deliveryAddress"`
	DeliveryInstructions string                `json:"deliveryInstructions"`
	SpecialInstructions  string                `json:"specialInstructions"`
	Tip                  float64               `json:"tip" binding:"gte=0"`
	PromoCode            string                `json:"promoCode"`
	PaymentMethodID      *uuid.UUID            `json:"paymentMethodId"`
	ScheduledFor         *time.Time            `json:"scheduledFor"`
	// Scheduled delivery slot (#51). When DeliverySlot is "lunch"/"dinner" and
	// the chef offers it, the server resolves the slot window → ScheduledFor and
	// reserves the chef's per-slot daily capacity. DeliveryDate is "YYYY-MM-DD"
	// IST (empty = today, bounded by the booking horizon).
	DeliverySlot string `json:"deliverySlot"`
	DeliveryDate string `json:"deliveryDate"`
	// RequestedFulfillmentAt is the home-tiffin customer's SUGGESTED time (#709):
	// when they'd like delivery to arrive, or when they'll come to collect (pickup).
	// Nil = "as soon as ready" (let the chef decide). The chef confirms/proposes at
	// accept; this is a request, not a guarantee.
	RequestedFulfillmentAt *time.Time `json:"requestedFulfillmentAt"`
	// FulfillmentType is "delivery" (default, 3PL), "pickup" (customer collects),
	// or "chef_delivery" (reserved for Phase 2). Empty defaults to delivery.
	FulfillmentType string `json:"fulfillmentType"`
	// SurgePin is the signed multiplier from the checkout quote, replayed here so
	// the order charges the conditions the customer saw. Optional: older app builds
	// omit it and are priced on current conditions instead.
	SurgePin string `json:"surgePin"`
}

type CreateOrderItem struct {
	MenuItemID uuid.UUID `json:"menuItemId" binding:"required"`
	Quantity   int       `json:"quantity" binding:"required,min=1"`
	Notes      string    `json:"notes"`
	// ModifierOptionIDs are the selected add-on options for this line (#232).
	// The server validates them against the item's groups, prices them, and
	// snapshots the selection onto the order line.
	ModifierOptionIDs []uuid.UUID `json:"modifierOptionIds"`
	// Bakery is the cake/bake configuration for this line (#1065) — size, shape,
	// flavour, egg/sugar choice, message. Required for an item that has a bakery
	// spec; ignored for an ordinary dish.
	Bakery *services.BakeryLineInput `json:"bakery"`
}

// validateAndPriceModifiers checks the selected option ids against a menu item's
// modifier groups — enforcing required/min/max per group and option availability —
// and returns the per-unit price delta + the snapshot to persist (#232). Pure
// (no DB) so it's unit-tested. Returns a customer-facing error for a bad selection.
func validateAndPriceModifiers(groups []models.ModifierGroup, selected []uuid.UUID) (float64, []models.OrderItemModifier, error) {
	sel := make(map[uuid.UUID]bool, len(selected))
	for _, id := range selected {
		sel[id] = true
	}

	var delta float64
	snapshot := []models.OrderItemModifier{}
	matched := map[uuid.UUID]bool{}

	for _, g := range groups {
		count := 0
		for _, o := range g.Options {
			if !sel[o.ID] {
				continue
			}
			if !o.IsAvailable {
				return 0, nil, fmt.Errorf("%s is no longer available", o.Name)
			}
			count++
			delta += o.PriceDelta
			snapshot = append(snapshot, models.OrderItemModifier{
				GroupName: g.Name, OptionName: o.Name, PriceDelta: o.PriceDelta,
			})
			matched[o.ID] = true
		}
		minSel := g.MinSelect
		if g.Required && minSel < 1 {
			minSel = 1
		}
		if count < minSel {
			return 0, nil, fmt.Errorf("please choose an option for %q", g.Name)
		}
		if g.MaxSelect > 0 && count > g.MaxSelect {
			return 0, nil, fmt.Errorf("too many options chosen for %q", g.Name)
		}
	}

	// Every selected id must belong to one of this item's groups.
	for _, id := range selected {
		if !matched[id] {
			return 0, nil, fmt.Errorf("invalid add-on selection")
		}
	}
	return delta, snapshot, nil
}

// resolveFulfillment maps the customer's requested mode (delivery vs pickup) to
// the actual fulfillment type. The CHEF controls who delivers, not the customer:
// a "delivery" order to a chef who self-delivers becomes a chef-delivered order
// (the chef drives it), otherwise it routes to 3PL. The customer never chooses
// chef_delivery directly.
func resolveFulfillment(req CreateOrderRequest, chef models.ChefProfile, thirdPartyEnabled bool) (models.FulfillmentType, error) {
	switch models.FulfillmentType(req.FulfillmentType) {
	case "", models.FulfillmentDelivery:
		// A delivery order is fulfillable only if SOMEONE can carry it: the chef
		// self-delivers, or a 3PL provider is enabled. With 3PL dark and a chef
		// who doesn't self-deliver, accepting it would silently dead-end at Mark
		// Ready (no provider, no rider) — so reject it up front instead.
		if !chef.OffersSelfDelivery && !thirdPartyEnabled {
			return "", fmt.Errorf("this kitchen isn't delivering right now — please choose pickup")
		}
		// The carrier (chef vs 3PL) is chosen by the chef at Mark Ready, not at
		// creation — so a delivery order is always created as plain delivery.
		return models.FulfillmentDelivery, nil
	case models.FulfillmentPickup:
		if !chef.OffersPickup {
			return "", fmt.Errorf("this kitchen does not offer pickup")
		}
		return models.FulfillmentPickup, nil
	case models.FulfillmentChefDelivery:
		// Customers no longer request this directly, but accept it defensively
		// from older clients when the chef does offer self-delivery.
		if !chef.OffersSelfDelivery {
			return "", fmt.Errorf("this kitchen does not offer chef delivery")
		}
		return models.FulfillmentChefDelivery, nil
	default:
		return "", fmt.Errorf("unsupported fulfillment option")
	}
}

// resolveReadyCarrier resolves the chef's per-order carrier choice made at Mark
// Ready. The customer chose delivery vs pickup; the chef chooses who carries a
// delivery order. Empty keeps the current type. Only delivery↔chef_delivery
// switches are allowed, only for a self-delivering chef, and never for pickup.
func resolveReadyCarrier(current models.FulfillmentType, requested string, chef models.ChefProfile, thirdPartyEnabled bool) (models.FulfillmentType, error) {
	if requested == "" {
		return current, nil
	}
	if current == models.FulfillmentPickup {
		return "", fmt.Errorf("pickup orders have no carrier choice")
	}
	switch models.FulfillmentType(requested) {
	case models.FulfillmentChefDelivery:
		if !chef.OffersSelfDelivery {
			return "", fmt.Errorf("this kitchen does not offer self-delivery")
		}
		return models.FulfillmentChefDelivery, nil
	case models.FulfillmentDelivery:
		// Handing to a rider is only valid when a 3PL provider is enabled;
		// otherwise there is no carrier to dispatch to.
		if !thirdPartyEnabled {
			return "", fmt.Errorf("no delivery partner is available right now")
		}
		return models.FulfillmentDelivery, nil
	default:
		return "", fmt.Errorf("unsupported carrier")
	}
}

type CreateAddressRequest struct {
	Line1      string `json:"line1" binding:"required"`
	Line2      string `json:"line2"`
	City       string `json:"city" binding:"required"`
	State      string `json:"state" binding:"required"`
	PostalCode string `json:"postalCode" binding:"required"`
	// ISO-3166 alpha-2. Optional on the wire — drives per-country tax
	// lookup, so the frontend should pass it when known. Falls back to
	// the saved address's country or India when absent.
	Country   string  `json:"country"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Dishes can be prepared together. Use the kitchen estimate only for a
// line without its own positive preparation time.
func orderPrepMinutes(longest, dish int, kitchen string) int {
	if dish <= 0 {
		dish = services.ParsePrepMinutes(kitchen)
	}
	return max(longest, dish)
}

// CreateOrder creates a new order
func (h *OrderHandler) CreateOrder(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var req CreateOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	claim, err := checkoutClaim(userID, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid checkout ID"})
		return
	}
	if claim.replay(c, false) {
		return
	}

	// Platform operating-hours gate — admins can set open/close times in
	// Settings → Platform, and IsPlatformOpen evaluates them against the
	// configured timezone. Unconfigured = always open (current behavior).
	if open, msg := services.IsPlatformOpen(); !open {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	// Verify chef exists and is active
	var chef models.ChefProfile
	if err := database.DB.Where("id = ? AND is_active = ?", req.ChefID, true).
		First(&chef).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chef not found or not available"})
		return
	}

	chefLoc := services.KitchenLocation(&chef)

	now := time.Now()
	capSettings := services.GetChefCapacitySettings(req.ChefID)
	// Scheduled delivery slot (#51): when the customer picks a lunch/dinner slot
	// the chef offers, resolve the slot window → ScheduledFor and remember the
	// per-slot daily capacity to reserve inside the order transaction below.
	var slotScheduledFor *time.Time
	var slotBookingDay time.Time
	slotToReserve, slotCap := "", 0
	if req.DeliverySlot != "" {
		sf, day, err := services.ResolveSlotSchedule(capSettings, req.DeliverySlot, req.DeliveryDate, now, chefLoc)
		if err != nil {
			switch {
			case errors.Is(err, services.ErrSlotClosed):
				c.JSON(http.StatusConflict, gin.H{"error": "That delivery slot has closed. Please pick another time."})
			case errors.Is(err, services.ErrSlotDateInvalid):
				c.JSON(http.StatusBadRequest, gin.H{"error": "Please choose a valid delivery date."})
			default: // ErrSlotNotOffered
				c.JSON(http.StatusBadRequest, gin.H{"error": "This chef doesn't offer that delivery slot."})
			}
			return
		}
		slotScheduledFor = &sf
		slotBookingDay = day
		if capLimit := services.SlotCapacity(capSettings, req.DeliverySlot); capLimit != nil {
			slotToReserve, slotCap = req.DeliverySlot, *capLimit
		}
	}

	reservedFor := slotScheduledFor
	if reservedFor == nil {
		reservedFor = req.ScheduledFor
	}
	if reservedFor == nil {
		reservedFor = req.RequestedFulfillmentAt
	}
	if (req.DeliverySlot == "" && (req.DeliveryDate != "" || capSettings.SlotsEnabled)) ||
		(req.ScheduledFor != nil && !req.ScheduledFor.Equal(*reservedFor)) ||
		(req.RequestedFulfillmentAt != nil && !req.RequestedFulfillmentAt.Equal(*reservedFor)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Please choose one available service time."})
		return
	}
	today := services.CapacityDay(now, chefLoc)
	capDay := today
	if reservedFor != nil {
		capDay = services.CapacityDay(*reservedFor, chefLoc)
		if !reservedFor.After(now) || capDay.After(today.AddDate(0, 0, services.BookingHorizonDays)) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Choose a future time within the booking window."})
			return
		}
		var schedules []models.ChefSchedule
		if err := database.DB.Where("chef_id = ?", req.ChefID).Find(&schedules).Error; err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Unable to check kitchen hours."})
			return
		}
		if !services.ChefOpenAt(schedules, *reservedFor, chefLoc) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "This kitchen is closed at that time. Please pick another slot."})
			return
		}
	} else if !chef.AcceptingOrders {
		c.JSON(http.StatusBadRequest, gin.H{"error": "This kitchen is closed right now. Pick a delivery time to reserve a slot."})
		return
	}

	if err := assertMayOrderFromChef(c, &chef); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	// FSSAI hard lockout (#32): an India chef whose food-safety (FSSAI) licence
	// has lapsed must not take new orders until a renewal is verified — this
	// protects customers from food prepared under an expired licence and the
	// platform from the legal/reputational fallout. Customer-facing copy stays
	// generic (the chef's compliance state is private).
	if services.IsChefFSSAIExpired(&chef) {
		middleware.RecordFSSAILockout("order_blocked")
		c.JSON(http.StatusBadRequest, gin.H{"error": "This kitchen is temporarily unavailable. Please choose another chef."})
		return
	}

	// Capacity cutoff (#48): a chef can auto-close ordering once their meal
	// cutoffs have passed (extends pause-receiving).
	// Today's cutoff says nothing about a slot reserved for a later day. (#969)
	if slotScheduledFor == nil && capDay.Equal(today) && services.IsPastDailyClose(capSettings, now, chefLoc) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "This kitchen has closed ordering for today."})
		return
	}

	// Resolve and validate the fulfillment mode. Pickup is only allowed when
	// the chef explicitly offers it; delivery is only allowed when someone can
	// carry it (chef self-delivers OR a 3PL provider is enabled); unknown modes
	// are rejected early.
	direct := services.KitchenDirect(&chef)
	fulfillment, err := resolveFulfillment(req, chef, !direct && services.ThirdPartyDeliveryEnabled())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if direct {
		useDirectPractice(database.DB.WithContext(c.Request.Context()), &chef)
		valid := services.DirectWebhookConfigured(chef.PayoutCountry, chef.Mode) && services.ValidStripeAccount(chef.StripeAccountID)
		if (chef.Mode == models.ChefModeLive && services.KitchenBound(chef.ID)) || services.IsKitchenRoute(chef.StripeAccountID) {
			valid = services.IsKitchenRoute(chef.StripeAccountID) && chef.Mode == models.ChefModeLive &&
				services.KitchenLiveEnabled(database.DB, chef.PayoutCountry, chef.ID, chef.StripeAccountID) && services.PaymentProviderActive(database.DB, chef.PayoutCountry, "stripe")
		}
		if !valid || !chef.StripeChargesEnabled || !chef.StripePayoutsEnabled {
			c.JSON(http.StatusConflict, gin.H{"error": "This kitchen is still setting up card payments"})
			return
		}
		if fulfillment != models.FulfillmentPickup {
			fulfillment = models.FulfillmentChefDelivery
		}
	}

	// Get menu items and calculate totals
	var subtotal float64
	orderItems := make([]models.OrderItem, len(req.Items))
	var prepMinutes int

	// Daily-capacity reservations to apply atomically inside the transaction (#48).
	type capReservation struct {
		itemID uuid.UUID
		name   string
		qty    int
		cap    int
	}
	var capReservations []capReservation

	// The longest advance notice any bakery line on this order needs (#1065).
	maxBakeryLeadHours := 0

	var menuRates menuPricing
	for i, item := range req.Items {
		var menuItem models.MenuItem
		// is_approved gate: an unapproved dish is never orderable, even via a direct
		// API call — matches its invisibility in GetChefMenu / SearchDishes.
		//
		// ChefOwnModeScope closes the same hole on the money path: menu_items is
		// mode-partitioned, so without it a customer could order a sandbox dish by
		// id — a real order, against a real address, for food that exists only to
		// debug with. The two read paths hid such dishes from the UI; this is what
		// stops a direct API call reaching one.
		if err := database.DB.Where("id = ? AND chef_id = ? AND is_available = ? AND is_approved = ?",
			item.MenuItemID, req.ChefID, true, true).
			Scopes(services.ChefOwnModeScope(req.ChefID)).First(&menuItem).Error; err != nil || !menuItem.OfferedOn(capDay) {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Menu item %s not found or unavailable", item.MenuItemID)})
			return
		}

		prepMinutes = orderPrepMinutes(prepMinutes, menuItem.PrepTime, chef.PrepTime)

		// Validate + price the selected add-on modifiers (#232). The per-unit
		// price includes the modifier deltas so Price × Quantity == Subtotal.
		var groups []models.ModifierGroup
		database.DB.Preload("Options").Where("menu_item_id = ?", item.MenuItemID).
			Order("sort_order").Find(&groups)
		menuItem.ModifierGroups = groups
		var spec models.BakerySpec
		if err := database.DB.Preload("Options", func(db *gorm.DB) *gorm.DB { return db.Order("kind, sort_order") }).
			Where("menu_item_id = ?", item.MenuItemID).First(&spec).Error; err == nil {
			menuItem.Bakery = &spec
		}
		bps, ok := menuRates.rate(c, &chef)
		if !ok {
			return
		}
		menuItem = customerMenuItem(&chef, bps, menuItem)
		modDelta, modSnapshot, merr := validateAndPriceModifiers(menuItem.ModifierGroups, item.ModifierOptionIDs)
		if merr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": merr.Error()})
			return
		}
		modJSON, _ := json.Marshal(modSnapshot)

		// A bakery product is configured before it can be priced (#1065): the
		// spec replaces the flat price with per-kg pricing and adds the shape /
		// flavour / egg deltas. The longest lead time on the order also gates
		// how soon it can be scheduled.
		basePrice := menuItem.Price
		var bakeryJSON *string
		if menuItem.Bakery != nil {
			in := services.BakeryLineInput{}
			if item.Bakery != nil {
				in = *item.Bakery
			}
			unit, snap, berr := services.PriceBakeryLine(*menuItem.Bakery, menuItem.Price, in)
			if berr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("%s: %s", menuItem.Name, berr.Error())})
				return
			}
			basePrice = unit
			b, _ := json.Marshal(snap)
			s := string(b)
			bakeryJSON = &s
			if spec.LeadTimeHours > maxBakeryLeadHours {
				maxBakeryLeadHours = spec.LeadTimeHours
			}
		}

		unitPrice := basePrice + modDelta
		if adjustedKitchen(&chef) {
			unitPrice = models.RoundAmount(unitPrice)
		}
		itemSubtotal := unitPrice * float64(item.Quantity)
		subtotal += itemSubtotal

		orderItems[i] = models.OrderItem{
			ModePartition: services.PartitionForChef(&chef),
			MenuItemID:    item.MenuItemID,
			Name:          menuItem.Name,
			Price:         unitPrice,
			Quantity:      item.Quantity,
			Subtotal:      itemSubtotal,
			Notes:         item.Notes,
			Modifiers:     string(modJSON),
			BakeryDetails: bakeryJSON,
		}

		if menuItem.DailyCapacity != nil && *menuItem.DailyCapacity > 0 {
			capReservations = append(capReservations, capReservation{
				itemID: item.MenuItemID, name: menuItem.Name, qty: item.Quantity, cap: *menuItem.DailyCapacity,
			})
		}
	}

	// A bake needing notice must be scheduled far enough ahead (#1065). Checked
	// against the resolved slot when the chef offers slots, else the customer's
	// requested time — a cake is never an "as soon as possible" order.
	if maxBakeryLeadHours > 0 {
		wanted := slotScheduledFor
		if wanted == nil {
			wanted = req.ScheduledFor
		}
		if err := services.ValidateBakeryLeadTime(time.Now(), wanted, maxBakeryLeadHours); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	// Check minimum order
	if subtotal < chef.MinimumOrder {
		c.JSON(http.StatusBadRequest, gin.H{
			// The marketplace prices in rupees everywhere else; a hardcoded "$"
			// here told the customer "Minimum order is $199.00".
			"error":        fmt.Sprintf("Minimum order is %s%.2f", getCurrencySymbol(services.EarningsCurrency), chef.MinimumOrder),
			"minimumOrder": chef.MinimumOrder,
		})
		return
	}

	// Calculate fees from the platform policy (Settings → Platform).
	// deliveryFee starts at the flat policy fee and is replaced below with a
	// live 3PL quote once the delivery address (and its coords) is resolved.
	policy := services.GetPlatformPolicy()
	deliveryFee := policy.BaseDeliveryFee
	deliveryFeeSource := models.DeliveryFeeSourcePlatform
	platformFee := subtotal * (services.CheckoutFeePercent(database.DB, &chef, policy.PlatformFeePercent) / 100.0)

	// Tax is resolved per customer country (and state/region when known)
	// from the tax_rates table rather than the single global TaxPercent.
	// GST for India, VAT for EU, HST for Ontario, etc. — all picked by
	// the delivery address the customer chose.
	tip := req.Tip
	discount := 0.0

	// Apply promo code discount
	var appliedPromo *models.PromoCode
	chefFundedDiscount := 0.0
	if req.PromoCode != "" {
		promoDiscount, promo, promoErr := validateAndCalculateDiscount(req.PromoCode, userID, chef.ID, subtotal)
		if promoErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": promoErr})
			return
		}
		discount = promoDiscount
		appliedPromo = promo
		// Chef-funded promos are billed to the chef at settlement (#39).
		chefFundedDiscount = services.ChefFundedPortion(promo, promoDiscount)
	}

	// Total is computed below, after tax is resolved from the delivery
	// address. Until then we only have the pre-tax pieces.

	// Get or create delivery address
	var deliveryAddr CreateAddressRequest
	if req.DeliveryAddressID != nil {
		var addr models.Address
		if err := database.DB.Where("id = ? AND user_id = ?", *req.DeliveryAddressID, userID).
			First(&addr).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Delivery address not found"})
			return
		}
		deliveryAddr = CreateAddressRequest{
			Line1:      addr.Line1,
			Line2:      addr.Line2,
			City:       addr.City,
			State:      addr.State,
			PostalCode: addr.PostalCode,
			Country:    addr.Country,
			Latitude:   addr.Latitude,
			Longitude:  addr.Longitude,
		}
	} else if req.DeliveryAddress != nil {
		deliveryAddr = *req.DeliveryAddress
	} else if fulfillment == models.FulfillmentPickup {
		deliveryAddr = CreateAddressRequest{Country: chef.PayoutCountry, State: chef.State}
	} else {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Delivery address required"})
		return
	}

	deliveryCountry, countryErr := services.OrderSupplyCountry(chef.PayoutCountry, deliveryAddr.Country, fulfillment)
	if countryErr != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": countryErr.Error(), "code": "address_market_mismatch"})
		return
	}

	// The delivery fee is computed by the ONE shared function the checkout quote
	// endpoint also calls, so the number the customer agreed to at checkout is the
	// number charged here — they cannot drift (services/delivery_fee.go). Pickup is
	// 0, chef_delivery is the self-delivery fee, delivery is a 3PL quote falling
	// back to the flat policy fee.
	//
	// The surge is the one the quote PINNED, not a fresh reading: conditions move
	// between the checkout screen and this call, and re-resolving them here would
	// bill a multiplier the customer never saw.
	chargeSurge := services.ResolveChargeSurge(c.Request.Context(), req.SurgePin, chef,
		deliveryAddr.Latitude, deliveryAddr.Longitude, deliveryCountry)
	// The source is frozen with the fee: a `delivery` order has no carrier until
	// Mark Ready, so only whose rates priced it says whether the fee is the
	// kitchen's to earn (services/chef_payout.go).
	deliveryQuote := services.QuoteOrderDelivery(chef, fulfillment, deliveryAddr.Latitude, deliveryAddr.Longitude, deliveryAddr.City, deliveryCountry, chargeSurge)
	deliveryFee, deliveryFeeSource = deliveryQuote.Fee, deliveryQuote.Source

	taxRule := services.ResolveTaxRate(deliveryCountry, deliveryAddr.State)
	// One pricing function for the whole platform (models/pricing.go). It rounds
	// every component to paise BEFORE summing, so the total charged is the exact
	// sum of the lines the customer is shown — this used to store raw products
	// like 240 × 4.99% = 11.976 and the receipt's lines then out-summed its own
	// total by a paise. Tip is excluded from the tax base (pass-through).
	// Which delivery rule applies is decided ONCE, here, and frozen on the order —
	// the chef only picks the carrier at Mark Ready, and a later switch must not
	// restate a tax invoice already issued (services/gst.go).
	deliveryByPlatform := services.DeliveryByPlatform(fulfillment, !direct && services.ThirdPartyDeliveryEnabled())
	rates := taxRule.ComponentRates(deliveryByPlatform)
	pricing := models.PriceMenuOrder(models.PricingInput{
		Subtotal:    subtotal,
		DeliveryFee: deliveryFee,
		PlatformFee: platformFee,
		Discount:    discount,
		Tip:         tip,
		Rates:       rates,
		Country:     deliveryCountry,
		IntraState:  services.IsIntraStateSupply(chef.State, deliveryAddr.State),
	})
	deliveryFee, platformFee = pricing.DeliveryFee, pricing.PlatformFee
	subtotal, discount, tip = pricing.Subtotal, pricing.Discount, pricing.Tip
	tax, total := pricing.Tax, pricing.Total
	if !matchesQuotedTotal(req.QuotedTotal, total) {
		c.JSON(http.StatusConflict, gin.H{"code": "price_changed", "error": "Prices have changed. Refresh checkout and review the new total."})
		return
	}
	// The chef is billed their share of the discount ACTUALLY applied, which
	// pricing caps at the charge — never of a promo larger than the order.
	if chefFundedDiscount > discount {
		chefFundedDiscount = discount
	}

	// If the admin has configured delivery zones, enforce coverage. When no
	// zones exist we skip — feature is opt-in so existing customers aren't
	// suddenly unable to order. Pickup orders skip this gate entirely since
	// there is no drop-off address to check.
	if fulfillment != models.FulfillmentPickup && services.HasActiveZones() {
		if deliveryAddr.Latitude == 0 && deliveryAddr.Longitude == 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Delivery address needs location coordinates. Please select your address from the map.",
			})
			return
		}
		if zone := services.FindZoneForAddress(deliveryAddr.Latitude, deliveryAddr.Longitude); zone == nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "We don't deliver to this address yet. Please pick a supported area.",
			})
			return
		}
	}

	// HARD delivery-range guardrail (#709): a self-delivery order MUST be within the
	// kitchen's serviceable radius (EffectiveDeliveryMaxKm = the chef's
	// SelfDeliveryMaxDistanceKm, else the platform default 10 km). No exceptions —
	// an order beyond it, OR one we can't range-check because the CUSTOMER gave no
	// coordinates, is REJECTED. This is the server-side backstop: a far customer can
	// never create a delivery order the chef can't fulfil, even if the app was
	// bypassed. Skipped only when a live 3PL covers the area (it delivers beyond the
	// chef's own reach). If the CHEF lacks coordinates we can't measure — allow it
	// (a chef-setup edge case; the chef confirms at accept), never punishing the
	// customer for it.
	if fulfillment != models.FulfillmentPickup && (direct || !services.ThirdPartyDeliveryEnabled()) {
		custHasCoords := deliveryAddr.Latitude != 0 || deliveryAddr.Longitude != 0
		if !custHasCoords {
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"error": "Pick your delivery address on the map so we can confirm it's within the kitchen's delivery range — or choose pickup.",
				"code":  "delivery_location_required",
			})
			return
		}
		reach := services.DeliveryReach(chef, deliveryAddr.Latitude, deliveryAddr.Longitude)
		if reach.Known && !reach.Deliverable {
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"error": fmt.Sprintf(
					"This address is %.1f km from the kitchen — beyond the %.0f km delivery range. Choose pickup, or an address closer to the kitchen.",
					reach.DistanceKm, reach.MaxRadiusKm),
				"code":        "outside_delivery_range",
				"distanceKm":  models.RoundAmount(reach.DistanceKm),
				"maxRadiusKm": reach.MaxRadiusKm,
			})
			return
		}
	}

	// Generate order number (kitchen-prefixed — `chef` is loaded above)
	orderNumber := generateOrderNumber(chef.BusinessName)

	// Inherit the chef's current gateway so VerifyPayment / refund later
	// read the same provider this order was created against. An unstamped chef
	// normalizes to the one live INR gateway — a row minted on the retired one is
	// money nothing can capture (#1132).
	orderProvider := models.NormalizeProvider(chef.PaymentProvider)

	// Order currency derives from the chef's settlement country so Stripe
	// charges and chef payouts settle in a consistent currency. Defaults
	// to INR for legacy chefs with empty PayoutCountry.
	orderCurrency := strings.ToUpper(services.CurrencyForCountry(chef.PayoutCountry))

	// Create order
	order := models.Order{
		// Snapshot the kitchen's mode onto the order. From here on every gateway
		// operation for this order reads order.Mode — never the chef's current
		// mode, which an admin may flip at any time.
		ModePartition:     services.PartitionForChef(&chef),
		OrderNumber:       orderNumber,
		CustomerID:        userID,
		ChefID:            chef.ID,
		PaymentProvider:   orderProvider,
		Currency:          orderCurrency,
		CommissionRate:    services.CommissionRateForCurrency(database.DB, orderCurrency),
		Timezone:          chefLoc.String(),
		Status:            models.OrderStatusPending,
		PaymentStatus:     models.PaymentPending,
		Subtotal:          subtotal,
		DeliveryFee:       deliveryFee,
		DeliveryFeeSource: deliveryFeeSource,
		PlatformFee:       platformFee,
		Tax:               tax,
		TaxRate:           taxRule.Rate,
		TaxName:           taxRule.TaxName,
		TaxInclusive:      false,
		// Freeze the rule per supply, so a rate the admin edits tomorrow cannot
		// restate this invoice or misprice its refund.
		TaxFood:               pricing.TaxFood,
		TaxService:            pricing.TaxService,
		TaxDelivery:           pricing.TaxDelivery,
		TaxRateFood:           rates.Food,
		TaxRateService:        rates.Service,
		TaxRateDelivery:       rates.Delivery,
		TaxServiceInclusive:   rates.ServiceInclusive,
		TaxDeliveryByPlatform: rates.DeliveryByPlatform,
		Tip:                   tip,
		// #964: route the tip to the chef. `Tip` is the LEGACY total column
		// (models/order.go) and nothing in the payout stack reads it — earnings,
		// the weekly statement, the FY statement, the statement PDF, the TDS
		// certificate and the payout queue all read `chef_tip`, which nothing ever
		// wrote. Every tip was therefore charged to the customer, carried in
		// order.total, and paid to nobody.
		//
		// 100% goes to the chef because that is exactly what the checkout screen
		// promises the customer ("100% of your tip goes to the home chef" —
		// apps/mobile-customer/app/checkout.tsx). DriverTip stays 0: the client
		// sends a single `tip` and offers no rider split at checkout. If a split is
		// ever introduced, take it from the request rather than re-dividing here.
		ChefTip:                   tip,
		ChefTipAt:                 tipWrittenAt(tip),
		Discount:                  discount,
		ChefFundedDiscount:        chefFundedDiscount,
		Total:                     total,
		PromoCode:                 req.PromoCode,
		DeliveryAddressLine1:      deliveryAddr.Line1,
		DeliveryAddressLine2:      deliveryAddr.Line2,
		DeliveryAddressCity:       deliveryAddr.City,
		DeliveryAddressState:      deliveryAddr.State,
		DeliveryAddressPostalCode: deliveryAddr.PostalCode,
		DeliveryAddressCountry:    deliveryCountry,
		DeliveryLatitude:          deliveryAddr.Latitude,
		DeliveryLongitude:         deliveryAddr.Longitude,
		DeliveryInstructions:      req.DeliveryInstructions,
		SpecialInstructions:       req.SpecialInstructions,
		ScheduledFor:              req.ScheduledFor,
		DeliverySlot:              req.DeliverySlot,
		FulfillmentType:           fulfillment,
		EstimatedPrepTime:         prepMinutes,
	}
	if req.PayAtReader {
		if direct || fulfillment != models.FulfillmentPickup || orderCurrency != "AUD" || services.StripeReaderFor(database.DB, &chef) == "" {
			c.JSON(http.StatusConflict, gin.H{"error": "Reader unavailable for this pickup"})
			return
		}
		order.PaymentMethod = services.StripeReaderMethod
		order.PaymentProvider = models.PaymentProviderStripe
	}
	// A resolved slot window is authoritative over any client-sent ScheduledFor.
	if slotScheduledFor != nil {
		order.ScheduledFor = slotScheduledFor
	}
	order.ReservedCapacityDay = &capDay
	if direct {
		if discount > chefFundedDiscount {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Platform promotions are unavailable for direct payments"})
			return
		}
		order.PaymentProvider = models.PaymentProviderStripe
		order.StripeDirectAccount = chef.StripeAccountID
		order.CommissionRate = 0
	}
	if req.RequestedFulfillmentAt != nil && slotScheduledFor == nil {
		t := req.RequestedFulfillmentAt.UTC()
		order.RequestedFulfillmentAt = &t
		order.FulfillmentTimeStatus = "requested"
	}

	// Verify the account before reserving scarce kitchen capacity.
	if direct && !services.DirectMerchantReady(&chef) {
		c.JSON(http.StatusConflict, gin.H{"error": "This kitchen cannot accept direct payments yet"})
		return
	}

	// Start transaction
	tx := database.DB.WithContext(c.Request.Context()).Begin()
	if tx.Error != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Checkout unavailable"})
		return
	}
	if claim.key != "" {
		order.ID = uuid.New()
		won, err := claim.reserve(tx, order.ID)
		if err != nil || !won {
			tx.Rollback()
			claim.replay(c, true)
			return
		}
	}

	if err := tx.Create(&order).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create order"})
		return
	}

	// Add order items
	for i := range orderItems {
		orderItems[i].OrderID = order.ID
	}

	if err := tx.Create(&orderItems).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create order items"})
		return
	}

	// Atomically reserve daily capacity for capped dishes (#48) — oversell-safe.
	for _, cr := range capReservations {
		if err := services.ReserveCapacity(tx, req.ChefID, cr.itemID, cr.qty, cr.cap, capDay); err != nil {
			tx.Rollback()
			if errors.Is(err, services.ErrSoldOut) {
				c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("%s is sold out for that date", cr.name)})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reserve capacity"})
			return
		}
	}

	// Reserve the scheduled delivery slot's per-day capacity (#51) — one booking
	// per order, keyed to its delivery day. Oversell-safe.
	if slotToReserve != "" {
		if err := services.ReserveSlot(tx, req.ChefID, slotToReserve, 1, slotCap, slotBookingDay); err != nil {
			tx.Rollback()
			if errors.Is(err, services.ErrSlotFull) {
				c.JSON(http.StatusConflict, gin.H{"error": "That delivery slot just filled up. Please pick another time."})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reserve delivery slot"})
			return
		}
	}

	// Record promo code usage. Claim a redemption slot ATOMICALLY first: the
	// conditional WHERE re-checks the global usage limit and the budget cap inside
	// the UPDATE, so concurrent checkouts can't push usage_count past usage_limit
	// or budget_spent past budget_cap (#39). If the slot is gone (claimed by a
	// racing order between validation and now), roll back so we never charge full
	// price silently — the customer re-validates.
	if appliedPromo != nil {
		claimed, claimErr := services.ClaimPromoRedemption(tx, appliedPromo.ID, discount)
		if claimErr != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to apply promo code"})
			return
		}
		if !claimed {
			tx.Rollback()
			c.JSON(http.StatusConflict, gin.H{"error": "This promo code is no longer available"})
			return
		}
		// Per-user cap, race-safe: the claim above locked the promo row, so this
		// count sees all committed prior redemptions and two concurrent same-user
		// orders can't both slip past a "N per user" limit (#39). Roll back the
		// claim's increments if the user is already at their limit.
		if appliedPromo.PerUserLimit > 0 &&
			services.UserPromoRedemptions(tx, appliedPromo.ID, userID) >= int64(appliedPromo.PerUserLimit) {
			tx.Rollback()
			c.JSON(http.StatusConflict, gin.H{"error": "You have already used this promo code the maximum number of times"})
			return
		}
		usage := models.PromoCodeUsage{
			PromoCodeID: appliedPromo.ID,
			UserID:      userID,
			OrderID:     &order.ID,
			Discount:    discount,
		}
		if err := tx.Create(&usage).Error; err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record promo usage"})
			return
		}
	}

	// Clear user's cart for this chef
	tx.Where("user_id = ? AND chef_id = ?", userID, chef.ID).Delete(&models.Cart{})

	// Stage order events in the SAME transaction (transactional outbox) so they
	// can never be lost between commit and publish (#131). The relay publishes
	// them to JetStream with PubAck after commit.
	orderEvent := services.OrderEvent{
		OrderID:     order.ID,
		OrderNumber: order.OrderNumber,
		CustomerID:  order.CustomerID,
		ChefID:      order.ChefID,
		Status:      string(order.Status),
		Total:       order.Total,
		Currency:    order.Currency,
	}
	if err := services.EnqueueOrderEvent(tx, services.SubjectOrderCreated, orderEvent); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record order event"})
		return
	}
	// NOTE: the actionable chef "new order" push (SubjectChefNewOrder) is NOT
	// enqueued here. Orders are created BEFORE payment, so notifying the chef at
	// creation pushed unpaid/abandoned orders to the kitchen. It now fires at
	// payment confirmation instead — see notifyChefNewOrderTx wired into each
	// paid-transition path in handlers/payment.go.

	if err := tx.Commit().Error; err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Order not confirmed. Check your orders before retrying."})
		return
	}

	// Load the created order with items
	database.DB.Preload("Items").First(&order, order.ID)

	// Record metrics (events now flow durably via the outbox relay)
	middleware.RecordOrder(string(order.Status), order.Total)

	c.JSON(http.StatusCreated, orderPhotos(c, order.ToResponse(), order))
}

// GetOrders returns the user's orders
func (h *OrderHandler) GetOrders(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	status := c.Query("status")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	offset := (page - 1) * limit

	// Customers see live orders, plus test orders they placed themselves while on
	// the viewer allowlist. Cloned rows are excluded unconditionally: a clone
	// replicates a REAL customer's order into the sandbox for debugging, and that
	// customer never placed it there.
	query := database.DB.Where("customer_id = ?", userID).
		Scopes(services.CustomerVisibleModes(viewerEmail(c)))
	// The order-list tabs send GROUP keys ("active"/"cancelled"), not literal
	// statuses — there is no order row whose status == "active". Expand the
	// groups here; an exact status still filters precisely (back-compat).
	switch status {
	case "", "all":
		// no status filter — every order
	case "active":
		query = query.Where("status IN ?", []string{
			string(models.OrderStatusPending),
			string(models.OrderStatusAccepted),
			string(models.OrderStatusPreparing),
			string(models.OrderStatusReady),
			string(models.OrderStatusPickedUp),
			string(models.OrderStatusDelivering),
		})
	case "delivered":
		query = query.Where("status = ?", string(models.OrderStatusDelivered))
	case "cancelled":
		// Cancelled, chef-rejected, and refunded all read as "didn't complete".
		query = query.Where("status IN ?", []string{
			string(models.OrderStatusCancelled),
			string(models.OrderStatusRejected),
			string(models.OrderStatusRefunded),
		})
	default:
		// A literal status, or several comma separated — the web Orders page
		// joins its filter chips with "," and an = comparison against that
		// whole string matches no row, silently emptying the list.
		if vals := splitCSVParam(status); len(vals) > 0 {
			query = query.Where("status IN ?", vals)
		}
	}

	// Date window. `since_days` is a rolling window; `from`/`to` are inclusive
	// calendar dates (YYYY-MM-DD) for "what did I order on the 12th".
	//
	// These are what the support assistant's list_recent_orders tool has always
	// sent — it advertises "orders in the last N days" and passed since_days,
	// which this handler silently ignored, so Otto described a 14-day window
	// while listing every order the customer had ever placed.
	if d, err := strconv.Atoi(c.Query("since_days")); err == nil && d > 0 {
		query = query.Where("created_at >= ?", time.Now().AddDate(0, 0, -d))
	}
	if from, err := time.Parse("2006-01-02", c.Query("from")); err == nil {
		query = query.Where("created_at >= ?", from)
	}
	if to, err := time.Parse("2006-01-02", c.Query("to")); err == nil {
		// Inclusive of the whole end day — a customer asking about "the 12th"
		// means all of it, not up to midnight at its start.
		query = query.Where("created_at < ?", to.AddDate(0, 0, 1))
	}

	var total int64
	query.Model(&models.Order{}).Count(&total)

	var orders []models.Order
	if err := query.Preload("Items").Preload("Chef").
		Order("created_at DESC").
		Offset(offset).Limit(limit).
		Find(&orders).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch orders"})
		return
	}

	responses := make([]models.OrderResponse, len(orders))
	for i, order := range orders {
		responses[i] = orderPhotos(c, order.ToResponse(), order)
	}

	c.JSON(http.StatusOK, gin.H{
		"data": responses,
		"pagination": gin.H{
			"page":       page,
			"limit":      limit,
			"total":      total,
			"totalPages": (total + int64(limit) - 1) / int64(limit),
			"hasNext":    int64(offset+limit) < total,
			"hasPrev":    page > 1,
		},
	})
}

// GetOrder returns a single order
func (h *OrderHandler) GetOrder(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	orderID := c.Param("id")

	var order models.Order
	// Preload Chef.User so the receipt can print the proprietor (owner) name
	// alongside the business name + FSSAI/GSTIN (official document, #receipt).
	// Delivery.DeliveryPartner is preloaded for the tip-eligibility check below —
	// the rider leg needs the partner's linked account, and an unloaded
	// association would read as "no rider to tip".
	if err := database.DB.Preload("Items").Preload("Chef").Preload("Chef.User").
		Preload("Delivery").Preload("Delivery.DeliveryPartner").
		Where("id = ? AND customer_id = ?", orderID, userID).
		Scopes(services.CustomerVisibleModes(viewerEmail(c))).
		First(&order).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}

	resp := orderPhotos(c, order.ToResponse(), order)
	// Tell the customer app where this order came from. Without it the app cannot
	// distinguish a meal-plan day from an à-la-carte order, so it offered a generic
	// "Request cancellation" on orders the cancellation endpoint always refuses with
	// 422 (a meal-plan day is refund-managed by the meal-plan flow — see
	// handlers/cancellation.go). The vendor feed already derives this the same way
	// (chefs.go ClassifyOrderSources); this exposes it on the customer detail so the
	// app can route to the right flow instead of offering a dead end.
	if sources := services.ClassifyOrderSources(database.DB, []uuid.UUID{order.ID}); len(sources) > 0 {
		resp.Source = sources[order.ID]
	}
	// Whether a tip can actually reach anyone on this order (#1029). The app used
	// to offer "Tip chef" on every delivered order and only discovered at submit
	// that the chef had no active payout account — the customer picked an amount,
	// committed, and got a 409. Same predicate the tip handler enforces, so the
	// entry point and the endpoint cannot disagree.
	tipElig := services.TipEligibilityFor(&order)
	resp.TipEligibility = &tipElig
	c.JSON(http.StatusOK, resp)
}

// CancelOrder cancels an order
func (h *OrderHandler) CancelOrder(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	orderID := c.Param("id")

	var order models.Order
	if err := database.DB.Preload("Items").Where("id = ? AND customer_id = ?", orderID, userID).
		First(&order).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}

	// Check if order can be cancelled
	if order.Status != models.OrderStatusPending && order.Status != models.OrderStatusAccepted {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Order cannot be cancelled at this stage"})
		return
	}

	var req struct {
		Reason string `json:"reason"`
	}
	c.ShouldBindJSON(&req)

	if order.StripePaymentIntentID != "" && (order.PaymentStatus == models.PaymentPending || order.PaymentStatus == models.PaymentFailed) {
		if err := services.RetireUnpaidStripeIntent(c.Request.Context(), &order); err != nil {
			c.JSON(http.StatusConflict, gin.H{"error": "Payment status is unresolved. Check your order before cancelling."})
			return
		}
	}
	priorStatus := order.Status
	now := time.Now()
	order.Status = models.OrderStatusCancelled
	order.CancelledAt = &now
	order.CancelReason = req.Reason

	// Persist the cancellation and stage the event atomically (transactional
	// outbox): the order.cancelled event is delivered durably by the relay (#131).
	// Targeted Updates (not a full-row Save(&order)) so the persist writes only the
	// cancel columns and can never clobber the payout-hold columns (#460 race 1).
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Order{}).
			Where("id = ? AND status = ? AND payment_status = ?", order.ID, priorStatus, order.PaymentStatus).
			Where("COALESCE(stripe_payment_intent_id, '') = ?", order.StripePaymentIntentID).
			Updates(map[string]any{
				"status":        order.Status,
				"cancelled_at":  order.CancelledAt,
				"cancel_reason": order.CancelReason,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("order changed while cancelling")
		}
		// Release the reserved daily capacity back to the chef (#48), keyed to the
		// order's original IST day so a next-day cancel doesn't touch today's count.
		capDay := services.ReservedDay(&order)
		for _, it := range order.Items {
			if err := services.ReleaseCapacity(tx, it.MenuItemID, it.Quantity, capDay); err != nil {
				return err
			}
		}
		// Release the scheduled delivery-slot booking (#51), keyed to the order's
		// scheduled delivery day (not CreatedAt — the slot may be for a future day).
		if order.DeliverySlot != "" && order.ScheduledFor != nil {
			if err := services.ReleaseSlot(tx, order.ChefID, order.DeliverySlot, 1, services.CapacityDay(*order.ScheduledFor, services.OrderLocation(&order))); err != nil {
				return err
			}
		}
		return services.EnqueueOrderEvent(tx, services.SubjectOrderCancelled, services.OrderEvent{
			OrderID:     order.ID,
			OrderNumber: order.OrderNumber,
			CustomerID:  order.CustomerID,
			ChefID:      order.ChefID,
			Status:      string(order.Status),
			Total:       order.Total,
			Currency:    order.Currency,
		})
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to cancel order"})
		return
	}

	// #392: refund a PAID order on cancellation. This legacy direct-cancel path
	// previously refunded ₹0 (the customer app uses the /cancel-request arbitration
	// flow, but this route is still live). RefundOrderForCancellation no-ops an unpaid
	// pending order and shares the refund claim, so it never double-refunds against a
	// concurrent /cancel-request. Best-effort — never fail the cancel on a refund error.
	if rErr := services.RefundOrderForCancellation(&order, "customer", "customer cancellation"); rErr != nil {
		log.Printf("cancel-refund: customer cancel of order %s failed: %v", order.ID, rErr)
		services.CaptureBackgroundError(rErr)
	}

	// Cancel any booked 3PL delivery (no-op if none exists yet). Off the
	// response path; failure must not fail the order cancellation.
	//
	// The handle is captured HERE, on the request goroutine, and passed in — the
	// detached goroutine below outlives this request, so reading database.DB
	// inside it would read whatever the global is by then.
	db := database.DB
	go func() {
		if err := services.CancelOrderDelivery(db, order.ID, req.Reason); err != nil {
			log.Printf("Failed to cancel 3PL delivery for order %s: %v", order.ID, err)
			services.CaptureBackgroundError(err)
		}
	}()

	c.JSON(http.StatusOK, orderPhotos(c, order.ToResponse(), order))
}

// chefTrackCoords returns the chef coordinates to show the customer for an order.
// Pickup reveals the EXACT kitchen (the customer is collecting); every other mode
// returns an approximate (fuzzed) point so the address stays private.
func chefTrackCoords(order models.Order) (lat, lng float64, exact bool) {
	if order.FulfillmentType == models.FulfillmentPickup {
		return order.Chef.Latitude, order.Chef.Longitude, true
	}
	flat, flng := services.FuzzCoordinate(order.Chef.Latitude, order.Chef.Longitude, order.Chef.ID.String())
	return flat, flng, false
}

// TrackOrder returns real-time tracking info for an order
func (h *OrderHandler) TrackOrder(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	orderID := c.Param("id")

	var order models.Order
	if err := database.DB.Preload("Delivery").Preload("Delivery.DeliveryPartner").Preload("Chef").
		Where("id = ? AND customer_id = ?", orderID, userID).
		First(&order).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}

	chefLat, chefLng, chefExact := chefTrackCoords(order)

	fulfillment := order.FulfillmentType
	if fulfillment == "" {
		fulfillment = models.FulfillmentDelivery
	}

	response := gin.H{
		"orderId":         order.ID,
		"orderNumber":     order.OrderNumber,
		"status":          order.Status,
		"fulfillmentType": fulfillment,
		// Food-ready photo (the prepared dish) for the tracking screen.
		"readyPhotoUrl": orderPhoto(c, order, "ready", order.ReadyPhotoURL),
		"chef": func() gin.H {
			m := gin.H{
				"name":      order.Chef.BusinessName,
				"latitude":  chefLat,
				"longitude": chefLng,
			}
			if chefExact {
				// Pickup: the customer needs the real address to collect.
				var parts []string
				for _, p := range []string{
					order.Chef.AddressLine1,
					order.Chef.AddressLine2,
					order.Chef.City,
					order.Chef.State,
					order.Chef.PostalCode,
				} {
					if p != "" {
						parts = append(parts, p)
					}
				}
				m["address"] = strings.Join(parts, ", ")
			}
			return m
		}(),
		"estimatedPrepTime":     order.EstimatedPrepTime,
		"estimatedDeliveryTime": order.EstimatedDeliveryTime,
		"createdAt":             order.CreatedAt,
		"acceptedAt":            order.AcceptedAt,
		"preparedAt":            order.PreparedAt,
		"pickedUpAt":            order.PickedUpAt,
		"deliveredAt":           order.DeliveredAt,
	}

	if order.Delivery != nil {
		response["delivery"] = order.Delivery.ToResponse()
	} else {
		// No 3PL delivery record yet (pre-dispatch). Still surface the dropoff
		// coords from the order so the map can show chef + destination before a
		// driver is assigned (otherwise the client falls back to a country-wide view).
		response["delivery"] = gin.H{
			"dropoffLatitude":  order.DeliveryLatitude,
			"dropoffLongitude": order.DeliveryLongitude,
		}
	}

	c.JSON(http.StatusOK, response)
}

// GetOrderInvoice returns the invoice for an order, generating it on the fly if needed
// orderHasReceipt reports whether money was captured for the order, so a
// receipt/invoice is meaningful. Completed = paid; refunded = paid then refunded
// (still a real payment record). A pending/failed order has nothing to receipt.
func orderHasReceipt(order models.Order) bool {
	return order.PaymentStatus == models.PaymentCompleted || order.PaymentStatus == models.PaymentRefunded
}

func (h *OrderHandler) GetOrderInvoice(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	orderID := c.Param("id")

	orderUUID, err := uuid.Parse(orderID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	// Verify the order belongs to this user
	var order models.Order
	if err := database.DB.Where("id = ? AND customer_id = ?", orderUUID, userID).
		First(&order).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}

	invoice, err := services.GetOrderInvoiceByOrderID(orderUUID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, invoice.ToResponse())
}

// GetOrderInvoicePDF streams the PDF tax invoice for a delivered order.
// Customer-scoped (only the buyer can pull their own invoice).
// GET /api/v1/orders/:id/invoice.pdf
func (h *OrderHandler) GetOrderInvoicePDF(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	orderID := c.Param("id")

	orderUUID, err := uuid.Parse(orderID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	var order models.Order
	if err := database.DB.Where("id = ? AND customer_id = ?", orderUUID, userID).
		First(&order).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}
	// Available for any order the customer actually PAID for — a delivered order
	// gets a tax invoice, a paid-then-cancelled/refunded order gets a payment
	// receipt (services.GenerateOrderInvoicePDF picks the right one). The old gate
	// was delivered-only, so a customer could never pull a receipt for an order
	// they paid for and had cancelled — exactly the case reported.
	if !orderHasReceipt(order) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A receipt is available once payment is completed"})
		return
	}

	pdfBytes, filename, err := services.GenerateOrderInvoicePDF(orderUUID)
	if err != nil {
		services.CaptureSentryError(c, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate invoice"})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}

// TrackOrderWS upgrades the HTTP connection to WebSocket and streams real-time driver location
// updates from NATS delivery.location.{deliveryID} to the connected client.
// Security: verifies the authenticated customer owns the order before upgrading (T-04-03).
func (h *OrderHandler) TrackOrderWS(c *gin.Context) {
	orderID := c.Param("id")
	deliveryID, fulfillment, ok := resolveTrackedDeliveryID(c)
	if !ok {
		return
	}

	// Upgrade HTTP → WebSocket.
	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("WebSocket upgrade failed for order %s: %v", orderID, err)
		return // Upgrader writes the error response automatically.
	}
	defer conn.Close()

	// Buffered write channel — only one goroutine calls conn.WriteMessage (gorilla is not concurrent-write-safe).
	// T-04-05: non-blocking send drops messages when full rather than blocking.
	writeCh := make(chan []byte, 32)
	defer close(writeCh)

	// Write pump — serialises all WebSocket writes.
	go func() {
		for msg := range writeCh {
			if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				log.Printf("WS write error for order %s: %v", orderID, err)
				return
			}
		}
	}()

	// Subscribe to core NATS (not JetStream) for live location fan-out.
	stop, err := subscribeTracking(orderID, deliveryID, trackingAwaitsDriver(fulfillment), func(data []byte) {
		select {
		case writeCh <- data:
		default:
			// Channel full — drop this message rather than block the NATS dispatcher.
		}
	})
	if err != nil {
		log.Printf("NATS subscribe failed for order %s: %v", orderID, err)
		conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(1011, "Internal error"))
		return
	}
	defer stop()

	// Read pump — blocks until client disconnects or sends a close frame.
	// T-04-05: SetReadLimit caps inbound frame size at 512 bytes.
	conn.SetReadLimit(512)
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
}

// generateOrderNumber builds a customer-facing order number, prefixed with the
// kitchen it belongs to: "AMMA-KA-KITCHEN-HC26072808359105". Pass the chef's
// business name; an empty one falls back to the bare HC… form.
func generateOrderNumber(businessName string) string {
	timestamp := time.Now().Format("0601021504")
	random := rand.Intn(9999)
	return services.ChefRef(businessName, fmt.Sprintf("HC%s%04d", timestamp, random))
}

// A quote is a customer expectation, never an input to the charge. Older
// clients omit it. Compare the full total before wallet and loyalty credits.
func matchesQuotedTotal(quoted *float64, total float64) bool {
	return quoted == nil || models.RoundAmount(*quoted) == total
}
