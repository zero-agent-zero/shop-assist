ALTER TABLE build_selections
    ADD COLUMN price_source text NOT NULL DEFAULT 'manual' CHECK (price_source IN ('manual','digikala')),
    ADD COLUMN digikala jsonb,
    ADD CONSTRAINT build_selections_digikala_snapshot CHECK ((price_source = 'digikala') = (digikala IS NOT NULL));
