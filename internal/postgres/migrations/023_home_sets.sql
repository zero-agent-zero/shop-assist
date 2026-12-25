-- A household's set of appliances: one per account. Items are the owner's own
-- list, read and written whole. revision refuses a change made from an old copy.
CREATE TABLE home_sets (
    owner_id      bigint PRIMARY KEY REFERENCES accounts ON DELETE CASCADE,
    budget_tomans bigint CHECK (budget_tomans BETWEEN 0 AND 1000000000000),
    items         jsonb NOT NULL,
    revision      bigint NOT NULL,
    updated_at    timestamptz NOT NULL DEFAULT now()
);
