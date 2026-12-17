-- When the background last read the specs of a part nobody has chosen yet.
ALTER TABLE parts ADD COLUMN specs_checked_at timestamptz;

-- Some shops' tables call a micro-ATX board ATX; its name has an M after the
-- chipset ("B760M").
UPDATE parts SET specs = specs || '{"formFactor":"MATX"}'
WHERE category = 'motherboard' AND specs->>'formFactor' = 'ATX'
    AND title || ' ' || title_en ~* '\m[ABHPXZ][0-9]{2,3}M\M' AND title || ' ' || title_en !~* 'ITX';
