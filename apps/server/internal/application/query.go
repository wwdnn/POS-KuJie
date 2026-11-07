package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

// ErrAccessExpired means the order exists but its read window has closed.
var (
	ErrAccessExpired = errors.New("order access window expired")
	ErrOrderNotFound = errors.New("order not found")
)

// QueryRepository serves the read paths the staff and customer screens need.
// Reads are grouped apart from the write use cases because they take no locks
// and must never be tempted to mutate: a kitchen screen refreshing every few
// seconds should not be able to move money.
type QueryRepository interface {
	Order(ctx context.Context, orderID string) (*domain.Order, error)
	OrderByCode(ctx context.Context, code string) (*domain.Order, error)
	OrdersByStatus(ctx context.Context, status domain.OrderStatus) ([]*domain.Order, error)
	OrdersByCustomerSession(ctx context.Context, customerSessionID string) ([]*domain.Order, error)
	PaymentsForOperationalSession(ctx context.Context, sessionID string) ([]domain.Payment, error)
	RefundsForOperationalSession(ctx context.Context, sessionID string) ([]domain.Refund, error)
	RefundsForOrder(ctx context.Context, orderID string) ([]domain.Refund, error)
	UnsettledOrders(ctx context.Context, sessionID string) ([]*domain.Order, error)
	RequirementsForOrder(ctx context.Context, orderID string) ([]domain.WorkRequirement, error)
}

type QueryService struct {
	transactions TransactionRunner
	repository   QueryRepository
}

func NewQueryService(transactions TransactionRunner, repository QueryRepository) *QueryService {
	return &QueryService{transactions: transactions, repository: repository}
}

// Order returns the order only while its access window is still open. The
// window exists so a stranger who later scans the same table cannot read a
// previous guest's receipt.
func (s *QueryService) Order(ctx context.Context, orderID string, now time.Time) (result *domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.Order(ctx, orderID)
		if err != nil {
			return err
		}
		if !order.AccessUntil.IsZero() && now.After(order.AccessUntil) {
			return ErrAccessExpired
		}
		result = order
		return nil
	})
	return result, err
}

// OrderByCode is the counter lookup: a guest reads the printed code aloud and
// the cashier finds the order without a session cookie, so no access window
// applies here.
func (s *QueryService) OrderByCode(ctx context.Context, code string) (result *domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.OrderByCode(ctx, code)
		if err != nil {
			return err
		}
		result = order
		return nil
	})
	return result, err
}

func (s *QueryService) OrdersByStatus(ctx context.Context, status domain.OrderStatus) (result []*domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		orders, err := s.repository.OrdersByStatus(ctx, status)
		if err != nil {
			return err
		}
		result = orders
		return nil
	})
	return result, err
}

func (s *QueryService) OrdersByCustomerSession(ctx context.Context, customerSessionID string) (result []*domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		orders, err := s.repository.OrdersByCustomerSession(ctx, customerSessionID)
		if err != nil {
			return err
		}
		result = orders
		return nil
	})
	return result, err
}

// PaymentsForOperationalSession and RefundsForOperationalSession back the
// closing report, so they must be read in one transaction: a payment verified
// between two separate queries would otherwise show up as money received with
// no matching refund, or the reverse.
func (s *QueryService) SessionMoney(ctx context.Context, sessionID string) (payments []domain.Payment, refunds []domain.Refund, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		p, err := s.repository.PaymentsForOperationalSession(ctx, sessionID)
		if err != nil {
			return err
		}
		r, err := s.repository.RefundsForOperationalSession(ctx, sessionID)
		if err != nil {
			return err
		}
		payments, refunds = p, r
		return nil
	})
	return payments, refunds, err
}

// UnsettledOrders lists what still blocks closing: orders whose money has not
// landed yet. Closing over them would file a shift report that contradicts the
// drawer the next morning.
func (s *QueryService) UnsettledOrders(ctx context.Context, sessionID string) (result []*domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.UnsettledOrders(ctx, sessionID)
		return err
	})
	return result, err
}

func (s *QueryService) RefundsForOrder(ctx context.Context, orderID string) (result []domain.Refund, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		refunds, err := s.repository.RefundsForOrder(ctx, orderID)
		if err != nil {
			return err
		}
		result = refunds
		return nil
	})
	return result, err
}

// Progress reports how much of each work group is produced and handed over.
func (s *QueryService) Progress(ctx context.Context, orderID string) (result []domain.WorkProgress, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		requirements, err := s.repository.RequirementsForOrder(ctx, orderID)
		if err != nil {
			return err
		}
		result = make([]domain.WorkProgress, 0, len(requirements))
		for _, requirement := range requirements {
			result = append(result, domain.WorkProgress{
				OrderID:      requirement.OrderID,
				GroupID:      requirement.GroupID,
				ProducedQty:  requirement.CompletedQuantity,
				DeliveredQty: requirement.DeliveredQuantity,
				Version:      requirement.Version,
			})
		}
		return nil
	})
	return result, err
}
