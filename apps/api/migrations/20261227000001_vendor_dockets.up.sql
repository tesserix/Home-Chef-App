CREATE TABLE vendor_dockets (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    revision bigint NOT NULL DEFAULT 1,
    state text NOT NULL CHECK (state IN ('editing','running','paused','ready','finished','delegated','expired')),
    plan jsonb NOT NULL,
    grant_id uuid,
    scope text,
    expires_at timestamptz,
    CHECK ((state IN ('running','delegated')) = (grant_id IS NOT NULL AND expires_at IS NOT NULL AND scope IS NOT NULL)),
    next_at timestamptz,
    attempts integer NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX vendor_dockets_due ON vendor_dockets(next_at) WHERE state IN ('running','delegated');
CREATE TABLE docket_photos (
    id uuid PRIMARY KEY,
    docket_id uuid NOT NULL REFERENCES vendor_dockets(id) ON DELETE CASCADE,
    jpeg bytea NOT NULL CHECK (octet_length(jpeg) <= 1048576)
);
CREATE INDEX docket_photos_owner ON docket_photos(docket_id);

-- Only the API can issue a grant. Keep its receipt after completion without
-- retaining the vendor's prompts, photos or any bearer credentials.
CREATE TABLE docket_grants (
    id uuid PRIMARY KEY,
    docket_id uuid NOT NULL REFERENCES vendor_dockets(id) ON DELETE CASCADE,
    scope text NOT NULL,
    revision bigint NOT NULL,
    granted_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    ended_at timestamptz,
    outcome text
);
CREATE INDEX docket_grants_owner ON docket_grants(docket_id);
