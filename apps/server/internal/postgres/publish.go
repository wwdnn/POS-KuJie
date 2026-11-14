package postgres

import "context"

// publishOrder and publishWork append the row's current state to change_log in
// the caller's transaction, so a tablet pulling the feed sees exactly the
// writes that committed. One statement bumps the position and logs it.
func (r *TransactionRunner) publishOrder(ctx context.Context, orderID string) error {
	_, err := r.Exec(ctx, `with p as (update publication_state set position=position+1 where id=true returning position)
		insert into change_log(position,entity_type,entity_id,operation,payload)
		select p.position,'order',o.id,'order.upsert',jsonb_build_object('order_id',o.id,'order_code',o.code,'code',o.code,
			'service_type',o.service_type,'queue_number',o.queue_number,'table',jsonb_build_object('name',o.table_name_snapshot),'customer_label',o.customer_label,'source',o.source,
			'order_status',o.order_status,'payment_status',o.payment_status,'version',o.version,
			'total_due_rp',o.total_rp,'takeaway_fee_rp',o.takeaway_fee_rp,
			'removed_items',coalesce((select jsonb_agg(jsonb_build_object('id',u.item_id,'name_snapshot',u.menu_name_snapshot,'quantity',u.quantity) order by u.item_id) from reserve_unavailable_items u where u.order_id=o.id),'[]'::jsonb),
			'items',coalesce((select jsonb_agg(jsonb_build_object('menu_id',coalesce(i.menu_id,''),'name',i.menu_name_snapshot,'quantity',i.quantity,'notes',i.notes,
				'work_group_id',i.work_group_id,'options',coalesce((select jsonb_agg(jsonb_build_object('name',x.option_name_snapshot) order by x.option_name_snapshot)
					from order_item_options x where x.order_item_id=i.id),'[]'::jsonb)) order by i.id) from order_items i where i.order_id=o.id),'[]'::jsonb))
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
