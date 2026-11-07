package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/thekujie/server/internal/application"
)

func TestRefundRepositoryCompletesCashRefundAtomically(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedRefundTest(t, pool)
	defer cleanRefundTest(pool)
	service := application.NewRefundService(runner, NewRefundRepository(runner))
	result, err := service.Complete(context.Background(), application.CompleteRefundCommand{
		DisbursementID: "disbursement-1", MovementID: "refund-movement-1", RefundID: "refund-1", Method: "cash", CashAccountID: "drawer", SessionID: "session-1", ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var status string
	var disbursements, movements int
	if err := pool.QueryRow(context.Background(), `select status,(select count(*) from refund_disbursements where id='disbursement-1'),(select count(*) from cash_ledger_entries where refund_disbursement_id='disbursement-1') from refunds where id='refund-1'`).Scan(&status, &disbursements, &movements); err != nil {
		t.Fatal(err)
	}
	if result.Status != "done" || status != "done" || disbursements != 1 || movements != 1 {
		t.Fatalf("result=%+v status=%s disbursements=%d movements=%d", result, status, disbursements, movements)
	}
}

func TestRefundRepositoryOnlyCompletesRefundOnce(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedRefundTest(t, pool)
	defer cleanRefundTest(pool)
	service := application.NewRefundService(runner, NewRefundRepository(runner))
	var wait sync.WaitGroup
	errorsFound := make(chan error, 2)
	for _, id := range []string{"a", "b"} {
		wait.Add(1)
		go func(id string) {
			defer wait.Done()
			_, err := service.Complete(context.Background(), application.CompleteRefundCommand{DisbursementID: "disbursement-" + id, RefundID: "refund-1", Method: "qris", Reference: "reference-" + id, ActorID: "staff-1", ActorRole: "cashier", At: time.Now()})
			errorsFound <- err
		}(id)
	}
	wait.Wait()
	close(errorsFound)
	success, invalid := 0, 0
	for err := range errorsFound {
		switch {
		case err == nil:
			success++
		case errors.Is(err, application.ErrInvalidRefund):
			invalid++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || invalid != 1 {
		t.Fatalf("success=%d invalid=%d", success, invalid)
	}
}

func seedRefundTest(t *testing.T, pool dbExecutor) {
	t.Helper()
	truncateAllTest(t, pool)
	_, err := pool.Exec(context.Background(), `
		insert into staff_users(id,username,name,role,password_hash) values('staff-1','staff','Staff','cashier','hash');
		insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
		insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('session-1','active_accepting','drawer',now(),1);
		insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,paid_rp,remaining_due_rp,version) values('order-1','P-00001','session-1','dine_in','queued','verified',20000,20000,20000,0,1);
		insert into refunds(id,order_id,status,reason,amount_rp,created_by,version) values('refund-1','order-1','pending_return','kelebihan pembayaran',20000,'staff-1',1);
		insert into cash_ledger_entries(id,cash_account_id,operational_session_id,direction,amount_rp,kind,reason,actor_id,actor_role) values('opening','drawer','session-1','in',50000,'opening','opening','staff-1','cashier')`)
	if err != nil {
		t.Fatal(err)
	}
}

func cleanRefundTest(pool dbExecutor) {
	pool.Exec(context.Background(), `delete from cash_ledger_entries; delete from refund_disbursements; delete from refunds; delete from orders; delete from operational_sessions; delete from cash_accounts; delete from staff_users`)
}
