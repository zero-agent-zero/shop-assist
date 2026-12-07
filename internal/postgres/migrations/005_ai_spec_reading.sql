ALTER TABLE build_selections ADD COLUMN ai_fields text[];

CREATE TABLE ai_spec_reads (
    product_id       bigint      NOT NULL,
    category         text        NOT NULL,
    specs            jsonb       NOT NULL,
    ai_fields        text[]      NOT NULL DEFAULT '{}',
    matches_category boolean     NOT NULL,
    model            text        NOT NULL,
    parser_version   integer     NOT NULL,
    read_at          timestamptz NOT NULL,
    PRIMARY KEY (product_id, category)
);
