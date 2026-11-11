-- FR124: receipt template, one row. No row = built-in default. The application validates
-- limits; the checks here are the last line against a bad write.
create table receipt_template (
    id boolean primary key default true check (id),
    config jsonb not null check (jsonb_typeof(config) = 'object'),
    logo_media_id text references media_objects(id),
    revision bigint not null check (revision > 0),
    updated_by text not null,
    updated_at timestamptz not null default now()
);
