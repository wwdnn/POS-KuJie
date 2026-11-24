-- FR24/FR37: paid reserve orders wait for release; the staff list reads them by status, same shape as 0005.
create index orders_reserve_paid_idx on orders (order_status, queue_number nulls last, code) where order_status = 'reserve_paid';
-- FR59: period recap reads the ledger and counts by time range.
create index cash_ledger_period_idx on cash_ledger_entries (occurred_at, cash_account_id);
create index cash_counts_period_idx on cash_counts (counted_at, cash_account_id);
-- FR108: money places beyond drawer and cafe cash (bank account, e-wallet).
alter table cash_accounts drop constraint if exists cash_accounts_kind_check;
alter table cash_accounts add constraint cash_accounts_kind_check check (kind in ('drawer','cafe','bank','wallet'));
