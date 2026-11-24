-- FR52: pengganti lebih mahal menaikkan tagihan pesanan yang sama; selisihnya dibayar lewat jalur pembayaran biasa.
alter table order_corrections drop constraint order_corrections_kind_check;
alter table order_corrections drop constraint order_corrections_check;
alter table order_corrections add constraint order_corrections_kind_check
    check (kind in ('item_replacement_equal','item_replacement_cheaper','item_replacement_pricier','note'));
alter table order_corrections add constraint order_corrections_check
    check ((kind = 'item_replacement_cheaper') = (refund_id is not null));
-- Refund yang uangnya dipakai membeli menu baru (FR35, FR68, FR69) berstatus 'allocated'.
