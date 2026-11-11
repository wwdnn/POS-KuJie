package domain

import (
	"errors"
	"time"
)

var (
	ErrOrderNotAwaitingVerification = errors.New("order not awaiting verification")
	ErrInvalidPaymentAmount         = errors.New("invalid payment amount")
)

func (o *Order) ApplyVerifiedPayment(amountRp, queueNumber int64, now time.Time) (int64, error) {
	if o.Status != OrderAwaitingVerification {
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
	o.Status = OrderQueued
	o.QueueNumber = queueNumber
	if o.ServiceType == Reserve {
		o.Status, o.QueueNumber = OrderReservePaid, 0
	}
	o.AccessUntil = now.Add(5 * time.Hour)
	return o.PaidRp - o.TotalRp, nil
}
