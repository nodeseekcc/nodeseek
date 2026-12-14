-- User reports. Reports on the same content are grouped into one case; the
-- case is reviewed by AI first and can be re-reviewed by a moderator.

CREATE TABLE IF NOT EXISTS report_cases (
    id               BIGSERIAL PRIMARY KEY,
    comment_id       BIGINT NOT NULL REFERENCES comments(id) ON DELETE CASCADE, -- floor 0 = the post
    post_id          BIGINT NOT NULL,
    floor            INT NOT NULL,
    target_member_id BIGINT,
    status           TEXT NOT NULL DEFAULT 'open',    -- open: needs a moderator | ai_closed: decided by AI | closed: decided by a moderator
    outcome          TEXT,                            -- upheld | dismissed
    report_count     INT NOT NULL DEFAULT 0,
    ai_status        TEXT NOT NULL DEFAULT 'skipped', -- queued | running | done | error | skipped
    ai_verdict       TEXT,                            -- pass | review | reject
    ai_categories    TEXT[] NOT NULL DEFAULT '{}',
    ai_reason        TEXT,
    ai_at            TIMESTAMPTZ,
    auto_hidden      BOOLEAN NOT NULL DEFAULT false,  -- content was hidden (pending) because of this case
    decided_by       BIGINT REFERENCES members(id) ON DELETE SET NULL,
    decided_at       TIMESTAMPTZ,
    decision_note    TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- at most one unfinished case per piece of content
CREATE UNIQUE INDEX IF NOT EXISTS report_cases_active ON report_cases (comment_id) WHERE status <> 'closed';
CREATE INDEX IF NOT EXISTS report_cases_status ON report_cases (status, id);
CREATE INDEX IF NOT EXISTS report_cases_member ON report_cases (target_member_id);

CREATE TABLE IF NOT EXISTS reports (
    id          BIGSERIAL PRIMARY KEY,
    case_id     BIGINT NOT NULL REFERENCES report_cases(id) ON DELETE CASCADE,
    comment_id  BIGINT NOT NULL,
    reporter_id BIGINT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
    reason      TEXT NOT NULL,
    detail      TEXT NOT NULL DEFAULT '',
    ip          TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (comment_id, reporter_id)
);
CREATE INDEX IF NOT EXISTS reports_case ON reports (case_id);
CREATE INDEX IF NOT EXISTS reports_reporter ON reports (reporter_id, created_at);
