-- The AI's verdict on whether two shops' listings are the same product, kept
-- so a pair is asked about once. A pair is stored once, the smaller
-- "shop:id" first.
CREATE TABLE listing_matches (
    shop_a       text NOT NULL,
    listing_a    text NOT NULL,
    shop_b       text NOT NULL,
    listing_b    text NOT NULL,
    same         boolean NOT NULL,
    checked_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (shop_a, listing_a, shop_b, listing_b)
);
