-- Paper numbers are unique per operational session, ignoring case and padding (FR97).
create unique index emergency_notes_paper_number_uq on emergency_notes (coalesce(operational_session_id, ''), upper(btrim(original_order_code)));
