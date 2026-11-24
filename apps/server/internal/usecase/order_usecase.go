package usecase

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// OrderUseCase creates customer orders. Money rules (limits, statuses) come from internal/domain.
type OrderUseCase struct {
	DB              *gorm.DB
	Log             *logrus.Logger
	Validate        *validator.Validate
	OrderRepository *repository.OrderRepository
	Query           *OrderQueryUseCase
}

func NewOrderUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate,
	r *repository.OrderRepository, query *OrderQueryUseCase) *OrderUseCase {
	return &OrderUseCase{DB: db, Log: logger, Validate: validate, OrderRepository: r, Query: query}
}

// requestHash fingerprints what the guest asked for. Line ids are ignored (the
// server assigns them), so only the basket, service type and accepted total count.
func requestHash(req *model.CreateOrderRequest) []byte {
	type line struct {
		MenuID    string   `json:"m"`
		Quantity  int      `json:"q"`
		OptionIDs []string `json:"o"`
		Notes     string   `json:"n"`
	}
	lines := make([]line, 0, len(req.Items))
	for _, item := range req.Items {
		options := append([]string{}, item.OptionIDs...)
		sort.Strings(options)
		lines = append(lines, line{item.MenuID, item.Quantity, options, item.Notes})
	}
	raw, _ := json.Marshal(struct {
		S string `json:"s"`
		T int64  `json:"t"`
		L []line `json:"l"`
	}{req.ServiceType, req.AcceptedTotalRp, lines})
	sum := sha256.Sum256(raw)
	return sum[:]
}

// Create stores the order in one transaction: shift lock, guest session lock,
// unpaid guard, reprice from the live catalog, code, rows, change_log.
// Payment requirements are not written here: work_requirements appear when the
// payment is verified (T105), exactly as before.
func (c *OrderUseCase) Create(ctx context.Context, req *model.CreateOrderRequest) (*model.CreateOrderResult, error) {
	if req.IdempotencyKey == "" || len(req.IdempotencyKey) > 64 || (req.OrderID != "" && req.OrderID != req.IdempotencyKey) {
		return nil, model.ProblemIdempotencyKey()
	}
	req.OrderID = req.IdempotencyKey
	hash := requestHash(req)
	tx := c.DB.WithContext(ctx).Begin()
	if tx.Error != nil {
		return nil, c.internal(tx.Error)
	}
	defer tx.Rollback()
	replayed, err := c.create(tx, req, hash)
	if err != nil {
		var p *model.Problem
		if errors.As(err, &p) {
			return nil, p
		}
		return nil, c.internal(err)
	}
	if err := tx.Commit().Error; err != nil {
		return nil, c.internal(err)
	}
	// Same body as GET so 201, replay and read never disagree.
	view, err := c.Query.customerView(ctx, req.OrderID, req.CustomerSessionID, time.Now().UTC())
	if err != nil {
		c.Log.WithError(err).Error("error reading stored order")
		return nil, model.ProblemInternal("Kesalahan server", "Pesanan tersimpan tetapi tidak dapat dibaca.")
	}
	return &model.CreateOrderResult{Order: view, Replayed: replayed}, nil
}

func (c *OrderUseCase) internal(err error) error {
	c.Log.WithError(err).Error("error creating order")
	// ORDER_INVALID is what the old handler answered for any unclassified failure here.
	return model.ProblemOrderInvalid("", "", "Pesanan tidak dapat diproses.")
}

func (c *OrderUseCase) create(tx *gorm.DB, req *model.CreateOrderRequest, hash []byte) (replayed bool, err error) {
	service := domain.ServiceType(req.ServiceType)
	// Sesi meja hanya dine_in/takeaway; sesi reserve (tanpa meja) hanya reserve (FR84).
	switch {
	case req.OrderID == "" || req.CustomerSessionID == "":
		return false, model.ProblemOrderInvalid("", "", "Pesanan tidak dapat diproses.")
	case len(req.Items) == 0:
		return false, model.ProblemOrderInvalid("items", "ITEMS_EMPTY", "Pesanan harus berisi minimal satu menu.")
	case service != domain.DineIn && service != domain.Takeaway && service != domain.Reserve:
		return false, model.ProblemOrderInvalid("service_type", "SERVICE_TYPE_INVALID", "Jenis layanan harus dine_in, takeaway, atau reserve.")
	}
	if existing, err := c.OrderRepository.Existing(tx, req.OrderID, req.CustomerSessionID); err != nil {
		return false, err
	} else if existing != nil {
		return true, replayCheck(existing, hash)
	}
	session, err := c.OrderRepository.LockOpenSession(tx)
	if err != nil {
		return false, err
	}
	if session == nil || session.Status != string(domain.ActiveAccepting) {
		return false, model.ProblemOrderingClosed()
	}
	guest, err := c.OrderRepository.LockCustomerSession(tx, req.CustomerSessionID)
	if err != nil {
		return false, err
	}
	tableID := ""
	if guest.TableID != nil {
		tableID = *guest.TableID
	}
	if (tableID == "") != (service == domain.Reserve) {
		return false, model.ProblemOrderInvalid("service_type", "SERVICE_TYPE_MISMATCH", "Jenis layanan tidak cocok dengan jalur masuk (QR meja atau tautan reserve).")
	}
	// Two tabs sending the same key at once: the loser waited on the lock
	// above, so the winner's order is visible now and is returned as a retry.
	if existing, err := c.OrderRepository.Existing(tx, req.OrderID, req.CustomerSessionID); err != nil {
		return false, err
	} else if existing != nil {
		return true, replayCheck(existing, hash)
	}
	if unpaid, err := c.OrderRepository.ActiveUnpaidOrder(tx, req.CustomerSessionID); err != nil {
		return false, err
	} else if unpaid != "" {
		return false, model.ProblemActiveUnpaidOrder()
	}
	sessionID, customerID := session.ID, req.CustomerSessionID
	order := entity.Order{ID: req.OrderID, CustomerSessionID: &customerID, OperationalSessionID: &sessionID, ServiceType: req.ServiceType,
		OrderStatus: string(domain.OrderAwaitingPayment), PaymentStatus: string(domain.PaymentUnpaid), Source: "table", RoundingMode: "none",
		Version: 1, SubmissionHash: hash}
	if tableID != "" {
		order.TableID = &tableID
		if order.TableNameSnapshot, err = c.OrderRepository.TableName(tx, tableID); err != nil {
			return false, err
		}
	}
	if service == domain.Takeaway {
		if order.TakeawayFeeRp, err = c.OrderRepository.TakeawayFee(tx); err != nil {
			return false, err
		}
	}
	total := order.TakeawayFeeRp
	var items []entity.OrderItem
	var options []entity.OrderItemOption
	for index, requested := range req.Items {
		field := fmt.Sprintf("items[%d].", index)
		menu, err := c.OrderRepository.Menu(tx, requested.MenuID)
		if err != nil {
			return false, err
		}
		if menu == nil || !menu.Active || !menu.Available {
			return false, model.ProblemItemUnavailable(fmt.Sprintf("items[%d].menu_id", index))
		}
		if requested.Quantity <= 0 || requested.Quantity > domain.MaxItemQuantity {
			return false, model.ProblemOrderInvalid(field+"quantity", "QUANTITY_INVALID", fmt.Sprintf("Jumlah per menu harus 1 sampai %d.", domain.MaxItemQuantity))
		}
		if utf8.RuneCountInString(requested.Notes) > domain.MaxItemNotes {
			return false, model.ProblemOrderInvalid(field+"notes", "NOTES_TOO_LONG", fmt.Sprintf("Catatan maksimal %d karakter.", domain.MaxItemNotes))
		}
		// The server owns line identity: a client that retries must not be
		// able to collide two different lines onto one id.
		itemID := fmt.Sprintf("%s-%d", req.OrderID, index+1)
		unit := menu.PriceRp
		selection := map[string]int{}
		seen := map[string]bool{}
		var lineOptions []entity.OrderItemOption
		for _, optionID := range requested.OptionIDs {
			if seen[optionID] {
				return false, model.ProblemOrderInvalid(field+"option_ids", "OPTION_DUPLICATE", "Opsi yang sama dipilih lebih dari sekali.")
			}
			seen[optionID] = true
			pick, err := c.OrderRepository.Option(tx, menu.ID, optionID)
			if err != nil {
				return false, err
			}
			if pick == nil {
				return false, model.ProblemOrderInvalid(field+"option_ids", "OPTION_UNKNOWN", "Ada opsi yang tidak dikenal untuk menu ini.")
			}
			selection[pick.GroupID]++
			oid := pick.OptionID
			lineOptions = append(lineOptions, entity.OrderItemOption{OrderItemID: itemID, OptionID: &oid, GroupNameSnapshot: pick.GroupName,
				OptionNameSnapshot: pick.Name, PriceDeltaRp: pick.PriceDeltaRp})
			unit += pick.PriceDeltaRp
		}
		if err := c.validateSelection(tx, menu.ID, selection, field+"option_ids"); err != nil {
			return false, err
		}
		line := unit * int64(requested.Quantity)
		total += line
		mid := menu.ID
		items = append(items, entity.OrderItem{ID: itemID, OrderID: req.OrderID, MenuID: &mid, WorkGroupID: menu.WorkGroupID,
			MenuNameSnapshot: menu.Name, Quantity: requested.Quantity, UnitPriceRp: unit, TotalRp: line, Notes: requested.Notes})
		options = append(options, lineOptions...)
	}
	if total != req.AcceptedTotalRp {
		return false, model.ProblemRepriceRequired()
	}
	order.TotalRp, order.RemainingDueRp, order.SubtotalRp = total, total, total-order.TakeawayFeeRp
	if order.Code, err = c.OrderRepository.NextCode(tx); err != nil {
		return false, err
	}
	now := req.Now.UTC()
	access := now.Add(5 * time.Hour)
	order.AccessUntil = &access
	if service == domain.Reserve {
		// FR19: no payment window until the kitchen confirms (ConfirmReserve starts it).
		order.OrderStatus = string(domain.OrderAwaitingKitchen)
	} else {
		started, deadline := now, now.Add(15*time.Minute)
		order.CheckoutStartedAt, order.CheckoutDeadlineAt = &started, &deadline
	}
	if err := c.OrderRepository.Save(tx, &order, items, options); err != nil {
		return false, err
	}
	return false, c.OrderRepository.Publish(tx, order.ID)
}

// validateSelection checks every linked active group's min/max and that nothing outside them was picked.
func (c *OrderUseCase) validateSelection(tx *gorm.DB, menuID string, selection map[string]int, field string) error {
	groups, err := c.OrderRepository.GroupLimits(tx, menuID)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if selection[g.ID] < g.MinSelect {
			return model.ProblemOrderInvalid(field, "OPTION_SELECTION_INVALID", "Pilihan opsi wajib belum lengkap.")
		}
		if selection[g.ID] > g.MaxSelect {
			return model.ProblemOrderInvalid(field, "OPTION_SELECTION_INVALID", "Pilihan opsi melebihi batas grup.")
		}
		delete(selection, g.ID)
	}
	if len(selection) != 0 {
		return model.ProblemOrderInvalid("", "", "Pesanan tidak dapat diproses.")
	}
	return nil
}

// replayCheck answers a retry: same key and same basket gives the first order
// back, same key with another basket is refused.
func replayCheck(existing *entity.Order, hash []byte) error {
	if existing.SubmissionHash != nil && !bytes.Equal(existing.SubmissionHash, hash) {
		return model.ProblemIdempotencyConflict()
	}
	return nil
}
