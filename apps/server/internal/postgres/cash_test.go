package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/thekujie/server/internal/application"
)

func TestCashRepositoryTransferAndCountCommitAtomically(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedCashTest(t, pool)
	defer cleanCashTest(pool)
	service := application.NewCashService(runner, NewCashRepository(runner))
	now := time.Now()
	transfer, err := service.RecordTransfer(context.Background(), application.CashTransferCommand{
		TransferID: "transfer-1", OutMovementID: "movement-out", InMovementID: "movement-in", SourceAccountID: "drawer", DestinationAccountID: "cafe",
		SessionID: "session-1", AmountRp: 20000, Reason: "setor kas", ActorID: "staff-1", ActorRole: "cashier", At: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	count, err := service.RecordCount(context.Background(), application.CashCountCommand{CountID: "count-1", AccountID: "drawer", SessionID: "session-1", PhysicalRp: 29000, CountType: "closing", Reason: "selisih seribu", ActorID: "staff-1", ActorRole: "cashier", At: now})
	if err != nil {
		t.Fatal(err)
	}
	if transfer.ID != "transfer-1" || count.ExpectedRp != 30000 || count.DifferenceRp != -1000 {
		t.Fatalf("transfer=%+v count=%+v", transfer, count)
	}
	var transfers, movements, counts int
	if err := pool.QueryRow(context.Background(), `select (select count(*) from cash_transfers),(select count(*) from cash_ledger_entries where transfer_id='transfer-1'),(select count(*) from cash_counts where id='count-1')`).Scan(&transfers, &movements, &counts); err != nil {
		t.Fatal(err)
	}
	if transfers != 1 || movements != 2 || counts != 1 {
		t.Fatalf("transfers=%d movements=%d counts=%d", transfers, movements, counts)
	}
}

func TestCashRepositoryPreventsConcurrentOverspend(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedCashTest(t, pool)
	defer cleanCashTest(pool)
	service := application.NewCashService(runner, NewCashRepository(runner))
	var wait sync.WaitGroup
	errorsFound := make(chan error, 2)
	for _, id := range []string{"a", "b"} {
		wait.Add(1)
		go func(id string) {
			defer wait.Done()
			_, err := service.RecordManualMovement(context.Background(), application.ManualCashMovementCommand{MovementID: "movement-" + id, AccountID: "drawer", Direction: "out", AmountRp: 40000, Reason: "test", ActorID: "staff-1", ActorRole: "cashier", At: time.Now()})
			errorsFound <- err
		}(id)
	}
	wait.Wait()
	close(errorsFound)
	success, insufficient := 0, 0
	for err := range errorsFound {
		switch {
		case err == nil:
			success++
		case errors.Is(err, application.ErrInsufficientCash):
			insufficient++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || insufficient != 1 {
		t.Fatalf("success=%d insufficient=%d", success, insufficient)
	}
}

func seedCashTest(t *testing.T, pool dbExecutor) {
	t.Helper()
	truncateAllTest(t, pool)
	_, err := pool.Exec(context.Background(), `
		insert into staff_users(id,username,name,role,password_hash) values('staff-1','staff','Staff','cashier','hash');
		insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer'),('cafe','Cafe','cafe');
		insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('session-1','active_accepting','drawer',now(),1);
		insert into cash_ledger_entries(id,cash_account_id,operational_session_id,direction,amount_rp,kind,reason,actor_id,actor_role) values('opening','drawer','session-1','in',50000,'opening','opening','staff-1','cashier')`)
	if err != nil {
		t.Fatal(err)
	}
}

func cleanCashTest(pool dbExecutor) {
	pool.Exec(context.Background(), `delete from cash_counts; delete from cash_ledger_entries; delete from cash_transfers; delete from operational_sessions; delete from cash_accounts; delete from staff_users`)
}
