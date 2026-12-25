-- Staff order lists page by (created_at, id) within one status (keyset, no offset).
create index orders_status_created_idx on orders (order_status, created_at, id)
    where order_status in ('awaiting_payment', 'awaiting_verification', 'queued', 'expired', 'cancelled');
