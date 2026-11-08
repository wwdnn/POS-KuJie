-- Data uji performa web: 1 sesi aktif, 1 meja (token "perf-token"), 60 menu, 1 grup opsi. Idempotent.
insert into cash_accounts(id,name,kind) values('drawer','Laci','drawer') on conflict do nothing;
insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('perf','active_accepting','drawer',now(),1) on conflict do nothing;
insert into work_groups(id,name,version) values('WG1','Bar',1) on conflict do nothing;
insert into menu_categories(id,name,display_order,version) select 'C'||g,'Kategori '||g,g,1 from generate_series(1,4) g on conflict do nothing;
insert into menu_items(id,category_id,work_group_id,name,description,price_rp,display_order,version)
  select 'M'||g,'C'||(g%4+1),'WG1','Menu uji nomor '||g,'Deskripsi singkat menu nomor '||g,15000+g*500,g,1 from generate_series(1,60) g on conflict do nothing;
insert into option_groups(id,name,min_select,max_select,version) values('OG1','Gula',1,1,1) on conflict do nothing;
insert into menu_options(id,group_id,name,price_delta_rp,display_order) values('OP1','OG1','Normal',0,1),('OP2','OG1','Less',0,2) on conflict do nothing;
insert into menu_option_group_links(menu_id,group_id) select 'M'||g,'OG1' from generate_series(1,10) g on conflict do nothing;
insert into cafe_tables(id,name,qr_token_hash,version) values('PT1','Meja Uji',sha256('perf-token'::bytea),1) on conflict do nothing;
