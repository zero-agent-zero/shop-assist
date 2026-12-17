-- When the maker's site was asked for all of a part's specs. Each part is
-- asked once; what the site does not have stays as the shops give it.
ALTER TABLE parts ADD COLUMN maker_read_at timestamptz;

-- Stored parts have their specs from the shops' tables: ask for them all.
UPDATE parts SET specs_checked_at = NULL;
