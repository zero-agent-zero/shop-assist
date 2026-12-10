ALTER TABLE catalog_parts DROP CONSTRAINT catalog_parts_origin_check;
ALTER TABLE catalog_parts ALTER COLUMN origin DROP DEFAULT;
UPDATE catalog_parts SET origin = 'retired' WHERE origin = 'seed';
ALTER TABLE catalog_parts ADD CONSTRAINT catalog_parts_origin_check
    CHECK (origin IN ('retired', 'learned', 'user'));

-- Bring verified products from the old catalog into the same store as table
-- reads. An existing row may already have more fields and newer provenance.
INSERT INTO digikala_parts (
    product_id, category, specs, ai_fields, matches_category, model,
    parser_version, read_at, title, brand, field_sources, source_url,
    first_seen_at, seen_at, verified_at
)
SELECT c.digikala_product_id, c.category, c.specs, ARRAY(SELECT jsonb_object_keys(c.specs)),
    true, 'verified', 4, c.learned_at, c.manufacturer || ' ' || c.model, c.manufacturer,
    coalesce((SELECT jsonb_object_agg(key, 'web'::text) FROM jsonb_object_keys(c.specs) AS key), '{}'::jsonb),
    c.source_url, c.learned_at, c.learned_at, c.learned_at
FROM catalog_parts c
WHERE c.origin = 'learned' AND c.digikala_product_id IS NOT NULL AND c.learned_at IS NOT NULL
ON CONFLICT (product_id, category) DO UPDATE SET
    specs = excluded.specs || digikala_parts.specs,
    brand = coalesce(nullif(digikala_parts.brand, ''), excluded.brand),
    title = coalesce(nullif(digikala_parts.title, ''), excluded.title),
    field_sources = excluded.field_sources || digikala_parts.field_sources,
    source_url = coalesce(nullif(digikala_parts.source_url, ''), excluded.source_url),
    verified_at = greatest(digikala_parts.verified_at, excluded.verified_at);
