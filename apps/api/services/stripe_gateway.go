package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/homechef/api/services/payments"
)

// StripeGateway adapts one Stripe credential slot to the payments contract.
type StripeGateway struct{ client *StripeClient }

var _ payments.Gateway = (*StripeGateway)(nil)

func NewStripeGateway(client *StripeClient) *StripeGateway { return &StripeGateway{client: client} }

func (g *StripeGateway) Capabilities() payments.Capabilities {
	return payments.Capabilities{MarketplaceSplit: true, IdempotentRefunds: true}
}

var stripeStatuses = map[string]payments.Status{
	"requires_payment_method": payments.StatusAwaitingPayment,
	"requires_confirmation":   payments.StatusAwaitingPayment,
	"requires_action":         payments.StatusRequiresAction,
	"processing":              payments.StatusProcessing,
	"requires_capture":        payments.StatusAuthorized,
	"succeeded":               payments.StatusSucceeded,
	"canceled":                payments.StatusCanceled,
}

var stripeRefundStatuses = map[string]payments.RefundStatus{
	"pending":         payments.RefundPending,
	"requires_action": payments.RefundPending,
	"succeeded":       payments.RefundSucceeded,
	"failed":          payments.RefundFailed,
	"canceled":        payments.RefundFailed,
}

func stripePayment(pi *StripePaymentIntent) (payments.Payment, error) {
	status, ok := stripeStatuses[pi.Status]
	if !ok || pi.ID == "" {
		return payments.Payment{}, fmt.Errorf("stripe: unrecognised payment intent (status %q)", pi.Status)
	}
	return payments.Payment{ID: pi.ID, Status: status, ClientToken: pi.ClientSecret,
		Amount: payments.Money{Amount: int64(pi.Amount), Currency: strings.ToUpper(pi.Currency)}}, nil
}

func stripeRefund(r *StripeRefund) (payments.Refund, error) {
	status, ok := stripeRefundStatuses[r.Status]
	if !ok || r.ID == "" {
		return payments.Refund{}, fmt.Errorf("stripe: unrecognised refund (status %q)", r.Status)
	}
	return payments.Refund{ID: r.ID, PaymentID: r.PaymentIntent, Status: status,
		Amount: payments.Money{Amount: int64(r.Amount), Currency: strings.ToUpper(r.Currency)}}, nil
}

func (g *StripeGateway) CreatePayment(ctx context.Context, req payments.CreateRequest) (payments.Payment, error) {
	if err := req.Validate(); err != nil {
		return payments.Payment{}, err
	}
	pi, err := g.client.CreatePaymentIntent(ctx, &StripePaymentIntentRequest{
		IdempotencyKey:      req.IdempotencyKey,
		Amount:              int(req.Amount.Amount),
		Currency:            req.Amount.Currency,
		ReceiptEmail:        req.ReceiptEmail,
		DestinationAccount:  req.Merchant,
		ApplicationFeeCents: int(req.PlatformFee),
		Metadata:            map[string]string{"order_id": req.OrderID, "order_number": req.Reference},
	})
	if err != nil {
		return payments.Payment{}, fmt.Errorf("create payment intent: %w", err)
	}
	return stripePayment(pi)
}

func (g *StripeGateway) GetPayment(ctx context.Context, id string) (payments.Payment, error) {
	pi, err := g.client.FetchPaymentIntent(ctx, id)
	if err != nil {
		return payments.Payment{}, fmt.Errorf("fetch payment intent: %w", err)
	}
	return stripePayment(pi)
}

func (g *StripeGateway) CancelPayment(ctx context.Context, id string) (payments.Payment, error) {
	pi, err := g.client.CancelPaymentIntent(ctx, id)
	if err != nil {
		return payments.Payment{}, fmt.Errorf("cancel payment intent: %w", err)
	}
	return stripePayment(pi)
}

func (g *StripeGateway) Refund(_ context.Context, req payments.RefundRequest) (payments.Refund, error) {
	if err := req.Validate(); err != nil {
		return payments.Refund{}, err
	}
	r, err := g.client.CreateRefund(&StripeRefundRequest{
		IdempotencyKey:       req.IdempotencyKey,
		PaymentIntent:        req.PaymentID,
		Amount:               int(req.Amount.Amount),
		Reason:               "requested_by_customer",
		ReverseTransfer:      true,
		RefundApplicationFee: true,
		Metadata:             req.Metadata,
	})
	if err != nil {
		return payments.Refund{}, fmt.Errorf("create refund: %w", err)
	}
	return stripeRefund(r)
}

func (g *StripeGateway) GetRefund(ctx context.Context, id string) (payments.Refund, error) {
	r, err := g.client.FetchRefund(ctx, id)
	if err != nil {
		return payments.Refund{}, fmt.Errorf("fetch refund: %w", err)
	}
	return stripeRefund(r)
}

func (g *StripeGateway) ParseWebhook(body []byte, header http.Header) (payments.Event, error) {
	if !g.client.verifyWebhookSignature(body, header.Get("Stripe-Signature")) {
		return payments.Event{}, payments.ErrInvalidSignature
	}
	var in struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID            string `json:"id"`
				PaymentIntent string `json:"payment_intent"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return payments.Event{}, fmt.Errorf("%w: webhook body", payments.ErrInvalidRequest)
	}
	event := payments.Event{ID: in.ID, Resource: payments.ResourcePayment, ResourceID: in.Data.Object.ID}
	switch in.Type {
	case "payment_intent.succeeded", "payment_intent.payment_failed", "payment_intent.processing", "payment_intent.canceled":
	case "charge.refunded":
		event.ResourceID = in.Data.Object.PaymentIntent
	case "refund.created", "refund.updated", "refund.failed":
		event.Resource = payments.ResourceRefund
	default:
		return payments.Event{}, payments.ErrIgnoredEvent
	}
	if event.ID == "" || event.ResourceID == "" {
		return payments.Event{}, payments.ErrIgnoredEvent
	}
	return event, nil
}
