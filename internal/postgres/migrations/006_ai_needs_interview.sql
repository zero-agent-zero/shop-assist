ALTER TABLE catalog_parts
    ADD COLUMN origin text NOT NULL DEFAULT 'seed' CHECK (origin IN ('seed','learned')),
    ADD COLUMN digikala_product_id bigint UNIQUE,
    ADD COLUMN learned_at timestamptz;
