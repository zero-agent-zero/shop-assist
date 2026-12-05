ALTER TABLE build_selections DROP CONSTRAINT build_selections_category_check;
ALTER TABLE build_selections ADD CONSTRAINT build_selections_category_check
    CHECK (category IN ('case','motherboard','cpu','cooler','memory','storage','graphics','power'));

ALTER TABLE builds ADD COLUMN budget_tomans bigint CHECK (budget_tomans BETWEEN 0 AND 1000000000000);
ALTER TABLE builds ADD COLUMN share_token text UNIQUE;

-- Sessions and OTP rows are looked up by expiry during cleanup.
CREATE INDEX sessions_expires ON sessions(expires_at);
CREATE INDEX sessions_account ON sessions(account_id);
