-- Hash of the guest's request, so a retry with the same Idempotency-Key but a
-- different basket is refused instead of silently returning the first order.
ALTER TABLE orders ADD COLUMN submission_hash bytea;
