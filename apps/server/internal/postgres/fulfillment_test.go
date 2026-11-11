package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/thekujie/server/internal/application"
)

func TestFulfillmentRepositoryCompletesOrderAfterAllGroupsDelivered(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedFulfillmentTest(t, pool)
	defer cleanFulfillmentTest(pool)
	service := application.NewFulfillmentService(runner, NewFulfillmentRepository(runner))

	bar, err := service.RecordProduction(context.Background(), application.RecordProductionCommand{RecordID: "produce-bar", OrderID: "order-1", GroupID: "bar", ActorID: "staff-1", Quantity: 2, ExpectedVersion: 1, At: time.Now()})
	if err != nil || bar.Status != "completed" {
		t.Fatalf("bar=%+v error=%v", bar, err)
	}
	kitchen, err := service.RecordProduction(context.Background(), application.RecordProductionCommand{RecordID: "produce-kitchen", OrderID: "order-1", GroupID: "kitchen", ActorID: "staff-1", Quantity: 1, ExpectedVersion: 1, At: time.Now()})
	if err != nil || kitchen.Status != "completed" {
		t.Fatalf("kitchen=%+v error=%v", kitchen, err)
	}
	first, err := service.RecordDelivery(context.Background(), application.RecordDeliveryCommand{RecordID: "deliver-bar", OrderID: "order-1", GroupID: "bar", ActorID: "staff-1", ExpectedVersion: 2, At: time.Now()})
	if err != nil || first.Order.Status != "" {
		t.Fatalf("first=%+v error=%v", first, err)
	}
	last, err := service.RecordDelivery(context.Background(), application.RecordDeliveryCommand{RecordID: "deliver-kitchen", OrderID: "order-1", GroupID: "kitchen", ActorID: "staff-1", ExpectedVersion: 2, At: time.Now()})
	if err != nil || last.Order.Status != "completed" {
		t.Fatalf("last=%+v error=%v", last, err)
	}
	var status string
	var records int
	if err := pool.QueryRow(context.Background(), `select order_status from orders where id='order-1'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), `select count(*) from fulfillment_records where work_requirement_id like 'order-1/%'`).Scan(&records); err != nil {
		t.Fatal(err)
	}
	if status != "completed" || records != 4 {
		t.Fatalf("status=%s records=%d", status, records)
	}
	var accessUntil time.Time
	if err := pool.QueryRow(context.Background(), `select access_until from orders where id='order-1'`).Scan(&accessUntil); err != nil {
		t.Fatal(err)
	}
	if accessUntil.Before(time.Now().Add(4 * time.Hour)) { // FR100: akses 5 jam dihitung dari selesai
		t.Fatalf("access_until=%v tidak diperpanjang saat selesai", accessUntil)
	}
}

func TestFulfillmentRepositoryCompletesOrderWhenFinalGroupsDeliveredConcurrently(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedFulfillmentTest(t, pool)
	defer cleanFulfillmentTest(pool)
	if _, err := pool.Exec(context.Background(), `update work_requirements set status='completed',completed_quantity=required_quantity,version=2`); err != nil {
		t.Fatal(err)
	}
	service := application.NewFulfillmentService(runner, NewFulfillmentRepository(runner))
	var wait sync.WaitGroup
	errorsFound := make(chan error, 2)
	for _, groupID := range []string{"bar", "kitchen"} {
		wait.Add(1)
		go func(groupID string) {
			defer wait.Done()
			_, err := service.RecordDelivery(context.Background(), application.RecordDeliveryCommand{RecordID: "deliver-" + groupID, OrderID: "order-1", GroupID: groupID, ActorID: "staff-1", ExpectedVersion: 2, At: time.Now()})
			errorsFound <- err
		}(groupID)
	}
	wait.Wait()
	close(errorsFound)
	for err := range errorsFound {
		if err != nil {
			t.Fatal(err)
		}
	}
	var status string
	if err := pool.QueryRow(context.Background(), `select order_status from orders where id='order-1'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "completed" {
		t.Fatalf("status=%s", status)
	}
}

func TestFulfillmentRepositorySerializesExpectedVersion(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedFulfillmentTest(t, pool)
	defer cleanFulfillmentTest(pool)
	service := application.NewFulfillmentService(runner, NewFulfillmentRepository(runner))
	var wait sync.WaitGroup
	errorsFound := make(chan error, 2)
	for _, recordID := range []string{"produce-a", "produce-b"} {
		wait.Add(1)
		go func(recordID string) {
			defer wait.Done()
			_, err := service.RecordProduction(context.Background(), application.RecordProductionCommand{RecordID: recordID, OrderID: "order-1", GroupID: "bar", ActorID: "staff-1", Quantity: 1, ExpectedVersion: 1, At: time.Now()})
			errorsFound <- err
		}(recordID)
	}
	wait.Wait()
	close(errorsFound)
	success, conflict := 0, 0
	for err := range errorsFound {
		switch {
		case err == nil:
			success++
		case errors.Is(err, application.ErrFulfillmentConflict):
			conflict++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success=%d conflict=%d", success, conflict)
	}
}

func TestFulfillmentWritesArePublishedToChangeFeed(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedFulfillmentTest(t, pool)
	defer cleanFulfillmentTest(pool)
	service := application.NewFulfillmentService(runner, NewFulfillmentRepository(runner))
	ctx := context.Background()
	if _, err := service.RecordProduction(ctx, application.RecordProductionCommand{RecordID: "pub-1", OrderID: "order-1", GroupID: "bar", ActorID: "staff-1", Quantity: 2, ExpectedVersion: 1, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// A rejected write must leave no phantom change behind.
	if _, err := service.RecordProduction(ctx, application.RecordProductionCommand{RecordID: "pub-2", OrderID: "order-1", GroupID: "bar", ActorID: "staff-1", Quantity: 99, ExpectedVersion: 2, At: time.Now()}); err == nil {
		t.Fatal("overproduction accepted")
	}
	rows, err := pool.Query(ctx, `select position,entity_type,entity_id,operation,payload->>'completed_quantity' from change_log order by position`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	last := int64(0)
	for rows.Next() {
		var position int64
		var kind, id, op string
		var done *string
		if err := rows.Scan(&position, &kind, &id, &op, &done); err != nil {
			t.Fatal(err)
		}
		if position != last+1 {
			t.Fatalf("positions must be gapless, got %d after %d", position, last)
		}
		last = position
		got = append(got, kind+":"+id+":"+op)
	}
	if len(got) != 1 || got[0] != "work:order-1/bar:work.progress" {
		t.Fatalf("change_log = %v", got)
	}
}

func seedFulfillmentTest(t *testing.T, pool dbExecutor) {
	t.Helper()
	truncateAllTest(t, pool)
	_, err := pool.Exec(context.Background(), `
		insert into staff_users(id,username,name,role,password_hash) values('staff-1','staff','Staff','cashier','hash');
		insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
		insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('session-1','active_accepting','drawer',now(),1);
		insert into work_groups(id,name,version) values('bar','Bar',1),('kitchen','Kitchen',1);
		insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,paid_rp,remaining_due_rp,queue_number,version)
		values('order-1','P-00001','session-1','dine_in','queued','verified',18000,18000,18000,0,1,2);
		insert into work_requirements(id,order_id,work_group_id,status,required_quantity,version)
		values('order-1/bar','order-1','bar','pending',2,1),('order-1/kitchen','order-1','kitchen','pending',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
}

func cleanFulfillmentTest(pool dbExecutor) {
	pool.Exec(context.Background(), `delete from fulfillment_records; delete from work_requirements; delete from orders; delete from work_groups; delete from operational_sessions; delete from cash_accounts; delete from staff_users`)
}
