package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/domain"
)

type ImportReport struct {
	Checksum            string
	Orders              int64
	CustomerSessions    int64
	PaymentsRp          int64
	RefundsRp           int64
	CashNetRp           int64
	CashTransfers       int64
	CashCounts          int64
	OrderDifference     int64
	PaymentDifferenceRp int64
	RefundDifferenceRp  int64
	CashDifferenceRp    int64
}

type backupImport struct {
	Version string `json:"bundle_version"`
	Staff   struct {
		Users map[string]struct {
			domain.StaffUser
			PasswordHash string `json:"password_hash"`
		} `json:"users"`
		Sessions     map[string]domain.OperationalSession `json:"sessions"`
		Categories   map[string]domain.MenuCategory       `json:"categories"`
		WorkGroups   map[string]domain.WorkGroup          `json:"work_groups"`
		Menus        map[string]domain.MenuItem           `json:"menus"`
		OptionGroups map[string]domain.OptionGroup        `json:"option_groups"`
		Tables       map[string]domain.Table              `json:"tables"`
	} `json:"staff"`
	Orders struct {
		Sessions map[string]struct {
			ID      string `json:"ID"`
			TableID string `json:"TableID"`
			Token   string `json:"Token"`
		} `json:"customer_sessions"`
		BySession map[string][]string         `json:"orders_by_session"`
		Orders    map[string]*domain.Order    `json:"orders"`
		Payments  map[string][]domain.Payment `json:"payments"`
		Refunds   map[string][]domain.Refund  `json:"refunds"`
	} `json:"orders"`
	Cash struct {
		Accounts  map[string]*domain.CashAccount  `json:"accounts"`
		Movements []domain.CashMovement           `json:"movements"`
		Transfers map[string]*domain.CashTransfer `json:"transfers"`
		Counts    []domain.CashCount              `json:"counts"`
	} `json:"cash"`
}

func ImportBackupBundle(ctx context.Context, pool *pgxpool.Pool, source io.Reader) (ImportReport, error) {
	body, err := io.ReadAll(source)
	if err != nil {
		return ImportReport{}, err
	}
	digest := sha256.Sum256(body)
	report := ImportReport{Checksum: hex.EncodeToString(digest[:])}
	var bundle backupImport
	if err := json.Unmarshal(body, &bundle); err != nil {
		return report, err
	}
	if bundle.Version != "1" {
		return report, fmt.Errorf("unsupported backup bundle version %q", bundle.Version)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return report, err
	}
	defer tx.Rollback(ctx)
	for id, account := range bundle.Cash.Accounts {
		kind := "cafe"
		if id == "drawer" {
			kind = "drawer"
		}
		if _, err := tx.Exec(ctx, `insert into cash_accounts(id,name,kind,version) values($1,$2,$3,$4) on conflict(id) do nothing`, id, account.Name, kind, positiveVersion(account.Version)); err != nil {
			return report, err
		}
	}
	for _, record := range bundle.Staff.Users {
		if _, err := tx.Exec(ctx, `insert into staff_users(id,username,name,role,password_hash,active) values($1,$2,$3,$4,$5,$6) on conflict(id) do nothing`, record.ID, record.Username, record.Name, record.Role, record.PasswordHash, record.Active); err != nil {
			return report, err
		}
	}
	for _, session := range bundle.Staff.Sessions {
		var closedAt any
		if session.Status == domain.Closed {
			closedAt = session.OpenedAt
		}
		if _, err := tx.Exec(ctx, `insert into operational_sessions(id,status,cash_account_id,physical_amount_rp,difference_reason,opened_at,closed_at,version) values($1,$2,$3,$4,$5,$6,$7,$8) on conflict(id) do nothing`, session.ID, session.Status, session.CashAccountID, session.PhysicalAmountRp, session.DifferenceReason, session.OpenedAt, closedAt, positiveVersion(session.Version)); err != nil {
			return report, err
		}
	}
	for _, category := range bundle.Staff.Categories {
		if _, err := tx.Exec(ctx, `insert into menu_categories(id,name,active,version) values($1,$2,$3,$4) on conflict(id) do nothing`, category.ID, category.Name, category.Active, positiveVersion(category.Version)); err != nil {
			return report, err
		}
	}
	for _, group := range bundle.Staff.WorkGroups {
		if _, err := tx.Exec(ctx, `insert into work_groups(id,name,active,version) values($1,$2,$3,$4) on conflict(id) do nothing`, group.ID, group.Name, group.Active, positiveVersion(group.Version)); err != nil {
			return report, err
		}
	}
	for _, menu := range bundle.Staff.Menus {
		if _, err := tx.Exec(ctx, `insert into menu_items(id,category_id,work_group_id,name,price_rp,available,active,version) values($1,$2,$3,$4,$5,$6,$7,$8) on conflict(id) do nothing`, menu.ID, menu.CategoryID, menu.WorkGroupID, menu.Name, menu.PriceRp, menu.Available, menu.Active, positiveVersion(menu.Version)); err != nil {
			return report, err
		}
	}
	for _, group := range bundle.Staff.OptionGroups {
		minSelect := group.Min
		if group.Required && minSelect == 0 {
			minSelect = 1
		}
		if _, err := tx.Exec(ctx, `insert into option_groups(id,name,min_select,max_select,active,version) values($1,$2,$3,$4,true,$5) on conflict(id) do nothing`, group.ID, group.Name, minSelect, group.Max, positiveVersion(group.Version)); err != nil {
			return report, err
		}
		for position, option := range group.Options {
			if _, err := tx.Exec(ctx, `insert into menu_options(id,group_id,name,price_delta_rp,display_order,active) values($1,$2,$3,$4,$5,$6) on conflict(id) do nothing`, option.ID, group.ID, option.Name, option.PriceRp, position, option.Active); err != nil {
				return report, err
			}
		}
	}
	for _, menu := range bundle.Staff.Menus {
		for position, groupID := range menu.OptionGroupIDs {
			if _, err := tx.Exec(ctx, `insert into menu_option_group_links(menu_id,group_id,display_order) values($1,$2,$3) on conflict do nothing`, menu.ID, groupID, position); err != nil {
				return report, err
			}
		}
	}
	for _, table := range bundle.Staff.Tables {
		if _, err := tx.Exec(ctx, `insert into cafe_tables(id,name,qr_token_hash,qr_token,active,version) values($1,$2,$3,$4,$5,$6) on conflict(id) do nothing`, table.ID, table.Name, tokenHash(table.Code), table.Code, table.Active, positiveVersion(table.Version)); err != nil {
			return report, err
		}
	}
	importedAt := time.Now().UTC()
	for _, session := range bundle.Orders.Sessions {
		if _, err := tx.Exec(ctx, `insert into customer_sessions(id,table_id,token_hash,created_at,expires_at) values($1,$2,$3,$4,$5) on conflict(id) do nothing`, session.ID, session.TableID, tokenHash(session.Token), importedAt, importedAt.Add(5*time.Hour)); err != nil {
			return report, err
		}
	}
	customerByOrder := make(map[string]string)
	for sessionID, orderIDs := range bundle.Orders.BySession {
		for _, orderID := range orderIDs {
			customerByOrder[orderID] = sessionID
		}
	}
	for _, order := range bundle.Orders.Orders {
		customerID := customerByOrder[order.ID]
		tableID, tableName := "", ""
		if order.Table != nil {
			tableID, tableName = order.Table.ID, order.Table.Name
		}
		if tableID == "" && customerID != "" {
			tableID = bundle.Orders.Sessions[customerID].TableID
		}
		if _, err := tx.Exec(ctx, `insert into orders(id,code,operational_session_id,customer_session_id,table_id,table_name_snapshot,service_type,order_status,payment_status,queue_number,subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,access_until,version) values($1,$2,nullif($3,''),nullif($4,''),nullif($5,''),$6,$7,$8,$9,nullif($10,0),$11,$12,$13,$14,$15,$16,$17) on conflict(id) do nothing`, order.ID, order.Code, order.OperationalSessionID, customerID, tableID, tableName, order.ServiceType, order.Status, order.Payment, order.QueueNumber, order.TotalRp-order.TakeawayFeeRp, order.TakeawayFeeRp, order.TotalRp, order.PaidRp, order.RemainingDueRp, nullableTime(order.AccessUntil), positiveVersion(order.Version)); err != nil {
			return report, err
		}
		for _, item := range order.Items {
			if _, err := tx.Exec(ctx, `insert into order_items(id,order_id,menu_id,work_group_id,menu_name_snapshot,quantity,unit_price_rp,total_rp,notes) values($1,$2,nullif($3,''),$4,$5,$6,$7,$8,$9) on conflict(id) do nothing`, item.ItemID, order.ID, item.MenuID, item.WorkGroupID, item.Name, item.Quantity, item.UnitPriceRp, item.LineTotalRp, item.Notes); err != nil {
				return report, err
			}
			for _, option := range item.Options {
				if _, err := tx.Exec(ctx, `insert into order_item_options(order_item_id,option_id,group_name_snapshot,option_name_snapshot,price_delta_rp) values($1,nullif($2,''),$3,$4,$5) on conflict do nothing`, item.ItemID, option.OptionID, option.GroupName, option.Name, option.PriceRp); err != nil {
					return report, err
				}
			}
		}
	}
	for _, payments := range bundle.Orders.Payments {
		for _, payment := range payments {
			if _, err := tx.Exec(ctx, `insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,claimed_at,verified_at,verified_by,version) values($1,$2,$3,'verified',$4,$5,nullif($6,''),$7,$8,nullif($9,''),1) on conflict(id) do nothing`, payment.ID, payment.OrderID, payment.Method, payment.AmountRp, payment.ReceivingAccountKey, payment.ProviderReference, nullableTime(payment.ReceivedAt), nullableTime(payment.VerifiedAt), payment.VerifiedByID); err != nil {
				return report, err
			}
		}
	}
	for _, refunds := range bundle.Orders.Refunds {
		for _, refund := range refunds {
			if _, err := tx.Exec(ctx, `insert into refunds(id,order_id,status,reason,amount_rp,created_by,version) values($1,$2,$3,$4,$5,$6,1) on conflict(id) do nothing`, refund.ID, refund.OrderID, refund.Status, refund.Reason, refund.AmountRp, refund.CreatedBy); err != nil {
				return report, err
			}
			if refund.MarkedDone {
				role := string(bundle.Staff.Users[refund.DoneBy].Role)
				if role == "" {
					role = string(domain.Cashier)
				}
				if _, err := tx.Exec(ctx, `insert into refund_disbursements(id,refund_id,method,amount_rp,actor_id,actor_role,reference,created_at) values($1,$2,$3,$4,$5,$6,$7,$8) on conflict(id) do nothing`, refund.ID+"/disbursement", refund.ID, refund.DoneMethod, refund.AmountRp, refund.DoneBy, role, refund.DoneRef, refund.DoneAt); err != nil {
					return report, err
				}
			}
		}
	}
	for _, transfer := range bundle.Cash.Transfers {
		if _, err := tx.Exec(ctx, `insert into cash_transfers(id,source_account_id,destination_account_id,amount_rp,reason,actor_id,actor_role,created_at) values($1,$2,$3,$4,$5,$6,$7,$8) on conflict(id) do nothing`, transfer.ID, transfer.SourceID, transfer.DestID, transfer.AmountRp, transfer.Reason, transfer.RecordedBy, transfer.Role, transfer.CreatedAt); err != nil {
			return report, err
		}
	}
	for _, movement := range bundle.Cash.Movements {
		if _, err := tx.Exec(ctx, `insert into cash_ledger_entries(id,cash_account_id,operational_session_id,transfer_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at) values($1,$2,nullif($3,''),nullif($4,''),$5,$6,$7,$8,$9,$10,$11) on conflict(id) do nothing`, movement.ID, movement.AccountID, movement.SessionID, movement.RefID, movement.Direction, movement.AmountRp, movement.Kind, movement.Reason, movement.RecordedBy, movement.Role, movement.OccurredAt); err != nil {
			return report, err
		}
	}
	for _, count := range bundle.Cash.Counts {
		role := string(bundle.Staff.Users[count.CountedBy].Role)
		if role == "" {
			role = string(domain.Cashier)
		}
		if _, err := tx.Exec(ctx, `insert into cash_counts(id,cash_account_id,operational_session_id,amount_rp,expected_amount_rp,difference_rp,count_type,reason,actor_id,actor_role,counted_at) values($1,$2,nullif($3,''),$4,$5,$6,'imported',$7,$8,$9,$10) on conflict(id) do nothing`, count.ID, count.AccountID, count.SessionID, count.PhysicalRp, count.ExpectedRp, count.DifferenceRp, count.Reason, count.CountedBy, role, count.CreatedAt); err != nil {
			return report, err
		}
	}
	if err := tx.QueryRow(ctx, `select (select count(*) from orders),(select count(*) from customer_sessions),coalesce((select sum(amount_rp) from payments),0),coalesce((select sum(amount_rp) from refunds),0),coalesce((select sum(case when direction='in' then amount_rp when direction='out' then -amount_rp else amount_rp end) from cash_ledger_entries),0),(select count(*) from cash_transfers),(select count(*) from cash_counts)`).Scan(&report.Orders, &report.CustomerSessions, &report.PaymentsRp, &report.RefundsRp, &report.CashNetRp, &report.CashTransfers, &report.CashCounts); err != nil {
		return report, err
	}
	report.OrderDifference = report.Orders - int64(len(bundle.Orders.Orders))
	for _, payments := range bundle.Orders.Payments {
		for _, payment := range payments {
			report.PaymentDifferenceRp -= payment.AmountRp
		}
	}
	report.PaymentDifferenceRp += report.PaymentsRp
	for _, refunds := range bundle.Orders.Refunds {
		for _, refund := range refunds {
			report.RefundDifferenceRp -= refund.AmountRp
		}
	}
	report.RefundDifferenceRp += report.RefundsRp
	for _, account := range bundle.Cash.Accounts {
		report.CashDifferenceRp -= account.BalanceRp
	}
	report.CashDifferenceRp += report.CashNetRp
	if report.OrderDifference != 0 || report.PaymentDifferenceRp != 0 || report.RefundDifferenceRp != 0 || report.CashDifferenceRp != 0 {
		return report, fmt.Errorf("import reconciliation mismatch: orders=%d payments_rp=%d refunds_rp=%d cash_rp=%d", report.OrderDifference, report.PaymentDifferenceRp, report.RefundDifferenceRp, report.CashDifferenceRp)
	}
	return report, tx.Commit(ctx)
}

func positiveVersion(version int64) int64 {
	if version < 1 {
		return 1
	}
	return version
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func tokenHash(value string) []byte {
	digest := sha256.Sum256([]byte(value))
	return digest[:]
}
