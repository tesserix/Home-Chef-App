package services

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

// DispatchOrderDelivery books a 3PL delivery for an order and links it back.
//
// Idempotent: a no-op if the order already has a delivery (safe to call on every
// "ready" transition / retry). Provider is chosen by serviceable city + distance
// + cost via FindAvailableProvider, then CreateProviderDelivery books the task.
//
// Own fleet is retired — there is NO fallback to an internal driver. If no 3PL
// provider is serviceable the order is left for manual handling and logged; this
// is not treated as an error so the chef's status update still succeeds.
func DispatchOrderDelivery(orderID uuid.UUID) error {
	var order models.Order
	if err := database.DB.Preload("Chef").Preload("Chef.User").Preload("Customer").
		First(&order, "id = ?", orderID).Error; err != nil {
		return fmt.Errorf("dispatch: load order: %w", err)
	}

	// A sandbox order must never reach an external courier: a real rider would
	// be sent to a real address to collect food nobody is cooking. Pickup and
	// chef self-delivery still work, and our own platform drivers can still be
	// assigned through the driver app, so the delivery flow stays fully
	// testable end to end — only the 3PL handoff is blocked.
	if !ShouldDispatchToProvider(&order) {
		log.Printf("dispatch: order %s is a test-mode order — skipping 3PL dispatch", orderID)
		return nil
	}

	// Idempotency: skip if a delivery already exists for this order.
	if order.DeliveryID != nil {
		return nil
	}
	var existing models.Delivery
	if err := database.DB.Where("order_id = ?", orderID).First(&existing).Error; err == nil {
		return nil
	}

	distance := haversineDistance(
		order.Chef.Latitude, order.Chef.Longitude,
		order.DeliveryLatitude, order.DeliveryLongitude,
	)
	city := order.DeliveryAddressCity
	country := order.DeliveryAddressCountry
	if country == "" {
		country = "IN"
	}

	svc := NewProviderService()
	provider, err := svc.FindAvailableProvider(city, distance, country)
	if err != nil {
		return fmt.Errorf("dispatch: find provider: %w", err)
	}
	if provider == nil {
		log.Printf("dispatch: no 3PL provider available for order=%s city=%q — left for manual handling", orderID, city)
		return nil
	}

	// Serviceability gate: the provider may serve the city but not this exact drop
	// pincode. If it isn't serviceable, park the order for manual handling rather
	// than erroring (the chef's status update already succeeded).
	if q, qerr := svc.GetProviderQuote(provider, QuoteRequest{
		DropoffPincode: order.DeliveryAddressPostalCode,
		City:           city,
	}); qerr == nil && q != nil && !q.Serviceable {
		log.Printf("dispatch: drop pincode %q not serviceable by %s for order=%s — parked",
			order.DeliveryAddressPostalCode, provider.Code, orderID)
		return nil
	}

	req := ProviderDeliveryRequest{
		OrderID:           order.ID,
		ClientOrderID:     order.OrderNumber,
		PickupAddress:     joinAddress(order.Chef.AddressLine1, order.Chef.City),
		PickupName:        order.Chef.BusinessName,
		PickupPhone:       order.Chef.User.Phone,
		PickupLat:         order.Chef.Latitude,
		PickupLng:         order.Chef.Longitude,
		PickupCity:        order.Chef.City,
		PickupState:       order.Chef.State,
		PickupPincode:     order.Chef.PostalCode,
		DropoffAddress:    joinAddress(order.DeliveryAddressLine1, order.DeliveryAddressCity),
		DropoffLat:        order.DeliveryLatitude,
		DropoffLng:        order.DeliveryLongitude,
		DropoffCity:       order.DeliveryAddressCity,
		DropoffState:      order.DeliveryAddressState,
		DropoffPincode:    order.DeliveryAddressPostalCode,
		CustomerName:      strings.TrimSpace(order.Customer.FirstName + " " + order.Customer.LastName),
		CustomerPhone:     order.Customer.Phone,
		ItemDescription:   fmt.Sprintf("Order %s", order.OrderNumber),
		OrderValue:        order.Subtotal,
		Weight:            1.0,                // TODO: derive from item count/weights when available
		ScheduledPickupAt: order.ScheduledFor, // #51: timed to the chosen delivery slot
	}

	resp, err := svc.CreateProviderDelivery(provider, req)
	if err != nil {
		return fmt.Errorf("dispatch: create provider delivery (provider=%s): %w", provider.Code, err)
	}

	delivery := models.Delivery{
		OrderID:             order.ID,
		Status:              models.DeliveryAssigned,
		AssignmentType:      models.AssignmentThirdParty,
		ProviderID:          &provider.ID,
		ExternalDeliveryID:  resp.ExternalDeliveryID,
		ExternalTrackingID:  resp.ExternalTrackingID,
		ExternalTrackingURL: resp.TrackingURL,
		ProviderCost:        resp.Cost,
		PickupAddressLine1:  order.Chef.AddressLine1,
		PickupAddressCity:   order.Chef.City,
		PickupLatitude:      order.Chef.Latitude,
		PickupLongitude:     order.Chef.Longitude,
		DropoffAddressLine1: order.DeliveryAddressLine1,
		DropoffAddressCity:  order.DeliveryAddressCity,
		DropoffLatitude:     order.DeliveryLatitude,
		DropoffLongitude:    order.DeliveryLongitude,
		Distance:            distance,
		DeliveryFee:         order.DeliveryFee,
	}
	if !resp.EstimatedPickup.IsZero() && resp.EstimatedDelivery.After(resp.EstimatedPickup) {
		delivery.EstimatedDuration = int(resp.EstimatedDelivery.Sub(resp.EstimatedPickup).Minutes())
	}

	if err := database.DB.Create(&delivery).Error; err != nil {
		return fmt.Errorf("dispatch: persist delivery: %w", err)
	}

	// Link delivery to order + stamp provider usage.
	database.DB.Model(&order).Update("delivery_id", delivery.ID)
	now := time.Now()
	database.DB.Model(provider).Update("last_used_at", now)

	log.Printf("dispatch: order=%s booked provider=%s external=%s cost=%.2f", orderID, provider.Code, resp.ExternalDeliveryID, resp.Cost)
	return nil
}

// CancelOrderDelivery cancels any active 3PL delivery booked for an order. It's
// a no-op when there's no delivery, the delivery isn't provider-fulfilled, or
// it's already terminal — so it's safe to call on every order cancellation.
// On success the local Delivery row is marked cancelled.
//
// The DB handle is a PARAMETER, not the database.DB global, because both callers
// invoke this from a detached goroutine that outlives the request. Reading the
// global asynchronously reads whatever it is when the goroutine is finally
// scheduled — under test that is nil (the harness restores it on cleanup), and
// the resulting nil dereference inside gorm panics a goroutine, which no test can
// recover from. Passing the handle that was live when the request was served
// removes the race rather than papering over it with a nil check.
func CancelOrderDelivery(db *gorm.DB, orderID uuid.UUID, reason string) error {
	var delivery models.Delivery
	if err := db.Preload("Provider").
		Where("order_id = ?", orderID).First(&delivery).Error; err != nil {
		return nil // no delivery row → nothing to cancel
	}
	if delivery.ProviderID == nil || delivery.Provider == nil || delivery.ExternalDeliveryID == "" {
		return nil // not a 3PL delivery
	}
	switch delivery.Status {
	case models.DeliveryDelivered, models.DeliveryCancelled, models.DeliveryFailed, models.DeliveryReturned:
		return nil // already terminal
	}

	svc := NewProviderService()
	// TODO(shadowfax-creds): capture any cancellation fee the provider returns
	// and reconcile it against collected delivery fees (Wave 7E admin view).
	if err := svc.CancelProviderDelivery(delivery.Provider, delivery.ExternalDeliveryID, reason); err != nil {
		return fmt.Errorf("cancel provider delivery: %w", err)
	}

	now := time.Now()
	// Same handle, same reason — this runs on the detached goroutine too.
	db.Model(&delivery).Updates(map[string]interface{}{
		"status":        models.DeliveryCancelled,
		"cancelled_at":  now,
		"cancel_reason": reason,
	})
	log.Printf("cancel: order=%s 3PL delivery cancelled provider=%s external=%s", orderID, delivery.Provider.Code, delivery.ExternalDeliveryID)
	return nil
}

// QuoteCheckoutDeliveryFee returns a live 3PL delivery fee for an order leg, or
// ok=false when no provider can serve it — the caller then falls back to the
// flat policy fee. Safe to call with zero drop coords (returns ok=false rather
// than a bogus quote), which is the current reality until customer-side
// coordinate capture ships; live quotes activate automatically once it does.
func QuoteCheckoutDeliveryFee(chef models.ChefProfile, city, country string, dropLat, dropLng float64) (float64, bool) {
	if dropLat == 0 && dropLng == 0 {
		return 0, false
	}
	// Pricing must never depend on the provider registry being reachable.
	if database.DB == nil {
		return 0, false
	}
	if country == "" {
		country = "IN"
	}

	distance := haversineDistance(chef.Latitude, chef.Longitude, dropLat, dropLng)
	svc := NewProviderService()
	provider, err := svc.FindAvailableProvider(city, distance, country)
	if err != nil || provider == nil {
		return 0, false
	}

	quote, err := svc.GetProviderQuote(provider, QuoteRequest{
		PickupLat:  chef.Latitude,
		PickupLng:  chef.Longitude,
		DropoffLat: dropLat,
		DropoffLng: dropLng,
		City:       city,
		Weight:     1.0,
	})
	// Fee<=0 means the provider quoted no price (e.g. Shadowfax, whose Unified API
	// has no rate endpoint) — keep the flat configured fee rather than charging 0.
	if err != nil || quote == nil || !quote.Serviceable || quote.Fee <= 0 {
		return 0, false
	}
	return quote.Fee, true
}

// joinAddress joins non-empty address parts with ", ".
func joinAddress(parts ...string) string {
	var nonEmpty []string
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			nonEmpty = append(nonEmpty, s)
		}
	}
	return strings.Join(nonEmpty, ", ")
}

// EnqueueDeliveryDispatch books the 3PL off the request path; booking is idempotent per order.
func EnqueueDeliveryDispatch(orderID uuid.UUID) {
	go func() {
		if err := DispatchOrderDelivery(orderID); err != nil {
			log.Printf("delivery dispatch: order %s: %v", orderID, err)
		}
	}()
}
