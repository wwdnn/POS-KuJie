-- Queue and verification screens read orders by status only. Finished orders are
-- the bulk of the table and never read this way, so index just the active ones.
create index orders_status_active_idx on orders (order_status, queue_number nulls last, code)
    where order_status in ('awaiting_payment', 'awaiting_verification', 'queued');
