CREATE TABLE IF NOT EXISTS stripe_credentials (
    scope varchar(255) PRIMARY KEY,
    ciphertext bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
