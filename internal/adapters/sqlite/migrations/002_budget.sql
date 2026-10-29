CREATE TABLE IF NOT EXISTS budgets (
    id TEXT NOT NULL PRIMARY KEY,
    limit_micros INTEGER NOT NULL,
    spent_micros INTEGER NOT NULL,
    reserved_micros INTEGER NOT NULL,
    blocked_reason TEXT NOT NULL DEFAULT '',
    currency TEXT NOT NULL DEFAULT 'USD'
);

CREATE TABLE IF NOT EXISTS budget_reservations (
    budget_id TEXT NOT NULL,
    attempt_id TEXT NOT NULL,
    analysis_id TEXT NOT NULL,
    amount_micros INTEGER NOT NULL,
    model TEXT NOT NULL,
    token_ceiling INTEGER NOT NULL,
    price_snapshot TEXT NOT NULL,
    payload_hash TEXT NOT NULL,
    status TEXT NOT NULL,
    actual_micros INTEGER,
    PRIMARY KEY (budget_id, attempt_id),
    FOREIGN KEY (budget_id) REFERENCES budgets (id)
);
