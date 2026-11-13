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
	OrdersByCustomerSession(ctx context.Context, customerSessionID string, after *Cursor, limit int) ([]*domain.Order, error)
	Transactions(ctx context.Context, filter TransactionFilter, after *Cursor, limit int) ([]TransactionRow, error)
	PaymentsForOrder(ctx context.Context, orderID string) ([]domain.Payment, error)
	PaymentsForOperationalSession(ctx context.Context, sessionID string) ([]domain.Payment, error)
	RefundsForOperationalSession(ctx context.Context, sessionID string) ([]domain.Refund, error)
	RefundsForOrder(ctx context.Context, orderID string) ([]domain.Refund, error)
	UnsettledOrders(ctx context.Context, sessionID string) ([]*domain.Order, error)
	UntakenReserves(ctx context.Context, sessionID string) ([]*domain.Order, error)
	RequirementsForOrder(ctx context.Context, orderID string) ([]domain.WorkRequirement, error)
	RemovedItems(ctx context.Context, orderID string) ([]RemovedItem, error)
}

// RemovedItem is a reserve line the kitchen declared unavailable (FR20).
type RemovedItem struct {
	ID           string `json:"id"`
	NameSnapshot string `json:"name_snapshot"`
	Quantity     int    `json:"quantity"`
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

// StaffOrderView is the counter lookup: the order plus removed_items, always an array.
type StaffOrderView struct {
	*domain.Order
	RemovedItems []RemovedItem `json:"removed_items"`
}

func (s *QueryService) StaffOrderByCode(ctx context.Context, code string) (result *StaffOrderView, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.OrderByCode(ctx, code)
		if err != nil || order == nil {
			return err
		}
		removed, err := s.repository.RemovedItems(ctx, order.ID)
		if err != nil {
			return err
		}
		result = &StaffOrderView{Order: order, RemovedItems: removed}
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
// UntakenReserves feeds the closing screen: paid reserves still waiting to be
// picked up. Each needs a decision before the shift can close.
func (s *QueryService) UntakenReserves(ctx context.Context, sessionID string) (result []*domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.UntakenReserves(ctx, sessionID)
		return err
	})
	return result, err
}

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
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) (err error) {
		result, err = s.progressIn(ctx, orderID)
		return err
	})
	return result, err
}

func (s *QueryService) progressIn(ctx context.Context, orderID string) ([]domain.WorkProgress, error) {
	requirements, err := s.repository.RequirementsForOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	result := make([]domain.WorkProgress, 0, len(requirements))
	for _, requirement := range requirements {
		result = append(result, domain.WorkProgress{
			OrderID:      requirement.OrderID,
			GroupID:      requirement.GroupID,
			ProducedQty:  requirement.CompletedQuantity,
			DeliveredQty: requirement.DeliveredQuantity,
			RequiredQty:  requirement.RequiredQuantity,
			Version:      requirement.Version,
		})
	}
	return result, nil
}

// RefundSummary tells the guest what they are owed without exposing staff
// notes: the total promised, what was already handed back, and what is open.
type RefundSummary struct {
	Status    string `json:"status"` // none | pending | done
	TotalRp   int64  `json:"total_rp"`
	PaidRp    int64  `json:"paid_rp"`
	PendingRp int64  `json:"pending_rp"`
}

// CustomerOrderView is the order as the guest sees it: the order itself plus
// kitchen progress, refund summary, and whether a receipt exists yet.
type CustomerOrderView struct {
	*domain.Order
	Fulfillment []domain.WorkProgress `json:"fulfillment"`
	Refund      RefundSummary         `json:"refund"`
	Receipt     struct {
		Available bool   `json:"available"`
		URL       string `json:"url,omitempty"`
	} `json:"receipt"`
	// RemovedItems is always an array, empty unless reserve.confirm dropped lines.
	RemovedItems []RemovedItem `json:"removed_items"`
}

func (s *QueryService) view(ctx context.Context, order *domain.Order) (CustomerOrderView, error) {
	v := CustomerOrderView{Order: order}
	progress, err := s.progressIn(ctx, order.ID)
	if err != nil {
		return v, err
	}
	v.Fulfillment = progress
	if v.RemovedItems, err = s.repository.RemovedItems(ctx, order.ID); err != nil {
		return v, err
	}
	refunds, err := s.repository.RefundsForOrder(ctx, order.ID)
	if err != nil {
		return v, err
	}
	v.Refund.Status = "none"
	for _, refund := range refunds {
		v.Refund.TotalRp += refund.AmountRp
		if refund.Status == "done" || refund.Status == "allocated" {
			v.Refund.PaidRp += refund.AmountRp
		}
	}
	v.Refund.PendingRp = v.Refund.TotalRp - v.Refund.PaidRp
	switch {
	case v.Refund.PendingRp > 0:
		v.Refund.Status = "pending"
	case v.Refund.TotalRp > 0:
		v.Refund.Status = "done"
	}
	if order.Payment == domain.PaymentVerified {
		v.Receipt.Available = true
		v.Receipt.URL = "/api/v1/customer/orders/" + order.ID + "/receipt"
	}
	return v, nil
}

// CustomerOrders pages one guest's orders, newest first. It reads limit+1 rows
// to learn whether another page exists without a count query.
// ponytail: progress and refunds are read per order (at most 100 small indexed
// queries per page); batch them with ANY($1) if list latency ever shows up.
func (s *QueryService) CustomerOrders(ctx context.Context, customerSessionID string, after *Cursor, limit int) (result []CustomerOrderView, next *Cursor, err error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		orders, err := s.repository.OrdersByCustomerSession(ctx, customerSessionID, after, limit+1)
		if err != nil {
			return err
		}
		if len(orders) > limit {
			orders = orders[:limit]
			next = &Cursor{At: orders[limit-1].CreatedAt, ID: orders[limit-1].ID}
		}
		result = make([]CustomerOrderView, 0, len(orders))
		for _, order := range orders {
			v, err := s.view(ctx, order)
			if err != nil {
				return err
			}
			result = append(result, v)
		}
		return nil
	})
	return result, next, err
}

// CustomerOrder is one guest order with the same summaries as the list. A
// missing order and another guest's order are the same answer.
func (s *QueryService) CustomerOrder(ctx context.Context, orderID, customerSessionID string, now time.Time) (result CustomerOrderView, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.Order(ctx, orderID)
		if err != nil {
			return err
		}
		if order.CustomerSessionID != customerSessionID {
			return ErrOrderNotFound
		}
		if !order.AccessUntil.IsZero() && now.After(order.AccessUntil) {
			return ErrAccessExpired
		}
		result, err = s.view(ctx, order)
		return err
	})
	return result, err
}

// Receipt is the proof of a lawful payment: only a fully verified order has one.
type Receipt struct {
	Order    *domain.Order    `json:"order"`
	Payments []domain.Payment `json:"payments"`
}

var ErrReceiptUnavailable = errors.New("receipt unavailable before payment is verified")

func (s *QueryService) Receipt(ctx context.Context, orderID, customerSessionID string, now time.Time) (result Receipt, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.Order(ctx, orderID)
		if err != nil {
			return err
		}
		if order.CustomerSessionID != customerSessionID {
			return ErrOrderNotFound
		}
		if !order.AccessUntil.IsZero() && now.After(order.AccessUntil) {
			return ErrAccessExpired
		}
		if order.Payment != domain.PaymentVerified {
			return ErrReceiptUnavailable
		}
		payments, err := s.repository.PaymentsForOrder(ctx, orderID)
		if err != nil {
			return err
		}
		result = Receipt{Order: order, Payments: payments}
		return nil
	})
	return result, err
}

// TransactionRow is one line of the staff Riwayat list: an order that took money.
type TransactionRow struct {
	OrderID         string    `json:"order_id"`
	Code            string    `json:"order_code"`
	Table           string    `json:"table_name"`
	CustomerLabel   string    `json:"customer_label"`
	QueueNumber     int64     `json:"queue_number"`
	ServiceType     string    `json:"service_type"`
	Status          string    `json:"order_status"`
	Method          string    `json:"method"`
	TotalRp         int64     `json:"total_rp"`
	RefundPendingRp int64     `json:"refund_pending_rp"`
	RefundDoneRp    int64     `json:"refund_done_rp"`
	CreatedAt       time.Time `json:"created_at"`
}

// TransactionFilter narrows the list: Search matches code, table name, or customer label,
// RefundPending keeps only orders with money still owed back.
type TransactionFilter struct {
	Search        string
	RefundPending bool
}

// Transactions pages paid orders newest first. It reads limit+1 rows to learn
// whether another page exists without a count query.
func (s *QueryService) Transactions(ctx context.Context, filter TransactionFilter, after *Cursor, limit int) (rows []TransactionRow, next *Cursor, err error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		rows, err = s.repository.Transactions(ctx, filter, after, limit+1)
		if err == nil && len(rows) > limit {
			rows = rows[:limit]
			next = &Cursor{At: rows[limit-1].CreatedAt, ID: rows[limit-1].OrderID}
		}
		return err
	})
	return rows, next, err
}
