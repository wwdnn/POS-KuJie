-- Audit query (50k order, 20k mutasi kas): riwayat transaksi memindai dan mengurutkan
-- seluruh orders, riwayat kas semua akun dan mutasi per sesi memindai seluruh
-- cash_ledger_entries, filter refund pending memindai refunds. Indeks tambahan murni.
create index if not exists orders_paid_history_idx on orders (created_at desc, id) where paid_rp > 0;
create index if not exists cash_ledger_occurred_idx on cash_ledger_entries (occurred_at desc, id desc);
create index if not exists cash_ledger_session_idx on cash_ledger_entries (operational_session_id, occurred_at, id) where operational_session_id is not null;
create index if not exists refunds_pending_idx on refunds (order_id) where status = 'pending_return';
