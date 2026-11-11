package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type FulfillmentRepository struct {
	transactions *TransactionRunner
}

func NewFulfillmentRepository(transactions *TransactionRunner) *FulfillmentRepository {
	return &FulfillmentRepository{transactions: transactions}
}

func (r *FulfillmentRepository) LockOrder(ctx context.Context, orderID string) error {
	var ignored string
	return r.transactions.QueryRow(ctx, `select id from orders where id=$1 and order_status='queued' for update`, orderID).Scan(&ignored)
}

func (r *FulfillmentRepository) LockRequirement(ctx context.Context, orderID, groupID string) (*domain.WorkRequirement, error) {
	var requirement domain.WorkRequirement
	err := r.transactions.QueryRow(ctx, `select id,order_id,work_group_id,status,required_quantity,completed_quantity,delivered_quantity,version
		from work_requirements where order_id=$1 and work_group_id=$2 for update`, orderID, groupID).Scan(
		&requirement.ID, &requirement.OrderID, &requirement.GroupID, &requirement.Status,
		&requirement.RequiredQuantity, &requirement.CompletedQuantity, &requirement.DeliveredQuantity, &requirement.Version)
	// Requirements only exist once payment queued the order.
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrNotQueued
	}
	return &requirement, err
}

func (r *FulfillmentRepository) SaveRecord(ctx context.Context, record domain.FulfillmentRecord) error {
	_, err := r.transactions.Exec(ctx, `insert into fulfillment_records(id,work_requirement_id,kind,quantity,actor_id,created_at)
		values($1,$2,$3,$4,$5,$6)`, record.ID, record.RequirementID, record.Kind, record.Quantity, record.ActorID, record.CreatedAt)
	return err
}

func (r *FulfillmentRepository) SaveRequirement(ctx context.Context, requirement domain.WorkRequirement) error {
	_, err := r.transactions.Exec(ctx, `update work_requirements set status=$2,completed_quantity=$3,delivered_quantity=$4,version=$5 where id=$1`,
		requirement.ID, requirement.Status, requirement.CompletedQuantity, requirement.DeliveredQuantity, requirement.Version)
	if err != nil {
		return err
	}
	return r.transactions.publishWork(ctx, requirement.ID)
}

func (r *FulfillmentRepository) AllRequirementsDelivered(ctx context.Context, orderID string) (bool, error) {
	var pending int
	// Selisih koreksi yang belum lunas menahan penyelesaian (FR52); PaymentRepository.CompleteIfDelivered menyelesaikannya setelah lunas.
	err := r.transactions.QueryRow(ctx, `select count(*) from work_requirements where order_id=$1 and delivered_quantity<required_quantity`, orderID).Scan(&pending)
	if err != nil || pending > 0 {
		return false, err
	}
	var settled bool
	err = r.transactions.QueryRow(ctx, `select payment_status='verified' from orders where id=$1`, orderID).Scan(&settled)
	return settled, err
}

func (r *FulfillmentRepository) CompleteOrder(ctx context.Context, orderID string, at time.Time) (domain.Order, error) {
	var order domain.Order
	err := r.transactions.QueryRow(ctx, `update orders set order_status='completed',updated_at=$2,access_until=greatest(coalesce(access_until,$3),$3),version=version+1
		where id=$1 and order_status='queued' and payment_status='verified' returning id,code,order_status,payment_status,version`, orderID, at, at.Add(application.AccessDuration)).Scan(
		&order.ID, &order.Code, &order.Status, &order.Payment, &order.Version)
	if err != nil {
		return order, err
	}
	return order, r.transactions.publishOrder(ctx, order.ID)
}

var _ application.FulfillmentRepository = (*FulfillmentRepository)(nil)
