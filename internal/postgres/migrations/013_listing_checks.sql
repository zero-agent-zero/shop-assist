-- Search results are checked by the AI before they become parts. Parts stored
-- before that check include phone screens and laptops under PC slots, so the
-- part data is dropped and grows again from checked searches.
TRUNCATE build_selections, builds, offers, parts CASCADE;

-- listing_checks keeps the AI's verdict on whether a shop listing is the part
-- of a category, so a listing is asked about once.
CREATE TABLE listing_checks (
    shop       text NOT NULL,
    listing_id text NOT NULL,
    category   text NOT NULL,
    matches    boolean NOT NULL,
    checked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (shop, listing_id, category)
);
