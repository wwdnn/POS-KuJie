package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrCounterCheckoutExpired = errors.New("counter checkout window passed")
	ErrPaymentReferenceUsed   = errors.New("payment reference already used")
	ErrNotLatePayment         = errors.New("order is not in a late-payment state")
	ErrInvalidPayment         = errors.New("invalid payment")
)

type PaymentRepository interface {
	LockOrder(context.Context, string) (*domain.Order, error)
	ReferenceOwner(context.Context, string) (string, error)
	NextQueueNumber(context.Context, string) (int64, error)
	SavePayment(context.Context, domain.Payment) error
	SaveRefund(context.Context, domain.Refund) error
	LockRefund(context.Context, string) (*domain.Refund, error)
	UpdateRefund(context.Context, domain.Refund) error
	CompleteIfDelivered(ctx context.Context, orderID string, at time.Time) (bool, error)
	SaveWorkRequirements(context.Context, []domain.WorkRequirement) error
	SaveOrder(context.Context, domain.Order) error
}

type VerifyQRISCommand struct {
	PaymentID           string
	RefundID            string
	OrderID             string
	ActorID             string
	ProviderReference   string
	ReceivingAccountKey string
	AmountRp            int64
	ReceivedAt          time.Time
	VerifiedAt          time.Time
}

type VerifyQRISResult struct {
	Order   domain.Order
	Refunds []domain.Refund
}

type PaymentService struct {
	transactions TransactionRunner
	repository   PaymentRepository
}

func NewPaymentService(transactions TransactionRunner, repository PaymentRepository) *PaymentService {
	return &PaymentService{transactions: transactions, repository: repository}
}

func (s *PaymentService) VerifyQRIS(ctx context.Context, command VerifyQRISCommand) (result VerifyQRISResult, err error) {
	// The expiry is a write that must survive the error return, so it is
	// committed first and reported after (same pattern as ClaimPaid).
	expired := false
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrder(ctx, command.OrderID)
		if err != nil {
			return err
		}
		// A POS QRIS sale has no guest to press "I have paid": the cashier
		// seeing the money is the claim. Once its 15 minute window has passed
		// the amount on screen is stale, so the order expires and the money
		// goes through the late-payment path (recorded and refunded).
		if order.Source == "counter" && order.Status == domain.OrderAwaitingPayment && !order.Checkout.DeadlineAt.IsZero() {
			if command.VerifiedAt.After(order.Checkout.DeadlineAt) {
				order.Status = domain.OrderExpired
				order.AccessUntil = command.VerifiedAt.Add(AccessDuration)
				order.Version++
				expired = true
				return s.repository.SaveOrder(ctx, *order)
			}
			order.Status = domain.OrderAwaitingVerification
		}
		owner, err := s.repository.ReferenceOwner(ctx, command.ProviderReference)
		if err != nil {
			return err
		}
		if owner != "" { // referensi bank dipakai sekali, juga oleh order yang sama
			return ErrPaymentReferenceUsed
		}
		// Pesanan yang sudah ditandai "pembayaran tidak ditemukan" tidak boleh diverifikasi lagi:
		// uang yang kemudian muncul adalah pembayaran terlambat, dan refund-nya sudah dibuat di sana.
		if order.Payment == domain.PaymentNotFound {
			return ErrNotAwaitingVerification
		}
		wasQueued := order.Status == domain.OrderQueued
		queueNumber := int64(0)
		if order.PaidRp+command.AmountRp >= order.TotalRp && order.ServiceType != domain.Reserve && !wasQueued {
			queueNumber, err = s.repository.NextQueueNumber(ctx, order.OperationalSessionID)
			if err != nil {
				return err
			}
		}
		refundRp, err := order.ApplyVerifiedPayment(command.AmountRp, queueNumber, command.VerifiedAt)
		if err != nil {
			return err
		}
		payment := domain.Payment{
			ID: command.PaymentID, OrderID: order.ID, Method: "qris", AmountRp: command.AmountRp,
			ProviderReference: command.ProviderReference, ReceivingAccountKey: command.ReceivingAccountKey, ReceivedAt: command.ReceivedAt,
			VerifiedByID: command.ActorID, VerifiedAt: command.VerifiedAt,
		}
		if err := s.repository.SavePayment(ctx, payment); err != nil {
			return err
		}
		if order.Status == domain.OrderQueued && !wasQueued {
			if err := s.repository.SaveWorkRequirements(ctx, workRequirements(*order)); err != nil {
				return err
			}
		}
		result.Refunds = []domain.Refund{}
		if refundRp > 0 {
			refund := domain.Refund{ID: command.RefundID, OrderID: order.ID, AmountRp: refundRp, Reason: "kelebihan pembayaran QRIS", Status: "pending_return", CreatedBy: command.ActorID, SourcePaymentID: payment.ID}
			if err := s.repository.SaveRefund(ctx, refund); err != nil {
				return err
			}
			result.Refunds = append(result.Refunds, refund)
		}
		if err := s.repository.SaveOrder(ctx, *order); err != nil {
			return err
		}
		if wasQueued && order.Payment == domain.PaymentVerified {
			if done, err := s.repository.CompleteIfDelivered(ctx, order.ID, command.VerifiedAt); err != nil {
				return err
			} else if done {
				order.Status, order.Version = domain.OrderCompleted, order.Version+1
			}
		}
		result.Order = *order
		return nil
	})
	if err == nil && expired {
		return result, ErrCounterCheckoutExpired
	}
	return result, err
}

type LatePaymentCommand struct {
	PaymentID         string
	RefundID          string
	OrderID           string
	ActorID           string
	ProviderReference string
	AmountRp          int64
	ReceivedAt        time.Time
	At                time.Time
}

// HandleLatePayment covers money that arrives after the order was already
// expired or written off as not found. The payment is recorded rather than
// returned silently, and anything above the bill becomes a refund the guest is
// owed instead of a gain the cafe keeps.
func (s *PaymentService) HandleLatePayment(ctx context.Context, command LatePaymentCommand) (result VerifyQRISResult, err error) {
	if command.AmountRp <= 0 || command.ProviderReference == "" {
		return VerifyQRISResult{}, ErrInvalidPayment
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrder(ctx, command.OrderID)
		if err != nil {
			return err
		}
		if order.Status != domain.OrderExpired && order.Payment != domain.PaymentNotFound {
			return ErrNotLatePayment
		}
		owner, err := s.repository.ReferenceOwner(ctx, command.ProviderReference)
		if err != nil {
			return err
		}
		if owner != "" { // referensi bank dipakai sekali, juga oleh order yang sama
			return ErrPaymentReferenceUsed
		}
		payment := domain.Payment{
			ID: command.PaymentID, OrderID: order.ID, Method: "qris", AmountRp: command.AmountRp,
			ProviderReference: command.ProviderReference, ReceivedAt: command.ReceivedAt,
			VerifiedByID: command.ActorID, VerifiedAt: command.At,
		}
		if err := s.repository.SavePayment(ctx, payment); err != nil {
			return err
		}
		order.PaidRp += command.AmountRp
		order.Payment = domain.PaymentLateArrival
		result.Refunds = []domain.Refund{}
		{
			// Hanya uang yang baru datang; PaidRp kumulatif sudah dikembalikan lewat refund sebelumnya.
			refund := domain.Refund{
				ID: command.RefundID, OrderID: order.ID, AmountRp: command.AmountRp,
				Reason: "pembayaran diterima setelah pesanan berakhir", Status: "pending_return",
				CreatedBy: command.ActorID, SourcePaymentID: payment.ID,
			}
			if err := s.repository.SaveRefund(ctx, refund); err != nil {
				return err
			}
			result.Refunds = append(result.Refunds, refund)
		}
		if err := s.repository.SaveOrder(ctx, *order); err != nil {
			return err
		}
		result.Order = *order
		return nil
	})
	return result, err
}

type DoublePaymentCommand struct {
	PaymentID         string
	RefundID          string
	OrderID           string
	ActorID           string
	ProviderReference string
	AmountRp          int64
	At                time.Time
}

// LinkDoublePayment attaches a second transfer for an order that is already
// settled. The whole second transfer is owed back, so it is recorded as a
// refund with the reference attached rather than left floating unexplained.
func (s *PaymentService) LinkDoublePayment(ctx context.Context, command DoublePaymentCommand) (result VerifyQRISResult, err error) {
	if command.AmountRp <= 0 || command.ProviderReference == "" {
		return VerifyQRISResult{}, ErrInvalidPayment
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrder(ctx, command.OrderID)
		if err != nil {
			return err
		}
		owner, err := s.repository.ReferenceOwner(ctx, command.ProviderReference)
		if err != nil {
			return err
		}
		if owner != "" { // referensi bank dipakai sekali, juga oleh order yang sama
			return ErrPaymentReferenceUsed
		}
		payment := domain.Payment{
			ID: command.PaymentID, OrderID: order.ID, Method: "qris", AmountRp: command.AmountRp,
			ProviderReference: command.ProviderReference, ReceivedAt: command.At,
			VerifiedByID: command.ActorID, VerifiedAt: command.At,
		}
		if err := s.repository.SavePayment(ctx, payment); err != nil {
			return err
		}
		refund := domain.Refund{
			ID: command.RefundID, OrderID: order.ID, AmountRp: command.AmountRp,
			Reason: "pembayaran ganda", Status: "pending_return", CreatedBy: command.ActorID, SourcePaymentID: payment.ID,
		}
		if err := s.repository.SaveRefund(ctx, refund); err != nil {
			return err
		}
		result.Order = *order
		result.Refunds = []domain.Refund{refund}
		return nil
	})
	return result, err
}

var ErrNotReserve = errors.New("order is not a paid reserve order")

// ReleaseReserve moves a paid reserve order into the queue and gives it its
// number now, not at payment time (FR24, FR37). Repeating the release answers
// with the order as it is.
func (s *PaymentService) ReleaseReserve(ctx context.Context, orderID string, expectedVersion int64) (result domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrder(ctx, orderID)
		if err != nil {
			return err
		}
		if order.ServiceType == domain.Reserve && order.Status == domain.OrderQueued {
			result = *order
			return nil
		}
		if order.ServiceType != domain.Reserve || order.Status != domain.OrderReservePaid {
			return ErrNotReserve
		}
		if order.Version != expectedVersion {
			return ErrVersionConflict
		}
		if order.QueueNumber, err = s.repository.NextQueueNumber(ctx, order.OperationalSessionID); err != nil {
			return err
		}
		order.Status = domain.OrderQueued
		order.Version++
		quantities := map[string]int64{}
		for _, item := range order.Items {
			quantities[item.WorkGroupID] += int64(item.Quantity)
		}
		requirements := make([]domain.WorkRequirement, 0, len(quantities))
		for groupID, quantity := range quantities {
			requirements = append(requirements, domain.WorkRequirement{ID: order.ID + "/" + groupID, OrderID: order.ID, GroupID: groupID, Status: "pending", RequiredQuantity: quantity, Version: 1})
		}
		if err := s.repository.SaveWorkRequirements(ctx, requirements); err != nil {
			return err
		}
		if err := s.repository.SaveOrder(ctx, *order); err != nil {
			return err
		}
		result = *order
		return nil
	})
	return result, err
}

func workRequirements(order domain.Order) []domain.WorkRequirement {
	quantities := map[string]int64{}
	for _, item := range order.Items {
		quantities[item.WorkGroupID] += int64(item.Quantity)
	}
	requirements := make([]domain.WorkRequirement, 0, len(quantities))
	for groupID, quantity := range quantities {
		requirements = append(requirements, domain.WorkRequirement{
			ID: order.ID + "/" + groupID, OrderID: order.ID, GroupID: groupID,
			Status: "pending", RequiredQuantity: quantity, Version: 1,
		})
	}
	return requirements
}

type AllocateRefundCommand struct {
	RefundID     string // refund being re-used
	OrderID      string // new order that receives the money
	PaymentID    string // id for the payment row recorded on the new order
	RestRefundID string // id for the refund of whatever the new order could not absorb
	ActorID      string
	At           time.Time
}

// AllocateRefund spends a pending refund (late or double payment) on a new
// order instead of handing the cash back (FR35, FR68, FR69). The refund row
// becomes "allocated" for the amount used, so payments minus refunds still
// equals revenue; any leftover stays a pending refund. The old order is never
// touched.
func (s *PaymentService) AllocateRefund(ctx context.Context, command AllocateRefundCommand) (result VerifyQRISResult, err error) {
	if command.RefundID == "" || command.OrderID == "" || command.PaymentID == "" || command.RestRefundID == "" || command.ActorID == "" {
		return VerifyQRISResult{}, ErrInvalidPayment
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		refund, err := s.repository.LockRefund(ctx, command.RefundID)
		if err != nil {
			return err
		}
		if refund.Status != "pending_return" || refund.SourcePaymentID == "" || refund.OrderID == command.OrderID {
			return ErrInvalidRefund
		}
		order, err := s.repository.LockOrder(ctx, command.OrderID)
		if err != nil {
			return err
		}
		payableTopUp := order.Status == domain.OrderReservePaid && order.Payment == domain.PaymentPartial
		if order.Source != "counter" || (order.Status != domain.OrderAwaitingPayment && order.Status != domain.OrderAwaitingVerification && !payableTopUp) {
			return ErrInvalidPayment
		}
		if !order.Checkout.DeadlineAt.IsZero() && command.At.After(order.Checkout.DeadlineAt) {
			return ErrCounterCheckoutExpired
		}
		applied := min(refund.AmountRp, order.RemainingDueRp)
		if applied <= 0 {
			return ErrInvalidPayment
		}
		order.Status = domain.OrderAwaitingVerification
		queueNumber := int64(0)
		if order.PaidRp+applied >= order.TotalRp && order.ServiceType != domain.Reserve {
			if queueNumber, err = s.repository.NextQueueNumber(ctx, order.OperationalSessionID); err != nil {
				return err
			}
		}
		if _, err := order.ApplyVerifiedPayment(applied, queueNumber, command.At); err != nil {
			return err
		}
		if err := s.repository.SavePayment(ctx, domain.Payment{
			ID: command.PaymentID, OrderID: order.ID, Method: "qris", AmountRp: applied,
			ReceivedAt: command.At, VerifiedByID: command.ActorID, VerifiedAt: command.At,
		}); err != nil {
			return err
		}
		if order.Status == domain.OrderQueued {
			if err := s.repository.SaveWorkRequirements(ctx, workRequirements(*order)); err != nil {
				return err
			}
		}
		if err := s.repository.SaveOrder(ctx, *order); err != nil {
			return err
		}
		result.Refunds = []domain.Refund{}
		if rest := refund.AmountRp - applied; rest > 0 {
			next := domain.Refund{
				ID: command.RestRefundID, OrderID: refund.OrderID, AmountRp: rest, Status: "pending_return",
				Reason: "sisa pembayaran setelah dialokasikan ke " + order.Code, CreatedBy: command.ActorID, SourcePaymentID: refund.SourcePaymentID,
			}
			if err := s.repository.SaveRefund(ctx, next); err != nil {
				return err
			}
			result.Refunds = append(result.Refunds, next)
		}
		refund.AmountRp, refund.Status = applied, "allocated"
		if err := s.repository.UpdateRefund(ctx, *refund); err != nil {
			return err
		}
		result.Refunds = append(result.Refunds, *refund)
		result.Order = *order
		return nil
	})
	return result, err
}
