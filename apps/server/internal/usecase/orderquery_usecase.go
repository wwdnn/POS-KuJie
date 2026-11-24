package usecase

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

var (
	errOrderNotFound   = errors.New("order not found")
	errAccessExpired   = errors.New("order access window expired")
	errReceiptNotReady = errors.New("receipt unavailable before payment is verified")
)

// OrderQueryUseCase serves every read path of orders. It takes no locks and never writes.
type OrderQueryUseCase struct {
	DB                   *gorm.DB
	Log                  *logrus.Logger
	Validate             *validator.Validate
	OrderQueryRepository *repository.OrderQueryRepository
	Branding             *BrandingUseCase
}

func NewOrderQueryUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate,
	r *repository.OrderQueryRepository, branding *BrandingUseCase) *OrderQueryUseCase {
	return &OrderQueryUseCase{DB: db, Log: logger, Validate: validate, OrderQueryRepository: r, Branding: branding}
}

func (c *OrderQueryUseCase) internal(err error, detail string) error {
	c.Log.WithError(err).Error(detail)
	return model.ProblemInternal("Kesalahan server", detail)
}

// read runs fn in one transaction so a view never mixes two states of one order.
func (c *OrderQueryUseCase) read(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return c.DB.WithContext(ctx).Transaction(fn)
}

// fill turns order rows into API orders, loading all lines and options of all
// of them in two more queries (not two per order): the queue lists hundreds at once.
func (c *OrderQueryUseCase) fill(tx *gorm.DB, rows []entity.Order) ([]*domain.Order, error) {
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	items, err := c.OrderQueryRepository.Items(tx, ids)
	if err != nil {
		return nil, err
	}
	options, err := c.OrderQueryRepository.Options(tx, ids)
	if err != nil {
		return nil, err
	}
	return converter.OrdersToDomain(rows, items, options), nil
}

// view is the order as the guest sees it: the order plus kitchen progress,
// refund summary and whether a receipt exists yet.
func (c *OrderQueryUseCase) view(tx *gorm.DB, order *domain.Order) (*model.CustomerOrderResponse, error) {
	v := &model.CustomerOrderResponse{Order: order}
	req, err := c.OrderQueryRepository.Requirements(tx, order.ID)
	if err != nil {
		return nil, err
	}
	v.Fulfillment = converter.ProgressToDomain(req)
	removed, err := c.OrderQueryRepository.RemovedItems(tx, order.ID)
	if err != nil {
		return nil, err
	}
	v.RemovedItems = converter.RemovedItemsToModel(removed)
	refunds, err := c.OrderQueryRepository.Refunds(tx, order.ID)
	if err != nil {
		return nil, err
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

// withPayment hides the QRIS while a reserve still waits for the kitchen (FR19):
// the guest is only asked to pay after confirmation.
func (c *OrderQueryUseCase) withPayment(ctx context.Context, v *model.CustomerOrderResponse) error {
	if v.Order != nil && v.Order.Status == domain.OrderAwaitingKitchen {
		return nil
	}
	merchant, _, ok, err := c.Branding.ActiveQRIS(ctx)
	if err != nil {
		return err
	}
	if ok {
		v.Instructions = &model.PaymentInstructions{MerchantName: merchant, QRURL: model.QRISImagePath}
	}
	return nil
}

// customerOrder: a missing order and another guest's order are the same answer.
func (c *OrderQueryUseCase) customerOrder(tx *gorm.DB, orderID, customerSessionID string, now time.Time) (*domain.Order, error) {
	e, err := c.OrderQueryRepository.Order(tx, orderID)
	if errors.Is(err, repository.ErrOrderNotFound) {
		return nil, errOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	if e.CustomerSessionID == nil || *e.CustomerSessionID != customerSessionID {
		return nil, errOrderNotFound
	}
	if e.AccessUntil != nil && now.After(*e.AccessUntil) {
		return nil, errAccessExpired
	}
	filled, err := c.fill(tx, []entity.Order{*e})
	if err != nil {
		return nil, err
	}
	return filled[0], nil
}

// CustomerOrder is one guest order with the same summaries as the list; any miss is 404.
func (c *OrderQueryUseCase) CustomerOrder(ctx context.Context, orderID, customerSessionID string, now time.Time) (*model.CustomerOrderResponse, error) {
	v, err := c.customerView(ctx, orderID, customerSessionID, now)
	if err != nil {
		if errors.Is(err, errOrderNotFound) || errors.Is(err, errAccessExpired) {
			return nil, model.ProblemOrderNotFound()
		}
		c.Log.WithError(err).Error("error reading customer order")
		return nil, model.ProblemOrderNotFound() // lama: segala galat baca menjadi 404
	}
	return v, nil
}

func (c *OrderQueryUseCase) customerView(ctx context.Context, orderID, customerSessionID string, now time.Time) (v *model.CustomerOrderResponse, err error) {
	err = c.read(ctx, func(tx *gorm.DB) error {
		order, err := c.customerOrder(tx, orderID, customerSessionID, now)
		if err != nil {
			return err
		}
		v, err = c.view(tx, order)
		return err
	})
	if err != nil {
		return nil, err
	}
	// Outside the transaction: ActiveQRIS takes its own pool connection, and holding one
	// while waiting for a second deadlocks the pool when every connection is busy.
	return v, c.withPayment(ctx, v)
}

// Submission lets a guest whose reply was lost ask "did my order go through?".
// Not found means nothing was stored, so sending again is safe.
func (c *OrderQueryUseCase) Submission(ctx context.Context, orderID, customerSessionID string, now time.Time) (*model.SubmissionResponse, error) {
	v, err := c.customerView(ctx, orderID, customerSessionID, now)
	switch {
	case err == nil:
		return &model.SubmissionResponse{State: "created", Order: v}, nil
	case errors.Is(err, errOrderNotFound):
		return &model.SubmissionResponse{State: "not_found"}, nil
	}
	return nil, model.ProblemOrderNotFound()
}

// CustomerOrders pages one guest's orders, newest first. It reads limit+1 rows
// to learn whether another page exists without a count query.
// ponytail: progress and refunds are read per order (at most 100 small indexed
// queries per page); batch them with IN if list latency ever shows up.
func (c *OrderQueryUseCase) CustomerOrders(ctx context.Context, customerSessionID string, after *model.Cursor, limit int) (out []*model.CustomerOrderResponse, next *model.Cursor, err error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	err = c.read(ctx, func(tx *gorm.DB) error {
		rows, err := c.OrderQueryRepository.ByCustomerSession(tx, customerSessionID, after, limit+1)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = &model.Cursor{At: rows[limit-1].CreatedAt, ID: rows[limit-1].ID}
		}
		out = make([]*model.CustomerOrderResponse, 0, len(rows))
		orders, err := c.fill(tx, rows)
		if err != nil {
			return err
		}
		for _, order := range orders {
			v, err := c.view(tx, order)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	if err == nil {
		// Outside the transaction, same reason as customerView.
		for _, v := range out {
			if err = c.withPayment(ctx, v); err != nil {
				break
			}
		}
	}
	if err != nil {
		return nil, nil, c.internal(err, "Pesanan tidak dapat dibaca.")
	}
	return out, next, nil
}

// Receipt is the proof of a lawful payment: only a fully verified order has one.
func (c *OrderQueryUseCase) Receipt(ctx context.Context, orderID, customerSessionID string, now time.Time) (*model.ReceiptResponse, error) {
	var out *model.ReceiptResponse
	err := c.read(ctx, func(tx *gorm.DB) error {
		order, err := c.customerOrder(tx, orderID, customerSessionID, now)
		if err != nil {
			return err
		}
		if order.Payment != domain.PaymentVerified {
			return errReceiptNotReady
		}
		pays, err := c.OrderQueryRepository.VerifiedPayments(tx, orderID)
		if err != nil {
			return err
		}
		out = &model.ReceiptResponse{Order: order, Payments: converter.PaymentsToDomain(pays)}
		return nil
	})
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, errReceiptNotReady):
		return nil, model.ProblemReceiptUnavailable()
	case errors.Is(err, errOrderNotFound), errors.Is(err, errAccessExpired):
		return nil, model.ProblemOrderNotFound()
	}
	return nil, c.internal(err, "Struk tidak dapat dibaca.")
}

// StaffOrders lists orders in one status (default awaiting_verification), queue order.
func (c *OrderQueryUseCase) StaffOrders(ctx context.Context, status string) (map[string]any, error) {
	if status == "" {
		status = string(domain.OrderAwaitingVerification)
	}
	var out []*domain.Order
	err := c.read(ctx, func(tx *gorm.DB) error {
		rows, err := c.OrderQueryRepository.ByStatus(tx, status)
		if err != nil {
			return err
		}
		out, err = c.fill(tx, rows)
		return err
	})
	if err != nil {
		return nil, c.internal(err, "Pesanan tidak dapat dibaca.")
	}
	return map[string]any{"items": out}, nil
}

// StaffOrderByCode is the counter lookup: no session cookie, so no access window.
func (c *OrderQueryUseCase) StaffOrderByCode(ctx context.Context, code string) (*model.StaffOrderResponse, error) {
	var out *model.StaffOrderResponse
	err := c.read(ctx, func(tx *gorm.DB) error {
		e, err := c.OrderQueryRepository.OrderByCode(tx, code)
		if err != nil {
			return err
		}
		removed, err := c.OrderQueryRepository.RemovedItems(tx, e.ID)
		if err != nil {
			return err
		}
		filled, err := c.fill(tx, []entity.Order{*e})
		if err != nil {
			return err
		}
		out = &model.StaffOrderResponse{Order: filled[0], RemovedItems: converter.RemovedItemsToModel(removed)}
		return nil
	})
	if err != nil { // lama: segala galat menjadi 404
		return nil, model.ProblemStaffOrderNotFound()
	}
	return out, nil
}

// Progress reports how much of each work group is produced and handed over.
func (c *OrderQueryUseCase) Progress(ctx context.Context, orderID string) (map[string]any, error) {
	req, err := c.OrderQueryRepository.Requirements(c.DB.WithContext(ctx), orderID)
	if err != nil {
		return nil, c.internal(err, "Progres tidak dapat dibaca.")
	}
	return map[string]any{"items": converter.ProgressToDomain(req)}, nil
}

// PaperNumber lets the phone check a paper number online before writing a note (FR97).
func (c *OrderQueryUseCase) PaperNumber(ctx context.Context, code string) (map[string]any, error) {
	used, err := c.OrderQueryRepository.PaperNumberUsed(c.DB.WithContext(ctx), code)
	if err != nil {
		return nil, c.internal(err, "Nomor kertas tidak dapat diperiksa.")
	}
	return map[string]any{"code": strings.TrimSpace(code), "used": used}, nil
}

// Transactions pages paid orders newest first (limit+1 read, no count query).
func (c *OrderQueryUseCase) Transactions(ctx context.Context, filter model.TransactionFilter, after *model.Cursor, limit int) ([]model.TransactionRow, *model.Cursor, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := c.OrderQueryRepository.Transactions(c.DB.WithContext(ctx), filter, after, limit+1)
	if err != nil {
		return nil, nil, c.internal(err, "Riwayat tidak dapat dibaca.")
	}
	var next *model.Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		next = &model.Cursor{At: rows[limit-1].CreatedAt, ID: rows[limit-1].OrderID}
	}
	return converter.TransactionsToModel(rows), next, nil
}

// Unsettled lists the orders that block closing the shift.
func (c *OrderQueryUseCase) Unsettled(ctx context.Context, sessionID string) (out []*domain.Order, err error) {
	err = c.read(ctx, func(tx *gorm.DB) error {
		rows, err := c.OrderQueryRepository.Unsettled(tx, sessionID)
		if err != nil {
			return err
		}
		out, err = c.fill(tx, rows)
		return err
	})
	if err != nil {
		return nil, c.internal(err, "Penghalang closing tidak dapat dibaca.")
	}
	return out, nil
}

func (c *OrderQueryUseCase) UntakenReserves(ctx context.Context, sessionID string) (out []*domain.Order, err error) {
	err = c.read(ctx, func(tx *gorm.DB) error {
		rows, err := c.OrderQueryRepository.UntakenReserves(tx, sessionID)
		if err != nil {
			return err
		}
		out, err = c.fill(tx, rows)
		return err
	})
	if err != nil {
		return nil, c.internal(err, "Reserve tidak dapat dibaca.")
	}
	return out, nil
}
