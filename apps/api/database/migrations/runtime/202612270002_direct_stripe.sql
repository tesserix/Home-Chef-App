ALTER TABLE orders ADD COLUMN IF NOT EXISTS stripe_direct_account text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS stripe_direct_sandboxes (
    chef_id uuid NOT NULL,
    country varchar(2) NOT NULL CHECK (country IN ('AU', 'NZ')),
    account_id text NOT NULL,
    intent_id text,
    paid_at timestamptz,
    created_at timestamptz,
    updated_at timestamptz,
    PRIMARY KEY (chef_id, country)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_stripe_direct_sandboxes_account_id
    ON stripe_direct_sandboxes (account_id);
