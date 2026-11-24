package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// accessDuration is how long a guest may still open a paid order's status page.
const accessDuration = 5 * time.Hour

// PaymentUseCase: guest payment claim and cashier QRIS verification.
type PaymentUseCase struct {
	DB                *gorm.DB
	Log               *logrus.Logger
	Validate          *validator.Validate
	PaymentRepository *repository.PaymentRepository
	Refunds           *RefundUseCase
	Query             *OrderQueryUseCase
}

func NewPaymentUseCase(db *gorm.DB, log *logrus.Logger, v *validator.Validate, r *repository.PaymentRepository,
	refunds *RefundUseCase, query *OrderQueryUseCase) *PaymentUseCase {
	return &PaymentUseCase{DB: db, Log: log, Validate: v, PaymentRepository: r, Refunds: refunds, Query: query}
}

// ClaimPaid is the guest pressing "I have paid": it only moves the order into the
// verification queue. A claim after the checkout deadline expires the order instead.
// The expiry is a write that must survive the error return, so it is committed
// first and reported after.
func (c *PaymentUseCase) ClaimPaid(ctx context.Context, orderID, customerSessionID string, now time.Time) (*entity.OrderView, error) {
	if _, err := c.Query.CustomerOrder(ctx, orderID, customerSessionID, now); err != nil {
		return nil, err // 404 for unknown, foreign or expired-access orders
	}
	var result entity.OrderView
	expired := false
	err := c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		order, err := c.PaymentRepository.LockOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Status == entity.OrderAwaitingVerification { // double tap, not an error
			result = *order
			return nil
		}
		if order.Status != entity.OrderAwaitingPayment {
			return model.ErrNotAwaitingClaim
		}
		if !order.Checkout.DeadlineAt.IsZero() && now.After(order.Checkout.DeadlineAt) {
			version, err := c.PaymentRepository.MarkExpired(tx, orderID, now.Add(accessDuration), order.Version)
			if err != nil {
				return err
			}
			order.Status, order.AccessUntil, order.Version = entity.OrderExpired, now.Add(accessDuration), version
			result, expired = *order, true
			return nil
		}
		version, err := c.PaymentRepository.MarkAwaitingVerification(tx, orderID, order.Version)
		if err != nil {
			return err
		}
		order.Status, order.Version = entity.OrderAwaitingVerification, version
		result = *order
		return nil
	})
	switch {
	case err == nil && expired:
		return nil, model.ProblemPaymentWindowExpired()
	case err == nil:
		return &result, nil
	case errors.Is(err, model.ErrNotAwaitingClaim):
		return nil, model.ProblemClaimInvalid()
	}
	return nil, model.ProblemInvalidInput("Klaim tidak dapat diproses.")
}

type VerifyQRISCommand struct {
	PaymentID, RefundID, OrderID, ActorID string
	ProviderReference                     string
	ReceivingAccountKey                   string
	AmountRp                              int64
	ReceivedAt, VerifiedAt                time.Time
}

// VerifyQRIS records bank money for an order: unique bank reference, counter-window expiry,
// overpayment as refund, work requirements on first queueing. Lock order: order row, then
// shift row (queue number): same as before, so no deadlock.
func (c *PaymentUseCase) VerifyQRIS(ctx context.Context, id string, req *model.VerifyQRISRequest, actorID string, now time.Time) (*model.VerifyQRISResponse, error) {
	if req.ProviderReference == "" || req.AmountRp <= 0 {
		return nil, model.ProblemVerifyInput()
	}
	if req.ReceivedAt.IsZero() {
		req.ReceivedAt = now
	}
	// Cashiers read the code off the printed slip: accept the internal id or that code.
	orderID := id
	if _, err := c.Query.OrderQueryRepository.Order(c.DB.WithContext(ctx), id); err != nil {
		if byCode, codeErr := c.Query.OrderQueryRepository.OrderByCode(c.DB.WithContext(ctx), id); codeErr == nil {
			orderID = byCode.ID
		}
	}
	cmd := VerifyQRISCommand{PaymentID: randomToken(), RefundID: randomToken(), OrderID: orderID, ActorID: actorID,
		ProviderReference: req.ProviderReference, ReceivingAccountKey: req.ReceivingAccountKey,
		AmountRp: req.AmountRp, ReceivedAt: req.ReceivedAt, VerifiedAt: now}
	var out model.VerifyQRISResponse
	expired := false
	err := c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		out, expired, err = c.verify(tx, cmd)
		return err
	})
	switch {
	case err == nil && expired:
		return nil, model.ProblemCheckoutExpiredStaff()
	case err == nil:
		return &out, nil
	case errors.Is(err, model.ErrOrderNotFound):
		return nil, model.NewProblem(404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia.")
	case errors.Is(err, model.ErrPaymentReferenceUsed):
		return nil, model.ProblemVerifyFailed("Referensi ini sudah dipakai pesanan lain.")
	}
	c.Log.WithError(err).Warn("verify qris failed")
	return nil, model.ProblemVerifyFailed("Verifikasi tidak dapat dilakukan untuk pesanan ini.")
}

func (c *PaymentUseCase) verify(tx *gorm.DB, cmd VerifyQRISCommand) (out model.VerifyQRISResponse, expired bool, err error) {
	r := c.PaymentRepository
	order, err := r.LockOrder(tx, cmd.OrderID)
	if err != nil {
		return out, false, err
	}
	// A POS QRIS sale has no guest to press "I have paid": the cashier seeing the money is the
	// claim. Past its 15 minute window the order expires; the money goes via late payment.
	if order.Source == "counter" && order.Status == entity.OrderAwaitingPayment && !order.Checkout.DeadlineAt.IsZero() {
		if cmd.VerifiedAt.After(order.Checkout.DeadlineAt) {
			order.Status, order.AccessUntil = entity.OrderExpired, cmd.VerifiedAt.Add(accessDuration)
			order.Version++
			// Committed here, reported by the caller: the commit must not roll back.
			return out, true, r.SaveOrder(tx, *order)
		}
		order.Status = entity.OrderAwaitingVerification
	}
	owner, err := r.ReferenceOwner(tx, cmd.ProviderReference)
	if err != nil {
		return out, false, err
	}
	if owner != "" { // bank reference is used once, also by the same order
		return out, false, model.ErrPaymentReferenceUsed
	}
	// "payment not found" orders cannot be verified again: later money is a late payment.
	if order.Payment == entity.PaymentNotFound {
		return out, false, entity.ErrOrderNotAwaitingVerification
	}
	wasQueued := order.Status == entity.OrderQueued
	queueNumber := int64(0)
	if order.PaidRp+cmd.AmountRp >= order.TotalRp && order.ServiceType != entity.Reserve && !wasQueued {
		if queueNumber, err = r.NextQueueNumber(tx, order.OperationalSessionID); err != nil {
			return out, false, err
		}
	}
	refundRp, err := order.ApplyVerifiedPayment(cmd.AmountRp, queueNumber, cmd.VerifiedAt)
	if err != nil {
		return out, false, err
	}
	payment := entity.PaymentView{ID: cmd.PaymentID, OrderID: order.ID, Method: "qris", AmountRp: cmd.AmountRp,
		ProviderReference: cmd.ProviderReference, ReceivingAccountKey: cmd.ReceivingAccountKey, ReceivedAt: cmd.ReceivedAt,
		VerifiedByID: cmd.ActorID, VerifiedAt: cmd.VerifiedAt}
	if err := r.SavePayment(tx, payment); err != nil {
		return out, false, err
	}
	if order.Status == entity.OrderQueued && !wasQueued {
		if err := r.SaveWorkRequirements(tx, workRequirements(*order)); err != nil {
			return out, false, err
		}
	}
	out.Refunds = []entity.RefundView{}
	if refundRp > 0 {
		f := entity.RefundView{ID: cmd.RefundID, OrderID: order.ID, AmountRp: refundRp, Reason: "kelebihan pembayaran QRIS",
			Status: "pending_return", CreatedBy: cmd.ActorID, SourcePaymentID: payment.ID}
		if err := c.Refunds.SaveRefund(tx, f); err != nil {
			return out, false, err
		}
		out.Refunds = append(out.Refunds, f)
	}
	if err := r.SaveOrder(tx, *order); err != nil {
		return out, false, err
	}
	if wasQueued && order.Payment == entity.PaymentVerified {
		done, err := r.CompleteIfDelivered(tx, order.ID, cmd.VerifiedAt, cmd.VerifiedAt.Add(accessDuration))
		if err != nil {
			return out, false, err
		}
		if done {
			order.Status, order.Version = entity.OrderCompleted, order.Version+1
		}
	}
	// The previous response never carried the table object nor the derived label flag
	// (its order read did not load them); keep the body shape identical.
	order.Table, order.CustomerLabelMissing = nil, false
	out.Order = *order
	return out, false, nil
}

func (c *PaymentUseCase) ReleaseReserve(tx *gorm.DB, orderID string, expectedVersion int64) (*entity.OrderView, error) {
	o, err := c.PaymentRepository.LockOrder(tx, orderID)
	if err != nil {
		return nil, err
	}
	if o.ServiceType == entity.Reserve && o.Status == entity.OrderQueued {
		return o, nil
	}
	if o.ServiceType != entity.Reserve || o.Status != entity.OrderReservePaid {
		return nil, model.ErrNotReserve
	}
	if o.Version != expectedVersion {
		return nil, model.ErrVersionConflict
	}
	o.QueueNumber, err = c.PaymentRepository.NextQueueNumber(tx, o.OperationalSessionID)
	if err != nil {
		return nil, err
	}
	o.Status, o.Version = entity.OrderQueued, o.Version+1
	if err := c.PaymentRepository.SaveWorkRequirements(tx, workRequirements(*o)); err != nil {
		return nil, err
	}
	if err := c.PaymentRepository.SaveOrder(tx, *o); err != nil {
		return nil, err
	}
	return o, nil
}

func workRequirements(order entity.OrderView) []entity.WorkRequirementView {
	quantities := map[string]int64{}
	for _, item := range order.Items {
		quantities[item.WorkGroupID] += int64(item.Quantity)
	}
	out := make([]entity.WorkRequirementView, 0, len(quantities))
	for groupID, q := range quantities {
		out = append(out, entity.WorkRequirementView{ID: order.ID + "/" + groupID, OrderID: order.ID, GroupID: groupID,
			Status: "pending", RequiredQuantity: q, Version: 1})
	}
	return out
}
