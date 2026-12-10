ALTER TABLE ai_spec_reads RENAME TO digikala_parts;
ALTER TABLE digikala_parts
    ADD COLUMN title text NOT NULL DEFAULT '',
    ADD COLUMN title_en text NOT NULL DEFAULT '',
    ADD COLUMN brand text NOT NULL DEFAULT '',
    ADD COLUMN field_sources jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN source_url text NOT NULL DEFAULT '',
    ADD COLUMN first_seen_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN seen_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN verified_at timestamptz;

UPDATE digikala_parts p
SET first_seen_at = read_at,
    seen_at = read_at,
    field_sources = COALESCE((
        SELECT jsonb_object_agg(k, CASE
            WHEN k = ANY(p.ai_fields) OR (k = 'integratedGraphics' AND p.model <> 'go') THEN 'table'
            ELSE 'parsed' END)
        FROM jsonb_object_keys(p.specs) AS fields(k)
    ), '{}'::jsonb);

CREATE INDEX digikala_parts_category_recency ON digikala_parts (category, seen_at DESC, product_id);

ALTER TABLE build_selections
    ADD COLUMN field_sources jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN spec_source_url text NOT NULL DEFAULT '';
