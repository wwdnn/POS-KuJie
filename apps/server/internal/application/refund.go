package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var ErrInvalidRefund = errors.New("invalid refund completion")

type RefundRepository interface {
	LockRefund(context.Context, string) (*domain.Refund, error)
	LockCashAccount(context.Context, string) (*domain.CashAccount, error)
	SaveRefundDisbursement(context.Context, domain.RefundDisbursement) error
	SaveRefundCashMovement(context.Context, domain.CashMovement, string) error
	SaveCompletedRefund(context.Context, domain.Refund) error
}

type CompleteRefundCommand struct {
	DisbursementID string
	MovementID     string
	RefundID       string
	Method         string
	CashAccountID  string
	SessionID      string
	Reference      string
	ActorID        string
	ActorRole      string
	At             time.Time
}

type RefundService struct {
	transactions TransactionRunner
	repository   RefundRepository
}

func NewRefundService(transactions TransactionRunner, repository RefundRepository) *RefundService {
	return &RefundService{transactions: transactions, repository: repository}
}

func (s *RefundService) Complete(ctx context.Context, command CompleteRefundCommand) (result domain.Refund, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if command.DisbursementID == "" || command.RefundID == "" || command.ActorID == "" || (command.Method != "cash" && command.Method != "qris") || (command.Method == "qris" && command.Reference == "") {
			return ErrInvalidRefund
		}
		refund, err := s.repository.LockRefund(ctx, command.RefundID)
		if err != nil {
			return err
		}
		if refund.Status != "pending_return" || refund.MarkedDone || refund.AmountRp <= 0 {
			return ErrInvalidRefund
		}
		if command.Method == "cash" {
			if command.MovementID == "" || command.CashAccountID == "" {
				return ErrInvalidRefund
			}
			account, err := s.repository.LockCashAccount(ctx, command.CashAccountID)
			if err != nil {
				return err
			}
			if account.BalanceRp < refund.AmountRp {
				return ErrInsufficientCash
			}
		}
		disbursement := domain.RefundDisbursement{ID: command.DisbursementID, RefundID: refund.ID, Method: command.Method, AmountRp: refund.AmountRp, ActorID: command.ActorID, ActorRole: command.ActorRole, Reference: command.Reference, CreatedAt: command.At}
		if err := s.repository.SaveRefundDisbursement(ctx, disbursement); err != nil {
			return err
		}
		if command.Method == "cash" {
			movement := domain.CashMovement{ID: command.MovementID, AccountID: command.CashAccountID, SessionID: command.SessionID, Direction: "out", AmountRp: refund.AmountRp, Kind: "refund_cash", Reason: refund.Reason, RefID: command.DisbursementID, RecordedBy: command.ActorID, Role: command.ActorRole, OccurredAt: command.At, CreatedAt: command.At}
			if err := s.repository.SaveRefundCashMovement(ctx, movement, command.DisbursementID); err != nil {
				return err
			}
		}
		refund.Status = "done"
		refund.MarkedDone = true
		refund.DoneBy = command.ActorID
		refund.DoneAt = command.At
		refund.DoneMethod = command.Method
		refund.DoneRef = command.Reference
		if err := s.repository.SaveCompletedRefund(ctx, *refund); err != nil {
			return err
		}
		result = *refund
		return nil
	})
	return result, err
}
