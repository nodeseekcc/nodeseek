-- Admin console, full-text search, risk control and AI integration.

-- Moderation queue: pending content is visible only to its author and admins.
ALTER TABLE posts    ADD COLUMN IF NOT EXISTS pending BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE comments ADD COLUMN IF NOT EXISTS pending BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE comments ADD COLUMN IF NOT EXISTS review_note TEXT;  -- why it was flagged
ALTER TABLE comments ADD COLUMN IF NOT EXISTS ip TEXT;           -- poster address
CREATE INDEX IF NOT EXISTS comments_pending ON comments (created_at DESC) WHERE pending;
CREATE INDEX IF NOT EXISTS posts_pending ON posts (created_at DESC) WHERE pending;

-- Full-text search. Vectors are built by the application (CJK bigrams +
-- words); NULL means "needs (re)indexing" and is picked up by a background job.
ALTER TABLE posts    ADD COLUMN IF NOT EXISTS search_vec tsvector;
ALTER TABLE comments ADD COLUMN IF NOT EXISTS search_vec tsvector;
CREATE INDEX IF NOT EXISTS posts_search ON posts USING gin (search_vec);
CREATE INDEX IF NOT EXISTS comments_search ON comments USING gin (search_vec);
CREATE INDEX IF NOT EXISTS posts_unindexed ON posts (id) WHERE search_vec IS NULL;
CREATE INDEX IF NOT EXISTS comments_unindexed ON comments (id) WHERE search_vec IS NULL;

-- AI thread summary (admin console).
ALTER TABLE posts ADD COLUMN IF NOT EXISTS ai_summary TEXT;
ALTER TABLE posts ADD COLUMN IF NOT EXISTS ai_summary_at TIMESTAMPTZ;

ALTER TABLE members ADD COLUMN IF NOT EXISTS register_ip TEXT;

CREATE TABLE IF NOT EXISTS sensitive_words (
    id          BIGSERIAL PRIMARY KEY,
    word        TEXT        NOT NULL,
    action      TEXT        NOT NULL DEFAULT 'review', -- block | review | replace
    replacement TEXT        NOT NULL DEFAULT '***',
    hits        INTEGER     NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS sensitive_words_word ON sensitive_words (lower(word));

CREATE TABLE IF NOT EXISTS ip_bans (
    id         BIGSERIAL PRIMARY KEY,
    cidr       CIDR        NOT NULL,
    scope      TEXT        NOT NULL DEFAULT 'write', -- write (register/login/post) | all (every request)
    reason     TEXT        NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    created_by BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS risk_events (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT        NOT NULL, -- sensitive_word | link_limit | duplicate | new_account | low_level | rate_limit | ip_ban | register_limit | email_domain | ai_flag
    action      TEXT        NOT NULL, -- block | review | replace | log
    member_id   BIGINT,
    ip          TEXT,
    target_type TEXT,                 -- post | comment | register | login
    target_id   BIGINT,
    detail      TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS risk_events_created ON risk_events (created_at DESC);
CREATE INDEX IF NOT EXISTS risk_events_member ON risk_events (member_id, created_at DESC);

CREATE TABLE IF NOT EXISTS admin_logs (
    id         BIGSERIAL PRIMARY KEY,
    admin_id   BIGINT      NOT NULL,
    action     TEXT        NOT NULL,
    target     TEXT        NOT NULL DEFAULT '',
    detail     TEXT        NOT NULL DEFAULT '',
    ip         TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS admin_logs_created ON admin_logs (created_at DESC);

CREATE TABLE IF NOT EXISTS ai_logs (
    id            BIGSERIAL PRIMARY KEY,
    feature       TEXT        NOT NULL, -- moderation | summary | test
    provider      TEXT        NOT NULL,
    model         TEXT        NOT NULL,
    target_type   TEXT,
    target_id     BIGINT,
    status        TEXT        NOT NULL, -- ok | error | refusal
    verdict       TEXT,
    input_tokens  INTEGER     NOT NULL DEFAULT 0,
    output_tokens INTEGER     NOT NULL DEFAULT 0,
    latency_ms    INTEGER     NOT NULL DEFAULT 0,
    error         TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ai_logs_created ON ai_logs (created_at DESC);
