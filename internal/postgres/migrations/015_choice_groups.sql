-- What the interview's steps offer for each part group: the brands the shops
-- sell and, for drives, the sizes on sale. Read from the shops, refreshed in
-- the background twice a day; complete is false when a shop or the AI check
-- failed during the read.
CREATE TABLE choice_groups (
    name         text PRIMARY KEY,
    choices      jsonb NOT NULL,
    complete     boolean NOT NULL,
    refreshed_at timestamptz NOT NULL
);
