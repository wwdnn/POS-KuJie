package entity

import (
	"errors"
	"time"
)

var (
	ErrOrderNotAwaitingVerification = errors.New("order not awaiting verification")
	ErrInvalidPaymentAmount         = errors.New("invalid payment amount")
)

func (o *OrderView) ApplyVerifiedPayment(amountRp, queueNumber int64, now time.Time) (int64, error) {
	// A pricier replacement leaves a queued order with a balance (FR52); paying it keeps the queue number.
	topUp := (o.Status == OrderQueued || o.Status == OrderReservePaid) && o.Payment == PaymentPartial
	if o.Status != OrderAwaitingVerification && !topUp {
		return 0, ErrOrderNotAwaitingVerification
	}
	if amountRp <= 0 {
		return 0, ErrInvalidPaymentAmount
	}

	o.PaidRp += amountRp
	o.Version++
	if o.PaidRp < o.TotalRp {
		o.Payment = PaymentPartial
		o.RemainingDueRp = o.TotalRp - o.PaidRp
		return 0, nil
	}
	o.Payment = PaymentVerified
	o.RemainingDueRp = 0
	if !topUp {
		o.Status = OrderQueued
		o.QueueNumber = queueNumber
		if o.ServiceType == Reserve {
			o.Status, o.QueueNumber = OrderReservePaid, 0
		}
	}

	o.AccessUntil = now.Add(5 * time.Hour)
	return o.PaidRp - o.TotalRp, nil
}
