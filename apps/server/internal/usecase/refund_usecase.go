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

// RefundUseCase: T104 needs only to record a pending refund inside a payment transaction.
// T105 adds allocation, late payment and double payment on this type.
type RefundUseCase struct {
	RefundRepository  *repository.RefundRepository
	DB                *gorm.DB // set by Attach; the T104 hook needs none
	Log               *logrus.Logger
	PaymentRepository *repository.PaymentRepository
	Cash              *CashUseCase
	Sessions          *OperationalSessionUseCase
}

func NewRefundUseCase(r *repository.RefundRepository) *RefundUseCase {
	return &RefundUseCase{RefundRepository: r}
}

func (c *RefundUseCase) SaveRefund(tx *gorm.DB, f entity.RefundView) error {
	return c.RefundRepository.SaveRefund(tx, f)
}

// Attach wires what late payment, allocation and completion need; NewRefundUseCase keeps its T104 signature.
func (c *RefundUseCase) Attach(db *gorm.DB, log *logrus.Logger, p *repository.PaymentRepository, cash *CashUseCase, sessions *OperationalSessionUseCase) *RefundUseCase {
	c.DB, c.Log, c.PaymentRepository, c.Cash, c.Sessions = db, log, p, cash, sessions
	return c
}

// fail turns a use-case error into its HTTP problem; title names the failed operation.
func (c *RefundUseCase) fail(err error, title string) error {
	var p *model.Problem
	if errors.As(err, &p) {
		return p
	}
	if !errors.Is(err, model.ErrOrderNotFound) {
		c.Log.WithError(err).Warn(title)
	}
	return model.ProblemFromRefund(err, title)
}

// Complete pays a pending refund out. Lock order: refund row, then cash account (as before).
func (c *RefundUseCase) Complete(ctx context.Context, refundID string, req model.CompleteRefundRequest, actor model.Auth, at time.Time) (entity.RefundView, error) {
	if req.Method == "" {
		return entity.RefundView{}, model.ProblemInvalidInput("Metode pengembalian wajib diisi.")
	}
	session, err := c.Sessions.Current(ctx)
	if err != nil || session.ID == "" {
		return entity.RefundView{}, model.NewProblem(409, "NO_OPEN_SESSION", "Belum ada shift", "Buka shift sebelum menyelesaikan pengembalian.")
	}
	var result entity.RefundView
	err = c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if refundID == "" || (req.Method != "cash" && req.Method != "qris") || (req.Method == "qris" && req.Ref == "") {
			return model.ErrInvalidRefund
		}
		refund, err := c.RefundRepository.LockRefund(tx, refundID)
		if err != nil {
			return err
		}
		if refund.Status != "pending_return" || refund.AmountRp <= 0 {
			return model.ErrInvalidRefund
		}
		if req.Method == "cash" {
			if req.CashAccountID == "" {
				return model.ErrInvalidRefund
			}
			account, err := c.Cash.CashRepository.LockAccount(tx, req.CashAccountID)
			if err != nil {
				return err
			}
			if account.BalanceRp < refund.AmountRp {
				return model.ErrInsufficientCash
			}
		}
		disbursementID := randomToken()
		if err := c.RefundRepository.SaveDisbursement(tx, entity.RefundDisbursement{ID: disbursementID, RefundID: refund.ID, Method: req.Method,
			AmountRp: refund.AmountRp, ActorID: actor.ID, ActorRole: actor.Role, Reference: req.Ref, CreatedAt: at}); err != nil {
			return err
		}
		if req.Method == "cash" {
			if err := c.Cash.CashRepository.SaveMovement(tx, entity.CashMovement{ID: randomToken(), AccountID: req.CashAccountID, SessionID: session.ID,
				Direction: "out", AmountRp: refund.AmountRp, Kind: "refund_cash", Reason: refund.Reason, RefID: disbursementID,
				RecordedBy: actor.ID, Role: actor.Role, OccurredAt: at, CreatedAt: at}); err != nil {
				return err
			}
		}
		if err := c.RefundRepository.MarkDone(tx, refund.ID); err != nil {
			return err
		}
		refund.Status, refund.MarkedDone, refund.DoneBy, refund.DoneAt, refund.DoneMethod, refund.DoneRef = "done", true, actor.ID, at, req.Method, req.Ref
		result = *refund
		return nil
	})
	if err != nil {
		return entity.RefundView{}, c.fail(err, "Refund tidak dapat diselesaikan")
	}
	return result, nil
}

// ForOrder reads the refunds of one order.
func (c *RefundUseCase) ForOrder(ctx context.Context, orderID string) ([]entity.RefundView, error) {
	out, err := c.RefundRepository.ForOrder(c.DB.WithContext(ctx), orderID)
	if err != nil {
		return nil, c.fail(err, "Refund tidak dapat dibaca")
	}
	return out, nil
}

// LatePayment records money that arrives after the order expired or was written off as
// not found. All of it is owed back: a pending refund, never a gain.
func (c *RefundUseCase) LatePayment(ctx context.Context, orderID string, req model.LatePaymentRequest, actorID string, now time.Time) (*model.VerifyQRISResponse, error) {
	if req.ProviderReference == "" || req.AmountRp <= 0 {
		return nil, model.ProblemInvalidInput("Referensi dan nominal wajib diisi.")
	}
	if req.ReceivedAt.IsZero() {
		req.ReceivedAt = now
	}
	var out model.VerifyQRISResponse
	err := c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := c.PaymentRepository
		order, err := r.LockOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Status != entity.OrderExpired && order.Payment != entity.PaymentNotFound {
			return model.ErrNotLatePayment
		}
		owner, err := r.ReferenceOwner(tx, req.ProviderReference)
		if err != nil {
			return err
		}
		if owner != "" { // a bank reference is used once, also by the same order
			return model.ErrPaymentReferenceUsed
		}
		payment := entity.PaymentView{ID: randomToken(), OrderID: order.ID, Method: "qris", AmountRp: req.AmountRp,
			ProviderReference: req.ProviderReference, ReceivedAt: req.ReceivedAt, VerifiedByID: actorID, VerifiedAt: now}
		if err := r.SavePayment(tx, payment); err != nil {
			return err
		}
		order.PaidRp += req.AmountRp
		order.Payment = entity.PaymentLateArrival
		// Only the new money: the cumulative PaidRp was already handed back by earlier refunds.
		refund := entity.RefundView{ID: randomToken(), OrderID: order.ID, AmountRp: req.AmountRp,
			Reason: "pembayaran diterima setelah pesanan berakhir", Status: "pending_return", CreatedBy: actorID, SourcePaymentID: payment.ID}
		if err := c.RefundRepository.SaveRefund(tx, refund); err != nil {
			return err
		}
		if err := r.SaveOrder(tx, *order); err != nil {
			return err
		}
		out = model.VerifyQRISResponse{Order: *order, Refunds: []entity.RefundView{refund}}
		return nil
	})
	if err != nil {
		return nil, c.fail(err, "Pembayaran terlambat tidak dapat diproses")
	}
	return &out, nil
}

// LinkDoublePayment attaches a second transfer to an already settled order: all of it is owed back.
func (c *RefundUseCase) LinkDoublePayment(ctx context.Context, orderID string, req model.DoublePaymentRequest, actorID string, now time.Time) (*model.VerifyQRISResponse, error) {
	if req.ProviderReference == "" {
		return nil, model.ProblemInvalidInput("Referensi wajib diisi.")
	}
	var out model.VerifyQRISResponse
	err := c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if req.AmountRp <= 0 {
			return model.ErrInvalidPayment
		}
		r := c.PaymentRepository
		order, err := r.LockOrder(tx, orderID)
		if err != nil {
			return err
		}
		owner, err := r.ReferenceOwner(tx, req.ProviderReference)
		if err != nil {
			return err
		}
		if owner != "" {
			return model.ErrPaymentReferenceUsed
		}
		payment := entity.PaymentView{ID: randomToken(), OrderID: order.ID, Method: "qris", AmountRp: req.AmountRp,
			ProviderReference: req.ProviderReference, ReceivedAt: now, VerifiedByID: actorID, VerifiedAt: now}
		if err := r.SavePayment(tx, payment); err != nil {
			return err
		}
		refund := entity.RefundView{ID: randomToken(), OrderID: order.ID, AmountRp: req.AmountRp,
			Reason: "pembayaran ganda", Status: "pending_return", CreatedBy: actorID, SourcePaymentID: payment.ID}
		if err := c.RefundRepository.SaveRefund(tx, refund); err != nil {
			return err
		}
		out = model.VerifyQRISResponse{Order: *order, Refunds: []entity.RefundView{refund}}
		return nil
	})
	if err != nil {
		return nil, c.fail(err, "Pembayaran ganda tidak dapat dikaitkan")
	}
	return &out, nil
}

// Allocate spends a pending late/double-payment refund on a new counter order instead of
// handing the cash back (FR35, FR68, FR69). The refund becomes "allocated" for the amount
// used, so payments minus refunds still equal revenue; any leftover stays a pending refund.
// Lock order: refund row, then order row (as before).
func (c *RefundUseCase) Allocate(ctx context.Context, refundID string, req model.AllocateRefundRequest, actorID string, now time.Time) (*model.VerifyQRISResponse, error) {
	if req.OrderID == "" {
		return nil, model.ProblemInvalidInput("Pesanan tujuan wajib diisi.")
	}
	var out model.VerifyQRISResponse
	err := c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := c.PaymentRepository
		refund, err := c.RefundRepository.LockRefund(tx, refundID)
		if err != nil {
			return err
		}
		if refund.Status != "pending_return" || refund.SourcePaymentID == "" || refund.OrderID == req.OrderID {
			return model.ErrInvalidRefund
		}
		order, err := r.LockOrder(tx, req.OrderID)
		if err != nil {
			return err
		}
		payableTopUp := order.Status == entity.OrderReservePaid && order.Payment == entity.PaymentPartial
		if order.Source != "counter" || (order.Status != entity.OrderAwaitingPayment && order.Status != entity.OrderAwaitingVerification && !payableTopUp) {
			return model.ErrInvalidPayment
		}
		if !order.Checkout.DeadlineAt.IsZero() && now.After(order.Checkout.DeadlineAt) {
			return model.ErrCounterCheckoutExpired
		}
		applied := min(refund.AmountRp, order.RemainingDueRp)
		if applied <= 0 {
			return model.ErrInvalidPayment
		}
		order.Status = entity.OrderAwaitingVerification
		queueNumber := int64(0)
		if order.PaidRp+applied >= order.TotalRp && order.ServiceType != entity.Reserve {
			if queueNumber, err = r.NextQueueNumber(tx, order.OperationalSessionID); err != nil {
				return err
			}
		}
		if _, err := order.ApplyVerifiedPayment(applied, queueNumber, now); err != nil {
			return err
		}
		if err := r.SavePayment(tx, entity.PaymentView{ID: randomToken(), OrderID: order.ID, Method: "qris", AmountRp: applied,
			ReceivedAt: now, VerifiedByID: actorID, VerifiedAt: now}); err != nil {
			return err
		}
		if order.Status == entity.OrderQueued {
			if err := r.SaveWorkRequirements(tx, workRequirements(*order)); err != nil {
				return err
			}
		}
		if err := r.SaveOrder(tx, *order); err != nil {
			return err
		}
		out.Refunds = []entity.RefundView{}
		if rest := refund.AmountRp - applied; rest > 0 {
			next := entity.RefundView{ID: randomToken(), OrderID: refund.OrderID, AmountRp: rest, Status: "pending_return",
				Reason: "sisa pembayaran setelah dialokasikan ke " + order.Code, CreatedBy: actorID, SourcePaymentID: refund.SourcePaymentID}
			if err := c.RefundRepository.SaveRefund(tx, next); err != nil {
				return err
			}
			out.Refunds = append(out.Refunds, next)
		}
		refund.AmountRp, refund.Status = applied, "allocated"
		if err := c.RefundRepository.UpdateRefund(tx, *refund); err != nil {
			return err
		}
		out.Refunds = append(out.Refunds, *refund)
		out.Order = *order
		return nil
	})
	if err != nil {
		return nil, c.fail(err, "Pengembalian tidak dapat dialokasikan")
	}
	return &out, nil
}
