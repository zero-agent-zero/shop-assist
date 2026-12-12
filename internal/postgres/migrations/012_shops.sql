-- Multi-shop: parts and per-shop offers replace digikala_parts and the
-- catalog_parts table. Old data is not migrated; builds are cleared.
TRUNCATE build_selections, builds CASCADE;

DROP TABLE digikala_parts;
DROP TABLE catalog_parts CASCADE;

ALTER TABLE build_selections
    DROP CONSTRAINT build_selections_digikala_snapshot,
    DROP COLUMN digikala,
    DROP COLUMN price_source;

CREATE TABLE parts (
    id            bigserial PRIMARY KEY,
    category      text NOT NULL,
    brand         text NOT NULL DEFAULT '',
    model_key     text,                      -- NULL: not matched yet
    title         text NOT NULL,
    title_en      text NOT NULL DEFAULT '',
    specs         jsonb NOT NULL DEFAULT '{}',
    field_sources jsonb NOT NULL DEFAULT '{}',
    source_url    text NOT NULL DEFAULT '',
    -- the existing read bookkeeping, unchanged in meaning:
    ai_fields        text[] NOT NULL DEFAULT '{}',
    matches_category boolean NOT NULL DEFAULT true,
    model text NOT NULL DEFAULT '', parser_version int NOT NULL DEFAULT 0,
    read_at timestamptz, table_read_at timestamptz,
    web_miss_at timestamptz, web_miss_key text NOT NULL DEFAULT '',
    verified_at timestamptz,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    seen_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (category, model_key)
);
CREATE INDEX parts_category_recency ON parts (category, seen_at DESC, id);

CREATE TABLE offers (
    shop         text NOT NULL CHECK (shop ~ '^[a-z0-9-]{2,32}$'),
    listing_id   text NOT NULL,
    part_id      bigint NOT NULL REFERENCES parts ON DELETE CASCADE,
    title        text NOT NULL,
    url          text NOT NULL,
    image        text NOT NULL DEFAULT '',
    price_tomans bigint,                     -- NULL: not sellable
    in_stock     boolean NOT NULL,
    fetched_at   timestamptz,                -- when price_tomans was read
    checked_at   timestamptz NOT NULL,
    PRIMARY KEY (shop, listing_id)
);
CREATE INDEX offers_part ON offers (part_id, price_tomans);

ALTER TABLE build_selections
    ADD COLUMN part_id bigint REFERENCES parts ON DELETE SET NULL,
    ADD COLUMN offer jsonb;     -- snapshot {shop, listingId, title, url, image, priceTomans, inStock, fetchedAt, checkedAt}; NULL = manual price
