// Package payments is the provider-neutral contract every payment adapter implements.
package payments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

var (
	ErrUnsupported      = errors.New("payments: not supported by this provider")
	ErrInvalidRequest   = errors.New("payments: invalid request")
	ErrInvalidSignature = errors.New("payments: invalid webhook signature")
	ErrIgnoredEvent     = errors.New("payments: event needs no action")
	// ErrOutcomeUnknown means money may have moved: reconcile before any retry.
	ErrOutcomeUnknown = errors.New("payments: outcome unknown")
)

// Money is an amount in the currency's minor unit.
type Money struct {
	Amount   int64
	Currency string
}

type Status string

const (
	StatusAwaitingPayment   Status = "awaiting_payment"
	StatusRequiresAction    Status = "requires_action"
	StatusProcessing        Status = "processing"
	StatusAuthorized        Status = "authorized"
	StatusSucceeded         Status = "succeeded"
	StatusFailed            Status = "failed"
	StatusCanceled          Status = "canceled"
	StatusPartiallyRefunded Status = "partially_refunded"
	StatusRefunded          Status = "refunded"
)

type RefundStatus string

const (
	RefundPending   RefundStatus = "pending"
	RefundSucceeded RefundStatus = "succeeded"
	RefundFailed    RefundStatus = "failed"
)

// Capabilities states what a provider guarantees, so callers never assume it.
type Capabilities struct {
	MarketplaceSplit  bool
	IdempotentRefunds bool
}

type CreateRequest struct {
	OrderID      string
	Reference    string
	Merchant     string // connected account or location that receives the funds
	Amount       Money
	PlatformFee  int64
	ReceiptEmail string
	// IdempotencyKey is ignored by providers that have no such feature.
	IdempotencyKey string
}

func (r CreateRequest) Validate() error {
	if r.OrderID == "" || r.Merchant == "" || r.IdempotencyKey == "" || r.Amount.Amount <= 0 || r.Amount.Currency == "" ||
		r.PlatformFee < 0 || r.PlatformFee > r.Amount.Amount {
		return fmt.Errorf("%w: create payment", ErrInvalidRequest)
	}
	return nil
}

type Payment struct {
	ID     string
	Status Status
	Amount Money
	// ClientToken is handed to the provider's checkout SDK; never log or store it.
	ClientToken string
}

type RefundRequest struct {
	PaymentID      string
	Amount         Money
	IdempotencyKey string
	Metadata       map[string]string
}

func (r RefundRequest) Validate() error {
	if r.PaymentID == "" || r.IdempotencyKey == "" || r.Amount.Amount <= 0 || r.Amount.Currency == "" {
		return fmt.Errorf("%w: refund", ErrInvalidRequest)
	}
	return nil
}

type Refund struct {
	ID        string
	PaymentID string
	Status    RefundStatus
	Amount    Money
}

type Resource string

const (
	ResourcePayment Resource = "payment"
	ResourceRefund  Resource = "refund"
)

// Event says a resource changed; read its current state back rather than trusting order of delivery.
type Event struct {
	ID         string
	Resource   Resource
	ResourceID string
}

type Gateway interface {
	Capabilities() Capabilities
	CreatePayment(ctx context.Context, req CreateRequest) (Payment, error)
	GetPayment(ctx context.Context, id string) (Payment, error)
	CancelPayment(ctx context.Context, id string) (Payment, error)
	Refund(ctx context.Context, req RefundRequest) (Refund, error)
	GetRefund(ctx context.Context, id string) (Refund, error)
	ParseWebhook(body []byte, header http.Header) (Event, error)
}
