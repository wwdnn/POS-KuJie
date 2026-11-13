package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrOrderingClosed    = errors.New("ordering closed")
	ErrActiveUnpaidOrder = errors.New("active unpaid order")
	ErrRepriceRequired   = errors.New("reprice required")
	ErrMenuUnavailable   = errors.New("menu unavailable")
	ErrInvalidOrder      = errors.New("invalid order")
	// ErrIdempotencyConflict: same key, different request content.
	ErrIdempotencyConflict = errors.New("idempotency key reused with different request")
)

// InvalidOrderError is ErrInvalidOrder plus a guest-safe reason. Field and Code
// (both optional) name what is wrong for per-field client messages.
type InvalidOrderError struct{ Detail, Field, Code string }

func (e InvalidOrderError) Error() string        { return "invalid order: " + e.Detail }
func (e InvalidOrderError) Is(target error) bool { return target == ErrInvalidOrder }

// InvalidOrder builds an ErrInvalidOrder that carries a message safe to show.
func InvalidOrder(detail string) error { return InvalidOrderError{Detail: detail} }

// InvalidOrderField is InvalidOrder pinned to a request field and error code.
func InvalidOrderField(field, code, detail string) error {
	return InvalidOrderError{Detail: detail, Field: field, Code: code}
}

// ItemUnavailableError is ErrMenuUnavailable for line Index of the request.
type ItemUnavailableError struct{ Index int }

func (e ItemUnavailableError) Error() string        { return "menu unavailable" }
func (e ItemUnavailableError) Is(target error) bool { return target == ErrMenuUnavailable }

type OrderRepository interface {
	LockOpenSession(context.Context) (domain.OperationalSession, error)
	LockCustomerSession(context.Context, string) (string, error)
	ActiveUnpaidOrder(context.Context, string) (string, error)
	ExistingOrder(context.Context, string, string) (*domain.Order, error)
	Menu(context.Context, string) (*domain.MenuItem, error)
	Option(context.Context, string, string) (*domain.OrderOption, error)
	ValidateOptionSelection(context.Context, string, map[string]int) error
	NextOrderCode(context.Context) (string, error)
	SaveOrder(context.Context, domain.Order) error
	TakeawayFee(context.Context) (int64, error)
}

type CreateOrderItem struct {
	ItemID    string
	MenuID    string
	Quantity  int
	Notes     string
	OptionIDs []string
}

type CreateOrderCommand struct {
	OrderID           string
	CustomerSessionID string
	ServiceType       domain.ServiceType
	AcceptedTotalRp   int64
	Items             []CreateOrderItem
	Now               time.Time
	// RequestHash fingerprints the guest's basket for the retry check.
	RequestHash []byte
}

type OrderService struct {
	transactions TransactionRunner
	repository   OrderRepository
}

func NewOrderService(transactions TransactionRunner, repository OrderRepository) *OrderService {
	return &OrderService{transactions: transactions, repository: repository}
}

func (s *OrderService) Create(ctx context.Context, command CreateOrderCommand) (result domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		// Sesi meja hanya dine_in/takeaway; sesi reserve (tanpa meja) hanya reserve (FR84).
		switch {
		case command.OrderID == "" || command.CustomerSessionID == "":
			return ErrInvalidOrder
		case len(command.Items) == 0:
			return InvalidOrderField("items", "ITEMS_EMPTY", "Pesanan harus berisi minimal satu menu.")
		case command.ServiceType != domain.DineIn && command.ServiceType != domain.Takeaway && command.ServiceType != domain.Reserve:
			return InvalidOrderField("service_type", "SERVICE_TYPE_INVALID", "Jenis layanan harus dine_in, takeaway, atau reserve.")
		}
		if existing, err := s.repository.ExistingOrder(ctx, command.OrderID, command.CustomerSessionID); err != nil {
			return err
		} else if existing != nil {
			return replay(existing, command, &result)
		}
		session, err := s.repository.LockOpenSession(ctx)
		if err != nil {
			return err
		}
		if session.Status != domain.ActiveAccepting {
			return ErrOrderingClosed
		}
		tableID, err := s.repository.LockCustomerSession(ctx, command.CustomerSessionID)
		if err != nil {
			return err
		}
		if (tableID == "") != (command.ServiceType == domain.Reserve) {
			return InvalidOrderField("service_type", "SERVICE_TYPE_MISMATCH", "Jenis layanan tidak cocok dengan jalur masuk (QR meja atau tautan reserve).")
		}
		// Two tabs sending the same key at once: the loser waited on the lock
		// above, so the winner's order is visible now and is returned as a retry.
		if existing, err := s.repository.ExistingOrder(ctx, command.OrderID, command.CustomerSessionID); err != nil {
			return err
		} else if existing != nil {
			return replay(existing, command, &result)
		}
		if unpaid, err := s.repository.ActiveUnpaidOrder(ctx, command.CustomerSessionID); err != nil {
			return err
		} else if unpaid != "" {
			return ErrActiveUnpaidOrder
		}
		order := domain.Order{ID: command.OrderID, CustomerSessionID: command.CustomerSessionID, OperationalSessionID: session.ID, ServiceType: command.ServiceType, Status: domain.OrderAwaitingPayment, Payment: domain.PaymentUnpaid, Version: 1, SubmissionHash: command.RequestHash}
		if tableID != "" {
			order.Table = &domain.Table{ID: tableID}
		}
		if command.ServiceType == domain.Takeaway {
			if order.TakeawayFeeRp, err = s.repository.TakeawayFee(ctx); err != nil {
				return err
			}
		}
		order.TotalRp = order.TakeawayFeeRp
		for index, requested := range command.Items {
			field := fmt.Sprintf("items[%d].", index)
			menu, err := s.repository.Menu(ctx, requested.MenuID)
			if err != nil {
				return err
			}
			if menu == nil || !menu.Active || !menu.Available {
				return ItemUnavailableError{index}
			}
			if requested.Quantity <= 0 || requested.Quantity > domain.MaxItemQuantity {
				return InvalidOrderField(field+"quantity", "QUANTITY_INVALID", fmt.Sprintf("Jumlah per menu harus 1 sampai %d.", domain.MaxItemQuantity))
			}
			if utf8.RuneCountInString(requested.Notes) > domain.MaxItemNotes {
				return InvalidOrderField(field+"notes", "NOTES_TOO_LONG", fmt.Sprintf("Catatan maksimal %d karakter.", domain.MaxItemNotes))
			}
			if requested.ItemID == "" {
				return ErrInvalidOrder
			}
			item := domain.OrderItem{ItemID: requested.ItemID, MenuID: menu.ID, Name: menu.Name, WorkGroupID: menu.WorkGroupID, Quantity: requested.Quantity, Notes: requested.Notes, UnitPriceRp: menu.PriceRp, Options: []domain.OrderOption{}}
			selection := map[string]int{}
			seenOptions := map[string]bool{}
			for _, optionID := range requested.OptionIDs {
				if seenOptions[optionID] {
					return InvalidOrderField(field+"option_ids", "OPTION_DUPLICATE", "Opsi yang sama dipilih lebih dari sekali.")
				}
				seenOptions[optionID] = true
				option, err := s.repository.Option(ctx, menu.ID, optionID)
				if err != nil {
					return err
				}
				if option == nil {
					return InvalidOrderField(field+"option_ids", "OPTION_UNKNOWN", "Ada opsi yang tidak dikenal untuk menu ini.")
				}
				selection[option.GroupID]++
				item.Options = append(item.Options, *option)
				item.UnitPriceRp += option.PriceRp
			}
			if err := s.repository.ValidateOptionSelection(ctx, menu.ID, selection); err != nil {
				var invalid InvalidOrderError
				if errors.As(err, &invalid) && invalid.Field == "" {
					return InvalidOrderField(field+"option_ids", "OPTION_SELECTION_INVALID", invalid.Detail)
				}
				return err
			}
			item.LineTotalRp = item.UnitPriceRp * int64(item.Quantity)
			order.TotalRp += item.LineTotalRp
			order.Items = append(order.Items, item)
		}
		if order.TotalRp != command.AcceptedTotalRp {
			return ErrRepriceRequired
		}
		order.RemainingDueRp = order.TotalRp
		order.Code, err = s.repository.NextOrderCode(ctx)
		if err != nil {
			return err
		}
		now := command.Now.UTC()
		order.AccessUntil = now.Add(5 * time.Hour)
		if command.ServiceType == domain.Reserve {
			// FR19: no payment window until the kitchen confirms (ConfirmReserve starts it).
			order.Status = domain.OrderAwaitingKitchen
		} else {
			order.Checkout = domain.Checkout{Activated: true, StartedAt: now, DeadlineAt: now.Add(15 * time.Minute)}
		}
		if err := s.repository.SaveOrder(ctx, order); err != nil {
			return err
		}
		result = order
		return nil
	})
	return result, err
}

// replay answers a retry: same key and same basket gives the first order
// back, same key with another basket is refused.
func replay(existing *domain.Order, command CreateOrderCommand, result *domain.Order) error {
	if existing.SubmissionHash != nil && !bytes.Equal(existing.SubmissionHash, command.RequestHash) {
		return ErrIdempotencyConflict
	}
	existing.Replayed = true
	*result = *existing
	return nil
}
