-- FR123: active QRIS image, one row. No row = fall back to QRIS_IMAGE_FILE env.
create table qris_settings (
    id boolean primary key default true check (id),
    media_id text not null references media_objects(id),
    merchant_name text not null check (char_length(merchant_name) between 1 and 60),
    revision bigint not null check (revision > 0),
    updated_by text not null,
    updated_at timestamptz not null default now()
);
