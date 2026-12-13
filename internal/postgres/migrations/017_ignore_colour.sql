-- A part's colour no longer counts: a black and a white case are one part.
-- Keys that name a colour are filled in again, from the titles, when a search
-- next sees the part, and "not the same" verdicts are asked again.
UPDATE parts SET model_key = NULL;
DELETE FROM listing_matches WHERE NOT same;
