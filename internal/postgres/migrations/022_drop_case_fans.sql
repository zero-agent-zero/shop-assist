-- Case fans were stored as cases (and could be as coolers): their titles hold
-- the word for case and the AI check took them for one. Search results with
-- such titles are now dropped in Go; the stored ones go here.
DELETE FROM offers o USING parts p
WHERE p.id = o.part_id AND p.category IN ('case', 'cooler')
    AND o.title ~* '(فن[ ‌]*کیس|case[ ]*fan)';
DELETE FROM parts
WHERE category IN ('case', 'cooler') AND title ~* '(فن[ ‌]*کیس|case[ ]*fan)';
