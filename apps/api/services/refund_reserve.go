package services

// refund_reserve.go wraps services/refundreserve, the cross-path refund mutex (#609, #690).

import (
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/homechef/api/services/refundreserve"
)

// ReserveFullRefund — see refundreserve.ReserveFullRefund.
func ReserveFullRefund(db *gorm.DB, orderID uuid.UUID) (amount float64, won bool, err error) {
	return refundreserve.ReserveFullRefund(db, orderID)
}

// ReserveRefund — see refundreserve.ReserveRefund. Kept on the original multi-return
// signature so the existing callers are untouched; refundreserve.Reservation is the
// richer shape new code (the coordinator) uses.
func ReserveRefund(db *gorm.DB, orderID uuid.UUID, requested float64) (amount, priorRefunded float64, fullRefund, won bool, err error) {
	r, err := refundreserve.ReserveRefund(db, orderID, requested)
	if err != nil {
		return 0, 0, false, false, err
	}
	return r.Amount, r.PriorRefunded, r.FullRefund, r.Won, nil
}

// ReleaseRefundReservation — see refundreserve.ReleaseRefundReservation.
func ReleaseRefundReservation(db *gorm.DB, orderID uuid.UUID, amount float64) {
	refundreserve.ReleaseRefundReservation(db, orderID, amount)
}

// ReleaseFullRefundReservation — see refundreserve.ReleaseFullRefundReservation.
func ReleaseFullRefundReservation(db *gorm.DB, orderID uuid.UUID, amount float64) {
	refundreserve.ReleaseFullRefundReservation(db, orderID, amount)
}
