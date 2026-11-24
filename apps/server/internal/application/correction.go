package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrNotAwaitingVerification = errors.New("order is not awaiting verification")
	ErrNotMarkedNotFound       = errors.New("payment is not marked not found")
	ErrOrderNotPaid            = errors.New("order is not paid")
	ErrInvalidCorrection       = errors.New("invalid correction")
	ErrRefundExceedsPayment    = errors.New("refunds would exceed the verified payment")
)

type CorrectionRepository interface {
	LockOrder(ctx context.Context, orderID string) (*domain.Order, error)
	UpdatePaymentStatus(ctx context.Context, orderID string, status domain.PaymentStatus, accessUntil time.Time, expectedVersion int64) (int64, error)
	CancelOrder(ctx context.Context, orderID, reason string, accessUntil time.Time, expectedVersion int64) (int64, error)
	SaveRefund(ctx context.Context, refund domain.Refund) error
	RaiseDue(ctx context.Context, orderID string, amountRp, expectedVersion int64) (int64, error)
	SaveCorrection(ctx context.Context, correction domain.Correction, refundID string) error
	CorrectionsForOrder(ctx context.Context, orderID string) ([]domain.Correction, error)
	RefundedTotal(ctx context.Context, orderID string) (int64, error)
}

type CorrectionService struct {
	transactions TransactionRunner
	repository   CorrectionRepository
}

func NewCorrectionService(transactions TransactionRunner, repository CorrectionRepository) *CorrectionService {
	return &CorrectionService{transactions: transactions, repository: repository}
}

// MarkPaymentNotFound is what a cashier does when the guest claims to have
// paid but no transfer is visible. It does not cancel the order: the money may
// still land, so the guest keeps an access window to show proof.
func (s *CorrectionService) MarkPaymentNotFound(ctx context.Context, orderID string, now time.Time) (result domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrder(ctx, orderID)
		if err != nil {
			return err
		}
		if order.Status != domain.OrderAwaitingVerification {
			return ErrNotAwaitingVerification
		}
		version, err := s.repository.UpdatePaymentStatus(ctx, orderID, domain.PaymentNotFound, now.Add(AccessDuration), order.Version)
		if err != nil {
			return err
		}
		order.Payment = domain.PaymentNotFound
		order.AccessUntil = now.Add(AccessDuration)
		order.Version = version
		result = *order
		return nil
	})
	return result, err
}

// Cancel only applies to an order already marked not-found, so a cashier
// cannot cancel an order whose payment was never examined.
func (s *CorrectionService) Cancel(ctx context.Context, orderID, reason string, now time.Time) (result domain.Order, err error) {
	if reason == "" {
		return domain.Order{}, ErrInvalidCorrection
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrder(ctx, orderID)
		if err != nil {
			return err
		}
		if order.Payment != domain.PaymentNotFound || order.Status == domain.OrderCancelled {
			return ErrNotMarkedNotFound
		}
		version, err := s.repository.CancelOrder(ctx, orderID, reason, now.Add(AccessDuration), order.Version)
		if err != nil {
			return err
		}
		order.Status = domain.OrderCancelled
		order.CancelReason = reason
		order.AccessUntil = now.Add(AccessDuration)
		order.Version = version
		result = *order
		return nil
	})
	return result, err
}

type CorrectionCommand struct {
	CorrectionID string
	RefundID     string
	OrderID      string
	ActorID      string
	Kind         string
	Reason       string
	AmountRp     int64
	ItemLines    string
	At           time.Time
}

// Add records a change made after payment. A cheaper replacement creates the
// refund in the same transaction, because a correction that admits the guest
// overpaid without owing them the difference is just a note.
func (s *CorrectionService) Add(ctx context.Context, command CorrectionCommand) (result domain.Correction, err error) {
	if command.CorrectionID == "" || command.OrderID == "" || command.ActorID == "" || command.Reason == "" {
		return domain.Correction{}, ErrInvalidCorrection
	}
	switch command.Kind {
	case "item_replacement_equal", "note":
		if command.AmountRp != 0 {
			return domain.Correction{}, ErrInvalidCorrection
		}
	case "item_replacement_cheaper":
		if command.AmountRp <= 0 || command.RefundID == "" {
			return domain.Correction{}, ErrInvalidCorrection
		}
	case "item_replacement_pricier":
		if command.AmountRp <= 0 {
			return domain.Correction{}, ErrInvalidCorrection
		}
	default:
		return domain.Correction{}, ErrInvalidCorrection
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrder(ctx, command.OrderID)
		if err != nil {
			return err
		}
		if order.Payment != domain.PaymentVerified || order.Status == domain.OrderCancelled {
			return ErrOrderNotPaid
		}
		refundID := ""
		if command.Kind == "item_replacement_pricier" {
			// Selisih jadi tagihan di pesanan yang sama; nomor antrean tetap, pesanan baru bisa selesai setelah lunas.
			if order.Status != domain.OrderQueued && order.Status != domain.OrderReservePaid {
				return ErrOrderNotPaid
			}
			if _, err := s.repository.RaiseDue(ctx, command.OrderID, command.AmountRp, order.Version); err != nil {
				return err
			}
		}
		if command.Kind == "item_replacement_cheaper" {
			// Order row is locked, so concurrent corrections queue here and
			// each sees the refunds booked before it.
			refunded, err := s.repository.RefundedTotal(ctx, command.OrderID)
			if err != nil {
				return err
			}
			if refunded+command.AmountRp > order.PaidRp {
				return ErrRefundExceedsPayment
			}
			refundID = command.RefundID
			if err := s.repository.SaveRefund(ctx, domain.Refund{
				ID: command.RefundID, OrderID: command.OrderID, AmountRp: command.AmountRp,
				Reason: "selisih penggantian lebih murah: " + command.Reason,
				Status: "pending_return", CreatedBy: command.ActorID,
			}); err != nil {
				return err
			}
		}
		correction := domain.Correction{
			ID: command.CorrectionID, OrderID: command.OrderID, CreatedBy: command.ActorID,
			Kind: command.Kind, Reason: command.Reason, AmountRp: command.AmountRp,
			ItemLines: command.ItemLines, CreatedAt: command.At.UTC(),
		}
		if err := s.repository.SaveCorrection(ctx, correction, refundID); err != nil {
			return err
		}
		result = correction
		return nil
	})
	return result, err
}

func (s *CorrectionService) ForOrder(ctx context.Context, orderID string) (result []domain.Correction, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		corrections, err := s.repository.CorrectionsForOrder(ctx, orderID)
		if err != nil {
			return err
		}
		result = corrections
		return nil
	})
	return result, err
}
