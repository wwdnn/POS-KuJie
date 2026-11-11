-- FR120: readable QR token so an active QR can be printed again. Legacy rows keep NULL
-- (only the hash was stored, which cannot be reversed); the admin regenerates them.
-- The check keeps token and lookup hash from ever drifting apart.
alter table cafe_tables add column qr_token text
    check (qr_token is null or qr_token_hash = sha256(convert_to(qr_token, 'UTF8')));
