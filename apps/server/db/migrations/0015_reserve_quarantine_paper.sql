-- FR84: a reserve session carries no table; a table session still requires one.
alter table customer_sessions alter column table_id drop not null;
-- FR20: items the kitchen declared unavailable leave order_items (so totals, tickets and work stay right) but stay on record here.
create table reserve_unavailable_items (
    item_id text primary key,
    order_id text not null references orders(id),
    menu_name_snapshot text not null,
    quantity integer not null,
    total_rp bigint not null,
    decided_by text not null references staff_users(id),
    decided_at timestamptz not null
);
create index reserve_unavailable_items_order_idx on reserve_unavailable_items (order_id);
-- FR25: cashier list of paid, unreleased reserves, oldest first.
create index orders_reserve_paid_created_idx on orders (created_at, id) where order_status = 'reserve_paid';
-- FR19/FR20: kitchen list of reserves waiting for confirmation.
create index orders_awaiting_kitchen_idx on orders (created_at, id) where order_status = 'awaiting_kitchen';
-- FR96: offline actions the server archived but did not apply (transport state "quarantined").
create table sync_quarantine (
    action_id text primary key,
    action_type text not null,
    actor_id text not null references staff_users(id),
    occurred_at timestamptz not null,
    received_at timestamptz not null,
    payload jsonb not null,
    reason text not null,
    status text not null default 'quarantined' check (status in ('quarantined','approved','rejected')),
    resolved_by text references staff_users(id),
    resolved_at timestamptz,
    resolution_note text not null default ''
);
create index sync_quarantine_status_idx on sync_quarantine (status, received_at, action_id);
