-- Per work group ticket layout (kitchen, bar...). The customer receipt stays the global
-- receipt_template. One row per group; deleting a group drops its row. Backfill: title = group name.
create table ticket_template (
    group_id text primary key references work_groups(id) on delete cascade,
    title text not null,
    footer text not null default '',
    revision bigint not null check (revision > 0),
    updated_by text not null,
    updated_at timestamptz not null default now()
);
insert into ticket_template(group_id,title,footer,revision,updated_by) select id,name,'',1,'system' from work_groups;
