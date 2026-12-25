-- An account keeps several home lists, each with a name of its own. The id is
-- made by the browser, as a list can be older than the account. The name is
-- empty for a list never named. The one list per account this replaces was
-- never released.
DROP TABLE home_sets;
CREATE TABLE home_sets (
    owner_id      bigint NOT NULL REFERENCES accounts ON DELETE CASCADE,
    id            text NOT NULL,
    name          text NOT NULL,
    budget_tomans bigint CHECK (budget_tomans BETWEEN 0 AND 1000000000000),
    items         jsonb NOT NULL,
    revision      bigint NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner_id, id)
);
