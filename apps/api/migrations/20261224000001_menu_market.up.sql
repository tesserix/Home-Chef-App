CREATE TABLE menu_market_jobs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 chef_id uuid NOT NULL,
 dish text NOT NULL,
 city text NOT NULL,
 grams integer NOT NULL CHECK (grams BETWEEN 1 AND 10000),
 day date NOT NULL DEFAULT ((now() AT TIME ZONE 'UTC')::date),
 state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','done','failed')),
 attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
 next_at timestamptz NOT NULL DEFAULT now(),
 quotes jsonb,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (chef_id, dish, city, grams, day)
);
CREATE INDEX menu_market_due ON menu_market_jobs(next_at) WHERE state IN ('pending','running');
CREATE INDEX menu_market_expiry ON menu_market_jobs(created_at);
