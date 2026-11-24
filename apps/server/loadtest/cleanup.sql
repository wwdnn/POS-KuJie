-- Hapus data uji k6 (order berawalan LOADTEST-) dan sesi tamu yang dibuat sejak :since.
-- Pakai: ssh host 'sudo -u postgres psql thekujie -v since="'"'"'2026-11-24 19:00+07'"'"'" -f -' < loadtest/cleanup.sql
-- change_log dibiarkan (append-only; penanda sync tidak boleh mundur).
begin;
create temp table doomed on commit drop as select id from orders where id like 'LOADTEST-%';
delete from order_item_options where order_item_id in (select id from order_items where order_id in (select id from doomed));
delete from order_items where order_id in (select id from doomed);
delete from work_requirements where order_id in (select id from doomed);
delete from work_dispatches where order_id in (select id from doomed);
delete from print_attempts where job_id in (select id from print_jobs where order_id in (select id from doomed));
delete from print_jobs where order_id in (select id from doomed);
delete from payments where order_id in (select id from doomed);
delete from orders where id in (select id from doomed);
delete from customer_sessions cs where created_at >= :since and not exists (select 1 from orders o where o.customer_session_id = cs.id);
commit;
select (select count(*) from orders where id like 'LOADTEST-%') as loadtest_orders_left, (select count(*) from orders) as orders, (select count(*) from customer_sessions) as sessions;
