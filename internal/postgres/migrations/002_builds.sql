CREATE TABLE builds (
    id text PRIMARY KEY,
    owner_id bigint NOT NULL REFERENCES accounts ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    updated_at timestamptz NOT NULL
);
CREATE INDEX builds_owner_updated ON builds(owner_id, updated_at DESC, id);

CREATE TABLE build_selections (
    build_id text NOT NULL REFERENCES builds ON DELETE CASCADE,
    category text NOT NULL CHECK (category IN ('cpu','motherboard','memory','graphics','storage','power','case')),
    catalog_id text REFERENCES catalog_parts(id) ON DELETE RESTRICT,
    custom_name text,
    specs jsonb NOT NULL,
    price_tomans bigint CHECK (price_tomans BETWEEN 0 AND 1000000000000),
    price_updated_at timestamptz,
    PRIMARY KEY (build_id, category),
    CHECK ((catalog_id IS NULL) <> (custom_name IS NULL)),
    CHECK ((price_tomans IS NULL) = (price_updated_at IS NULL))
);
