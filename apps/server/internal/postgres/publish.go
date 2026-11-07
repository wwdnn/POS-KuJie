package postgres

import "context"

// publishOrder and publishWork append the row's current state to change_log in
// the caller's transaction, so a tablet pulling the feed sees exactly the
// writes that committed. One statement bumps the position and logs it.
func (r *TransactionRunner) publishOrder(ctx context.Context, orderID string) error {
	_, err := r.Exec(ctx, `with p as (update publication_state set position=position+1 where id=true returning position)
		insert into change_log(position,entity_type,entity_id,operation,payload)
		select p.position,'order',o.id,'order.upsert',jsonb_build_object('order_id',o.id,'code',o.code,
			'order_status',o.order_status,'payment_status',o.payment_status,'version',o.version)
		from p, orders o where o.id=$1`, orderID)
	return err
}

func (r *TransactionRunner) publishWork(ctx context.Context, requirementID string) error {
	_, err := r.Exec(ctx, `with p as (update publication_state set position=position+1 where id=true returning position)
		insert into change_log(position,entity_type,entity_id,operation,payload)
		select p.position,'work',w.id,'work.progress',jsonb_build_object('order_id',w.order_id,'group_id',w.work_group_id,
			'status',w.status,'completed_quantity',w.completed_quantity,'delivered_quantity',w.delivered_quantity,'version',w.version)
		from p, work_requirements w where w.id=$1`, requirementID)
	return err
}
