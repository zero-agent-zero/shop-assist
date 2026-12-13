-- Model keys now name the colour, so a black and a white case are two parts.
-- Keys are filled in again, from the titles, when a search next sees the part;
-- parts that already hold two colours are split then too.
UPDATE parts SET model_key = NULL;
