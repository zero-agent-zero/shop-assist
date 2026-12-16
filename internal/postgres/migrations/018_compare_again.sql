-- Titles are now compared by maker, model and attributes. Keys are filled in
-- again when a search next sees the part, and "not the same" verdicts, given
-- when one of a shop's two listings of a product was always left out, are
-- asked again.
UPDATE parts SET model_key = NULL;
DELETE FROM listing_matches WHERE NOT same;

-- Laptop memory and two-stick kits were joined to single desktop sticks of the
-- same model. They are dropped from those parts; a search stores them again.
DELETE FROM offers o USING parts p
WHERE p.id = o.part_id AND p.category = 'memory'
    AND o.title ~* '(لپ[ ‌]?تاپ|so-?dimm|دو[ ‌]?کاناله)'
    AND EXISTS (SELECT 1 FROM offers x WHERE x.part_id = o.part_id
        AND x.title !~* '(لپ[ ‌]?تاپ|so-?dimm|دو[ ‌]?کاناله)');

-- When the background last looked for the part in the shops missing from it.
ALTER TABLE parts ADD COLUMN compared_at timestamptz;
