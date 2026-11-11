-- FR33: referensi bank unik lintas rekening. Cek aplikasi saja tidak aman dari dua verifikasi bersamaan.
drop index if exists payments_provider_reference_idx;
create unique index payments_provider_reference_idx on payments (provider_reference) where provider_reference is not null;
