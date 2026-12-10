-- web_miss_at: the maker-site lookup last searched and found nothing.
-- web_miss_key: the allowed-site list it searched (a fingerprint), so adding
-- a maker's site retries its parts at once.
-- table_read_at: the AI last read Digikala's spec table for the gaps; a table
-- read that ran is not repeated.
ALTER TABLE digikala_parts
    ADD COLUMN web_miss_at timestamptz,
    ADD COLUMN web_miss_key text NOT NULL DEFAULT '',
    ADD COLUMN table_read_at timestamptz;

UPDATE digikala_parts SET table_read_at = read_at WHERE model <> 'go' AND model <> '';
