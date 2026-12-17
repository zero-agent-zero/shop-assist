-- Titles with ™ or ® lost the model after the sign, so their parts were
-- searched and compared by the wrong name. Parts that one shop alone sells are
-- looked up again, and "not the same" verdicts asked again.
DELETE FROM listing_matches WHERE NOT same;
UPDATE parts SET compared_at = NULL;
