CREATE TABLE staff_users (
    id text PRIMARY KEY,
    username text NOT NULL UNIQUE,
    name text NOT NULL,
    role text NOT NULL CHECK (role IN ('cashier','admin')),
    password_hash text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE staff_sessions (
    id text PRIMARY KEY,
    user_id text NOT NULL REFERENCES staff_users(id),
    token_hash bytea NOT NULL UNIQUE,
    device_id text,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (expires_at > created_at)
);
CREATE INDEX staff_sessions_user_active_idx ON staff_sessions (user_id, expires_at) WHERE revoked_at IS NULL;

CREATE TABLE login_attempts (
    username text PRIMARY KEY,
    failures integer NOT NULL DEFAULT 0 CHECK (failures >= 0),
    locked_until timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cash_accounts (
    id text PRIMARY KEY,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('drawer','cafe')),
    active boolean NOT NULL DEFAULT true,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0)
);

CREATE TABLE operational_sessions (
    id text PRIMARY KEY,
    status text NOT NULL CHECK (status IN ('active_accepting','stopped_accepting','pending_close','closed')),
    cash_account_id text NOT NULL REFERENCES cash_accounts(id),
    opened_by text REFERENCES staff_users(id),
    closed_by text REFERENCES staff_users(id),
    physical_amount_rp bigint NOT NULL DEFAULT 0 CHECK (physical_amount_rp >= 0),
    difference_reason text NOT NULL DEFAULT '',
    opened_at timestamptz NOT NULL,
    closed_at timestamptz,
    version bigint NOT NULL CHECK (version > 0),
    CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);
CREATE UNIQUE INDEX operational_sessions_one_open_idx ON operational_sessions ((true)) WHERE status <> 'closed';

CREATE TABLE menu_categories (
    id text PRIMARY KEY,
    name text NOT NULL,
    display_order integer NOT NULL DEFAULT 0,
    active boolean NOT NULL DEFAULT true,
    version bigint NOT NULL CHECK (version > 0)
);
CREATE TABLE work_groups (
    id text PRIMARY KEY,
    name text NOT NULL,
    display_order integer NOT NULL DEFAULT 0,
    active boolean NOT NULL DEFAULT true,
    version bigint NOT NULL CHECK (version > 0)
);
CREATE TABLE menu_items (
    id text PRIMARY KEY,
    category_id text NOT NULL REFERENCES menu_categories(id),
    work_group_id text NOT NULL REFERENCES work_groups(id),
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    image_url text NOT NULL DEFAULT '',
    price_rp bigint NOT NULL CHECK (price_rp >= 0),
    display_order integer NOT NULL DEFAULT 0,
    available boolean NOT NULL DEFAULT true,
    active boolean NOT NULL DEFAULT true,
    version bigint NOT NULL CHECK (version > 0)
);
CREATE INDEX menu_items_catalog_idx ON menu_items (category_id, display_order, id) WHERE active;

CREATE TABLE option_groups (
    id text PRIMARY KEY,
    name text NOT NULL,
    min_select integer NOT NULL DEFAULT 0 CHECK (min_select >= 0),
    max_select integer NOT NULL CHECK (max_select > 0 AND max_select >= min_select),
    active boolean NOT NULL DEFAULT true,
    version bigint NOT NULL CHECK (version > 0)
);
CREATE TABLE menu_options (
    id text PRIMARY KEY,
    group_id text NOT NULL REFERENCES option_groups(id),
    name text NOT NULL,
    price_delta_rp bigint NOT NULL DEFAULT 0,
    display_order integer NOT NULL DEFAULT 0,
    active boolean NOT NULL DEFAULT true,
    UNIQUE (group_id, id)
);
CREATE TABLE menu_option_group_links (
    menu_id text NOT NULL REFERENCES menu_items(id),
    group_id text NOT NULL REFERENCES option_groups(id),
    display_order integer NOT NULL DEFAULT 0,
    PRIMARY KEY (menu_id, group_id)
);

CREATE TABLE cafe_tables (
    id text PRIMARY KEY,
    name text NOT NULL UNIQUE,
    qr_token_hash bytea NOT NULL UNIQUE,
    active boolean NOT NULL DEFAULT true,
    version bigint NOT NULL CHECK (version > 0)
);
CREATE TABLE customer_sessions (
    id text PRIMARY KEY,
    table_id text NOT NULL REFERENCES cafe_tables(id),
    token_hash bytea NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (expires_at > created_at)
);
CREATE INDEX customer_sessions_table_active_idx ON customer_sessions (table_id, expires_at) WHERE revoked_at IS NULL;

CREATE SEQUENCE order_code_sequence;
CREATE TABLE orders (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    operational_session_id text REFERENCES operational_sessions(id),
    customer_session_id text REFERENCES customer_sessions(id),
    table_id text REFERENCES cafe_tables(id),
    table_name_snapshot text NOT NULL DEFAULT '',
    service_type text NOT NULL CHECK (service_type IN ('dine_in','takeaway','reserve')),
    order_status text NOT NULL,
    payment_status text NOT NULL,
    queue_number integer CHECK (queue_number > 0),
    subtotal_rp bigint NOT NULL CHECK (subtotal_rp >= 0),
    takeaway_fee_rp bigint NOT NULL DEFAULT 0 CHECK (takeaway_fee_rp >= 0),
    total_rp bigint NOT NULL CHECK (total_rp >= 0),
    paid_rp bigint NOT NULL DEFAULT 0 CHECK (paid_rp >= 0),
    remaining_due_rp bigint NOT NULL CHECK (remaining_due_rp >= 0),
    notes text NOT NULL DEFAULT '',
    cancel_reason text NOT NULL DEFAULT '',
    source text NOT NULL DEFAULT 'table' CHECK (source IN ('table','counter')),
    rounding_mode text NOT NULL DEFAULT 'none' CHECK (rounding_mode IN ('none','up','down')),
    rounding_multiple_rp bigint NOT NULL DEFAULT 0 CHECK (rounding_multiple_rp >= 0),
    rounding_before_rp bigint NOT NULL DEFAULT 0 CHECK (rounding_before_rp >= 0),
    rounding_delta_rp bigint NOT NULL DEFAULT 0,
    rounding_revision bigint NOT NULL DEFAULT 0 CHECK (rounding_revision >= 0),
    checkout_started_at timestamptz,
    checkout_deadline_at timestamptz,
    received_at timestamptz,
    access_until timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    version bigint NOT NULL CHECK (version > 0)
);
CREATE UNIQUE INDEX orders_queue_number_idx ON orders (operational_session_id, queue_number) WHERE queue_number IS NOT NULL;
CREATE INDEX orders_active_idx ON orders (operational_session_id, order_status, received_at, id);
CREATE INDEX orders_customer_idx ON orders (customer_session_id, created_at DESC, id);

CREATE TABLE order_items (
    id text PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    menu_id text REFERENCES menu_items(id),
    work_group_id text NOT NULL REFERENCES work_groups(id),
    menu_name_snapshot text NOT NULL,
    quantity integer NOT NULL CHECK (quantity > 0),
    unit_price_rp bigint NOT NULL CHECK (unit_price_rp >= 0),
    total_rp bigint NOT NULL CHECK (total_rp >= 0),
    notes text NOT NULL DEFAULT ''
);
CREATE INDEX order_items_order_idx ON order_items (order_id, id);
CREATE TABLE order_item_options (
    order_item_id text NOT NULL REFERENCES order_items(id),
    option_id text REFERENCES menu_options(id),
    group_name_snapshot text NOT NULL,
    option_name_snapshot text NOT NULL,
    price_delta_rp bigint NOT NULL,
    PRIMARY KEY (order_item_id, option_name_snapshot)
);

CREATE TABLE payments (
    id text PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    method text NOT NULL CHECK (method IN ('cash','qris')),
    status text NOT NULL,
    amount_rp bigint NOT NULL CHECK (amount_rp > 0),
    cash_tendered_rp bigint NOT NULL DEFAULT 0 CHECK (cash_tendered_rp >= 0),
    cash_change_rp bigint NOT NULL DEFAULT 0 CHECK (cash_change_rp >= 0),
    -- '' not NULL: a NULL key would let the unique index below accept the same reference twice.
    receiving_account_key text NOT NULL DEFAULT '',
    provider_reference text,
    claimed_at timestamptz,
    verified_at timestamptz,
    verified_by text REFERENCES staff_users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    version bigint NOT NULL CHECK (version > 0)
);
CREATE UNIQUE INDEX payments_provider_reference_idx ON payments (receiving_account_key, provider_reference) WHERE provider_reference IS NOT NULL;
CREATE INDEX payments_order_idx ON payments (order_id, created_at, id);
CREATE INDEX payments_pending_idx ON payments (status, created_at, id) WHERE status IN ('pending','claimed');

CREATE TABLE payment_verifications (
    id text PRIMARY KEY,
    payment_id text NOT NULL REFERENCES payments(id),
    outcome text NOT NULL,
    actor_id text NOT NULL REFERENCES staff_users(id),
    reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE work_requirements (
    id text PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    work_group_id text NOT NULL REFERENCES work_groups(id),
    status text NOT NULL,
    required_quantity integer NOT NULL CHECK (required_quantity > 0),
    completed_quantity integer NOT NULL DEFAULT 0 CHECK (completed_quantity >= 0 AND completed_quantity <= required_quantity),
    delivered_quantity integer NOT NULL DEFAULT 0 CHECK (delivered_quantity >= 0 AND delivered_quantity <= completed_quantity),
    version bigint NOT NULL CHECK (version > 0),
    UNIQUE (order_id, work_group_id)
);
CREATE INDEX work_requirements_queue_idx ON work_requirements (work_group_id, status, id);
CREATE TABLE fulfillment_records (
    id text PRIMARY KEY,
    work_requirement_id text NOT NULL REFERENCES work_requirements(id),
    order_item_id text REFERENCES order_items(id),
    kind text NOT NULL CHECK (kind IN ('production','delivery')),
    quantity integer NOT NULL CHECK (quantity > 0),
    actor_id text NOT NULL REFERENCES staff_users(id),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE refunds (
    id text PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    source_payment_id text REFERENCES payments(id),
    status text NOT NULL,
    reason text NOT NULL,
    amount_rp bigint NOT NULL CHECK (amount_rp > 0),
    created_by text NOT NULL REFERENCES staff_users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    version bigint NOT NULL CHECK (version > 0)
);
CREATE INDEX refunds_order_idx ON refunds (order_id, created_at, id);
-- Corrections record what staff changed about an order after the money was
-- already taken. They never rewrite the original lines: the paid order stays
-- readable as it was, and the correction sits beside it with its reason.
CREATE TABLE order_corrections (
    id text PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    created_by text NOT NULL REFERENCES staff_users(id),
    kind text NOT NULL CHECK (kind IN ('item_replacement_equal','item_replacement_cheaper','note')),
    reason text NOT NULL CHECK (reason <> ''),
    amount_rp bigint NOT NULL DEFAULT 0 CHECK (amount_rp >= 0),
    item_lines text NOT NULL DEFAULT '',
    refund_id text REFERENCES refunds(id),
    created_at timestamptz NOT NULL,
    -- A cheaper replacement always owes the guest the difference, so it must
    -- carry both an amount and the refund that settles it.
    CHECK ((kind = 'item_replacement_cheaper') = (refund_id IS NOT NULL))
);
CREATE INDEX order_corrections_order_idx ON order_corrections (order_id, created_at, id);
CREATE TABLE refund_items (
    refund_id text NOT NULL REFERENCES refunds(id),
    order_item_id text NOT NULL REFERENCES order_items(id),
    quantity integer NOT NULL CHECK (quantity > 0),
    amount_rp bigint NOT NULL CHECK (amount_rp >= 0),
    PRIMARY KEY (refund_id, order_item_id)
);
CREATE TABLE refund_disbursements (
    id text PRIMARY KEY,
    refund_id text NOT NULL REFERENCES refunds(id),
    method text NOT NULL CHECK (method IN ('cash','qris')),
    amount_rp bigint NOT NULL CHECK (amount_rp > 0),
    actor_id text NOT NULL REFERENCES staff_users(id),
    actor_role text NOT NULL CHECK (actor_role IN ('cashier','admin')),
    reference text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cash_ledger_entries (
    id text PRIMARY KEY,
    cash_account_id text NOT NULL REFERENCES cash_accounts(id),
    operational_session_id text REFERENCES operational_sessions(id),
    payment_id text UNIQUE REFERENCES payments(id),
    refund_disbursement_id text UNIQUE REFERENCES refund_disbursements(id),
    transfer_id text,
    direction text NOT NULL CHECK (direction IN ('in','out','adjustment')),
    amount_rp bigint NOT NULL CHECK (amount_rp > 0),
    kind text NOT NULL,
    reason text NOT NULL,
    actor_id text NOT NULL REFERENCES staff_users(id),
    actor_role text NOT NULL CHECK (actor_role IN ('cashier','admin')),
    occurred_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cash_ledger_account_idx ON cash_ledger_entries (cash_account_id, occurred_at, id);
CREATE TABLE cash_counts (
    id text PRIMARY KEY,
    cash_account_id text NOT NULL REFERENCES cash_accounts(id),
    operational_session_id text REFERENCES operational_sessions(id),
    amount_rp bigint NOT NULL CHECK (amount_rp >= 0),
    expected_amount_rp bigint NOT NULL CHECK (expected_amount_rp >= 0),
    difference_rp bigint NOT NULL,
    count_type text NOT NULL,
    reason text NOT NULL DEFAULT '',
    actor_id text NOT NULL REFERENCES staff_users(id),
    actor_role text NOT NULL CHECK (actor_role IN ('cashier','admin')),
    counted_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE cash_transfers (
    id text PRIMARY KEY,
    source_account_id text NOT NULL REFERENCES cash_accounts(id),
    destination_account_id text NOT NULL REFERENCES cash_accounts(id),
    amount_rp bigint NOT NULL CHECK (amount_rp > 0),
    reason text NOT NULL,
    actor_id text NOT NULL REFERENCES staff_users(id),
    actor_role text NOT NULL CHECK (actor_role IN ('cashier','admin')),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (source_account_id <> destination_account_id)
);

CREATE TABLE cash_settings (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    cash_rounding_mode text NOT NULL CHECK (cash_rounding_mode IN ('none','up','down')),
    rounding_multiple_rp bigint NOT NULL CHECK (rounding_multiple_rp >= 0),
    takeaway_fee_rp bigint NOT NULL CHECK (takeaway_fee_rp >= 0),
    revision bigint NOT NULL CHECK (revision > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((cash_rounding_mode = 'none') = (rounding_multiple_rp = 0))
);
INSERT INTO cash_settings(id, cash_rounding_mode, rounding_multiple_rp, takeaway_fee_rp, revision)
    VALUES (true, 'none', 0, 2000, 1);

-- Dispatch records a ticket being handed to a work group. It is separate from
-- fulfillment_records because handing over a ticket is not the same event as
-- producing or delivering food, and a failed print must be retryable without
-- touching produced quantities.
CREATE TABLE work_dispatches (
    id text PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    work_group_id text NOT NULL REFERENCES work_groups(id),
    method text NOT NULL CHECK (method IN ('printed','manual')),
    actor_id text NOT NULL REFERENCES staff_users(id),
    dispatched_at timestamptz NOT NULL
);
CREATE INDEX work_dispatches_order_idx ON work_dispatches (order_id, work_group_id);

-- Emergency notes are what staff write down when the normal flow is
-- unavailable (printer dead, app offline) and the order must still be served.
-- They are keyed by the printed order code because the order row may not be
-- reachable at the time of writing.
CREATE TABLE emergency_notes (
    id text PRIMARY KEY,
    original_order_code text NOT NULL,
    match_order_id text REFERENCES orders(id),
    items text NOT NULL,
    created_by text NOT NULL REFERENCES staff_users(id),
    operational_session_id text REFERENCES operational_sessions(id),
    created_at timestamptz NOT NULL
);

CREATE TABLE print_jobs (
    id text PRIMARY KEY,
    order_id text REFERENCES orders(id),
    kind text NOT NULL,
    payload jsonb NOT NULL,
    status text NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz
);
CREATE INDEX print_jobs_pending_idx ON print_jobs (status, available_at, id) WHERE status IN ('pending','retry');

CREATE TABLE publication_state (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    position bigint NOT NULL DEFAULT 0 CHECK (position >= 0),
    -- epoch identifies this change log. A device holding a cursor from a
    -- restored or rebuilt database must be told to resync instead of silently
    -- skipping everything before its stale position.
    epoch text NOT NULL DEFAULT gen_random_uuid()::text
);
INSERT INTO publication_state(id, position) VALUES (true, 0);
CREATE TABLE processed_actions (
    scope_type text NOT NULL,
    scope_id text NOT NULL,
    action_id text NOT NULL,
    request_hash text NOT NULL,
    actor_id text NOT NULL,
    outcome text NOT NULL,
    response jsonb NOT NULL,
    change_position bigint NOT NULL CHECK (change_position > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (scope_type, scope_id, action_id)
);
CREATE TABLE change_log (
    position bigint PRIMARY KEY,
    entity_type text NOT NULL,
    entity_id text NOT NULL,
    operation text NOT NULL,
    payload jsonb NOT NULL,
    committed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX change_log_entity_idx ON change_log (entity_type, entity_id, position);
CREATE TABLE outbox_jobs (
    id text PRIMARY KEY,
    kind text NOT NULL,
    payload jsonb NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at timestamptz NOT NULL DEFAULT now(),
    locked_at timestamptz,
    locked_by text,
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz
);
CREATE INDEX outbox_jobs_claim_idx ON outbox_jobs (status, available_at, id) WHERE status IN ('pending','retry');

CREATE TABLE audit_log (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id text,
    actor_role text,
    action text NOT NULL,
    entity_type text NOT NULL,
    entity_id text NOT NULL,
    reason text NOT NULL DEFAULT '',
    metadata jsonb NOT NULL DEFAULT '{}',
    occurred_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_entity_idx ON audit_log (entity_type, entity_id, occurred_at, id);
