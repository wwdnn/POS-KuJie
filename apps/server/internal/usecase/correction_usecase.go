package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// CorrectionUseCase: mark/cancel not-found and post-payment corrections. Each method is its
// own transaction; lock order is the order row first, then refunds (as before).
type CorrectionUseCase struct {
	DB          *gorm.DB
	Log         *logrus.Logger
	Corrections *repository.CorrectionRepository
	Payments    *repository.PaymentRepository
	Refunds     *RefundUseCase
}

func NewCorrectionUseCase(db *gorm.DB, log *logrus.Logger, c *repository.CorrectionRepository, p *repository.PaymentRepository, r *RefundUseCase) *CorrectionUseCase {
	return &CorrectionUseCase{DB: db, Log: log, Corrections: c, Payments: p, Refunds: r}
}

func (c *CorrectionUseCase) fail(err error, title string) error {
	var p *model.Problem
	if errors.As(err, &p) {
		return p
	}
	if !errors.Is(err, model.ErrOrderNotFound) {
		c.Log.WithError(err).Warn(title)
	}
	return model.ProblemFromCorrection(err, title)
}

// MarkPaymentNotFound is what a cashier does when the guest claims to have paid but no
// transfer is visible. It does not cancel: the money may still land, so the guest keeps an
// access window to show proof.
func (c *CorrectionUseCase) MarkPaymentNotFound(ctx context.Context, orderID string, now time.Time) (result entity.OrderView, err error) {
	err = c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		order, err := c.Payments.LockOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Status != entity.OrderAwaitingVerification {
			return entity.ErrOrderNotAwaitingVerification
		}
		until := now.Add(accessDuration)
		version, err := c.Corrections.UpdatePaymentStatus(tx, orderID, entity.PaymentNotFound, until, order.Version)
		if err != nil {
			return err
		}
		order.Payment, order.AccessUntil, order.Version = entity.PaymentNotFound, until, version
		result = *order
		return nil
	})
	if err != nil {
		return result, c.fail(err, "Pesanan tidak dapat ditandai")
	}
	return result, nil
}

// Cancel only applies to an order already marked not-found.
func (c *CorrectionUseCase) Cancel(ctx context.Context, orderID, reason string, now time.Time) (result entity.OrderView, err error) {
	if reason == "" {
		return result, model.ProblemInvalidInput("Alasan pembatalan wajib diisi.")
	}
	err = c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		order, err := c.Payments.LockOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Payment != entity.PaymentNotFound || order.Status == entity.OrderCancelled {
			return model.ErrNotMarkedNotFound
		}
		until := now.Add(accessDuration)
		version, err := c.Corrections.CancelOrder(tx, orderID, reason, until, order.Version)
		if err != nil {
			return err
		}
		order.Status, order.CancelReason, order.AccessUntil, order.Version = entity.OrderCancelled, reason, until, version
		result = *order
		return nil
	})
	if err != nil {
		return result, c.fail(err, "Pesanan tidak dapat dibatalkan")
	}
	return result, nil
}

type CorrectionCommand struct {
	CorrectionID, RefundID, OrderID, ActorID string
	Kind, Reason, ItemLines                  string
	AmountRp                                 int64
	At                                       time.Time
}

// Add records a change made after payment. A cheaper replacement creates the refund in the
// same transaction: a correction that admits the guest overpaid without owing the
// difference is just a note.
func (c *CorrectionUseCase) Add(ctx context.Context, cmd CorrectionCommand) (result entity.Correction, err error) {
	if cmd.CorrectionID == "" || cmd.OrderID == "" || cmd.ActorID == "" || cmd.Reason == "" {
		return result, c.fail(model.ErrInvalidCorrection, "Koreksi tidak dapat dibuat")
	}
	switch cmd.Kind {
	case "item_replacement_equal", "note":
		if cmd.AmountRp != 0 {
			return result, c.fail(model.ErrInvalidCorrection, "Koreksi tidak dapat dibuat")
		}
	case "item_replacement_cheaper", "item_replacement_pricier":
		if cmd.AmountRp <= 0 {
			return result, c.fail(model.ErrInvalidCorrection, "Koreksi tidak dapat dibuat")
		}
	default:
		return result, c.fail(model.ErrInvalidCorrection, "Koreksi tidak dapat dibuat")
	}
	err = c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		order, err := c.Payments.LockOrder(tx, cmd.OrderID)
		if err != nil {
			return err
		}
		if order.Payment != entity.PaymentVerified || order.Status == entity.OrderCancelled {
			return model.ErrOrderNotPaid
		}
		refundID := ""
		if cmd.Kind == "item_replacement_pricier" {
			// The difference becomes a bill on the same order; the queue number stays.
			if order.Status != entity.OrderQueued && order.Status != entity.OrderReservePaid {
				return model.ErrOrderNotPaid
			}
			if _, err := c.Corrections.RaiseDue(tx, cmd.OrderID, cmd.AmountRp, order.Version); err != nil {
				return err
			}
		}
		if cmd.Kind == "item_replacement_cheaper" {
			// Order row is locked, so concurrent corrections queue here and each sees the
			// refunds booked before it.
			refunded, err := c.Corrections.RefundedTotal(tx, cmd.OrderID)
			if err != nil {
				return err
			}
			if refunded+cmd.AmountRp > order.PaidRp {
				return model.ErrRefundExceedsPayment
			}
			refundID = cmd.RefundID
			if err := c.Refunds.SaveRefund(tx, entity.RefundView{ID: cmd.RefundID, OrderID: cmd.OrderID, AmountRp: cmd.AmountRp,
				Reason: "selisih penggantian lebih murah: " + cmd.Reason, Status: "pending_return", CreatedBy: cmd.ActorID}); err != nil {
				return err
			}
		}
		correction := entity.Correction{ID: cmd.CorrectionID, OrderID: cmd.OrderID, CreatedBy: cmd.ActorID, Kind: cmd.Kind,
			Reason: cmd.Reason, AmountRp: cmd.AmountRp, ItemLines: cmd.ItemLines, CreatedAt: cmd.At.UTC()}
		if err := c.Corrections.SaveCorrection(tx, correction, refundID); err != nil {
			return err
		}
		result = correction
		return nil
	})
	if err != nil {
		return result, c.fail(err, "Koreksi tidak dapat dibuat")
	}
	return result, nil
}

func (c *CorrectionUseCase) ForOrder(ctx context.Context, orderID string) ([]entity.Correction, error) {
	out, err := c.Corrections.ForOrder(c.DB.WithContext(ctx), orderID)
	if err != nil {
		return nil, c.fail(err, "Koreksi tidak dapat dibaca")
	}
	return out, nil
}
