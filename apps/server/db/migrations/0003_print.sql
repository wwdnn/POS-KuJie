-- Print intent and attempt audit. Bluetooth stays on Android; the server only
-- keeps what the device reports. The 0001 placeholder was never written to.
DROP TABLE print_jobs;

-- A job is the intent to print one snapshot. A reprint is a new job pointing
-- at the root job it repeats. ids come from the device so a resent action is
-- recognised instead of duplicated.
CREATE TABLE print_jobs (
    id text PRIMARY KEY,
    order_id text REFERENCES orders(id),
    kind text NOT NULL CHECK (kind IN ('kitchen_ticket','receipt','test')),
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    original_job_id text REFERENCES print_jobs(id),
    printer_address text NOT NULL DEFAULT '',
    created_by text NOT NULL REFERENCES staff_users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    -- a test print belongs to no transaction, every other kind to exactly one order
    CHECK ((kind = 'test') = (order_id IS NULL)),
    CHECK (original_job_id IS NULL OR original_job_id <> id)
);
CREATE INDEX print_jobs_order_idx ON print_jobs (order_id, created_at, id);

-- Attempts are append only. The job status is derived from the latest one, so
-- a failed print never rewrites history and unknown is never retried by code.
CREATE TABLE print_attempts (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES print_jobs(id),
    state text NOT NULL CHECK (state IN ('success','failed','unknown','manual')),
    error text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    recipient text NOT NULL DEFAULT '',
    actor_id text NOT NULL REFERENCES staff_users(id),
    occurred_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    CHECK (state <> 'manual' OR (reason <> '' AND recipient <> ''))
);
CREATE INDEX print_attempts_job_idx ON print_attempts (job_id, recorded_at, id);

CREATE FUNCTION print_attempts_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'print_attempts is append only';
END $$;
CREATE TRIGGER print_attempts_no_change BEFORE UPDATE OR DELETE ON print_attempts
    FOR EACH ROW EXECUTE FUNCTION print_attempts_immutable();
