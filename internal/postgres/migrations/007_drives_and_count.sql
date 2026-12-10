ALTER TABLE build_selections
    ADD COLUMN position smallint NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 3),
    ADD COLUMN quantity smallint NOT NULL DEFAULT 1 CHECK (quantity BETWEEN 1 AND 4),
    ADD CONSTRAINT build_selections_position_storage CHECK (position = 0 OR category = 'storage'),
    ADD CONSTRAINT build_selections_quantity_memory CHECK (quantity = 1 OR category = 'memory');
ALTER TABLE build_selections DROP CONSTRAINT build_selections_pkey;
ALTER TABLE build_selections ADD PRIMARY KEY (build_id, category, position);
