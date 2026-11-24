-- FR122: pesanan kasir wajib punya satu identitas (nomor meja atau nama pelanggan). '' = pesanan meja / outbox lama.
alter table orders add column customer_label text not null default '' check (char_length(customer_label) <= 60);
