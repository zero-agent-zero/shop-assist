CREATE TABLE accounts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    phone text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL
);

CREATE TABLE otp_challenges (
    phone text PRIMARY KEY,
    digest bytea NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    attempts integer NOT NULL DEFAULT 0,
    consumed boolean NOT NULL DEFAULT false
);

CREATE TABLE auth_limits (
    scope text NOT NULL,
    subject text NOT NULL,
    started_at timestamptz NOT NULL,
    attempts integer NOT NULL,
    PRIMARY KEY (scope, subject)
);

CREATE TABLE sessions (
    digest bytea PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES accounts ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

CREATE TABLE catalog_parts (
    id text PRIMARY KEY,
    category text NOT NULL,
    manufacturer text NOT NULL,
    model text NOT NULL,
    source_url text NOT NULL,
    specs jsonb NOT NULL
);
