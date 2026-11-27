-- =============================================================================
-- 0006 — Subscriptions history: keep what was last known of an order.
-- =============================================================================

-- seats_total / seats_available describe the pool at the last refresh and read
-- 0 as soon as an order is ended or cancelled. The history keeps the last
-- pool size read while the order was usable, and when it was read.
ALTER TABLE subscriptions
    ADD COLUMN seats_last_known INT NOT NULL DEFAULT 0,
    ADD COLUMN seats_known_at   TIMESTAMPTZ,
    -- every line item of the order is cancelled (as reported by Google)
    ADD COLUMN cancelled        BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE subscriptions SET seats_last_known = seats_total, seats_known_at = last_seen_at WHERE seats_total > 0;
