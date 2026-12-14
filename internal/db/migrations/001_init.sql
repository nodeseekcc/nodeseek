-- NodeSeek schema (PostgreSQL 14+)
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE IF NOT EXISTS members (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT        NOT NULL,
    email           TEXT,
    phone           TEXT,
    password_hash   TEXT        NOT NULL,
    coin            INTEGER     NOT NULL DEFAULT 0,
    stardust        INTEGER     NOT NULL DEFAULT 0,
    bio             TEXT,
    signature       TEXT,               -- markdown
    signature_html  TEXT,               -- rendered
    readme          TEXT,               -- markdown (rendered client side)
    is_admin        BOOLEAN     NOT NULL DEFAULT FALSE,
    telegram_id     BIGINT,
    telegram_detail JSONB,
    otp_secret      TEXT,
    otp_enabled     BOOLEAN     NOT NULL DEFAULT FALSE,
    custom_style    TEXT        NOT NULL DEFAULT '',
    style_updated   TIMESTAMPTZ,
    suspended_until TIMESTAMPTZ,
    hide_all        BOOLEAN     NOT NULL DEFAULT FALSE,
    invited_by      BIGINT,
    n_post          INTEGER     NOT NULL DEFAULT 0,
    n_comment       INTEGER     NOT NULL DEFAULT 0,
    n_follows       INTEGER     NOT NULL DEFAULT 0,
    n_fans          INTEGER     NOT NULL DEFAULT 0,
    n_collection    INTEGER     NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_active_at  TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS members_name_lower ON members (lower(name));
CREATE UNIQUE INDEX IF NOT EXISTS members_email_lower ON members (lower(email)) WHERE email IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS members_telegram ON members (telegram_id) WHERE telegram_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS roles (
    id           SERIAL PRIMARY KEY,
    name         TEXT NOT NULL UNIQUE,
    display_text TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS member_roles (
    member_id  BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    role_id    INTEGER     NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (member_id, role_id)
);

CREATE TABLE IF NOT EXISTS avatars (
    member_id  BIGINT PRIMARY KEY REFERENCES members (id) ON DELETE CASCADE,
    data       BYTEA       NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS categories (
    key            TEXT PRIMARY KEY,
    cn_text        TEXT    NOT NULL,
    icon           TEXT    NOT NULL DEFAULT '',
    description    TEXT    NOT NULL DEFAULT '',
    show_in_nav    BOOLEAN NOT NULL DEFAULT FALSE,
    admin_only     BOOLEAN NOT NULL DEFAULT FALSE,
    customizable   BOOLEAN NOT NULL DEFAULT FALSE,
    show_in_index  BOOLEAN NOT NULL DEFAULT TRUE,
    login_required BOOLEAN NOT NULL DEFAULT FALSE,
    post_fee       INTEGER NOT NULL DEFAULT 0,
    sort           INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS posts (
    id                BIGSERIAL PRIMARY KEY,
    member_id         BIGINT      NOT NULL REFERENCES members (id),
    category          TEXT        NOT NULL REFERENCES categories (key),
    title             TEXT        NOT NULL,
    rank              INTEGER     NOT NULL DEFAULT 0,    -- read permission (0 public, 1..6 level, 255 private)
    views             BIGINT      NOT NULL DEFAULT 0,
    comment_count     INTEGER     NOT NULL DEFAULT 1,    -- includes floor 0
    next_floor        INTEGER     NOT NULL DEFAULT 1,
    last_comment_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_commenter_id BIGINT      NOT NULL,
    last_floor        INTEGER     NOT NULL DEFAULT 0,
    pinned            BOOLEAN     NOT NULL DEFAULT FALSE,
    locked            BOOLEAN     NOT NULL DEFAULT FALSE,
    award             BOOLEAN     NOT NULL DEFAULT FALSE,
    is_announcement   BOOLEAN     NOT NULL DEFAULT FALSE,
    rotate            BOOLEAN     NOT NULL DEFAULT FALSE, -- shown in the homepage carousel
    deleted           BOOLEAN     NOT NULL DEFAULT FALSE,
    collection_count  INTEGER     NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS posts_reply ON posts (last_comment_at DESC) WHERE NOT deleted;
CREATE INDEX IF NOT EXISTS posts_created ON posts (created_at DESC) WHERE NOT deleted;
CREATE INDEX IF NOT EXISTS posts_cat_reply ON posts (category, last_comment_at DESC) WHERE NOT deleted;
CREATE INDEX IF NOT EXISTS posts_cat_created ON posts (category, created_at DESC) WHERE NOT deleted;
CREATE INDEX IF NOT EXISTS posts_member ON posts (member_id, created_at DESC);
CREATE INDEX IF NOT EXISTS posts_award ON posts (created_at DESC) WHERE award AND NOT deleted;
CREATE INDEX IF NOT EXISTS posts_title_trgm ON posts USING gin (title gin_trgm_ops);

CREATE TABLE IF NOT EXISTS comments (
    id            BIGSERIAL PRIMARY KEY,
    post_id       BIGINT      NOT NULL REFERENCES posts (id),
    member_id     BIGINT      NOT NULL REFERENCES members (id),
    floor         INTEGER     NOT NULL,
    markdown      TEXT        NOT NULL,
    html          TEXT        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    edited_at     TIMESTAMPTZ,
    edited_by     BIGINT,
    pinned        BOOLEAN     NOT NULL DEFAULT FALSE,
    hidden        BOOLEAN     NOT NULL DEFAULT FALSE,
    deleted       BOOLEAN     NOT NULL DEFAULT FALSE,
    like_count    INTEGER     NOT NULL DEFAULT 0,
    dislike_count INTEGER     NOT NULL DEFAULT 0,
    upvote_count  INTEGER     NOT NULL DEFAULT 0,
    UNIQUE (post_id, floor)
);
CREATE INDEX IF NOT EXISTS comments_member ON comments (member_id, created_at DESC);

CREATE TABLE IF NOT EXISTS comment_reactions (
    comment_id BIGINT      NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
    member_id  BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    kind       TEXT        NOT NULL, -- like | dislike | upvote
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, member_id, kind)
);

CREATE TABLE IF NOT EXISTS collections (
    member_id  BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    post_id    BIGINT      NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (member_id, post_id)
);

CREATE TABLE IF NOT EXISTS follows (
    follower_id BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    followee_id BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (follower_id, followee_id)
);
CREATE INDEX IF NOT EXISTS follows_followee ON follows (followee_id, created_at DESC);

CREATE TABLE IF NOT EXISTS block_list (
    member_id  BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    blocked_id BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (member_id, blocked_id)
);

CREATE TABLE IF NOT EXISTS notifications (
    id           BIGSERIAL PRIMARY KEY,
    member_id    BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE, -- receiver
    kind         TEXT        NOT NULL,                                             -- reply | atme
    comment_id   BIGINT      NOT NULL,
    post_id      BIGINT      NOT NULL,
    floor_id     INTEGER     NOT NULL,
    commenter_id BIGINT      NOT NULL,
    viewed       BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS notifications_member ON notifications (member_id, kind, id DESC);
CREATE INDEX IF NOT EXISTS notifications_unread ON notifications (member_id, kind) WHERE NOT viewed;

CREATE TABLE IF NOT EXISTS messages (
    id          BIGSERIAL PRIMARY KEY,
    sender_id   BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    receiver_id BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    content     TEXT        NOT NULL,
    is_markdown BOOLEAN     NOT NULL DEFAULT FALSE,
    viewed      BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS messages_pair ON messages (LEAST(sender_id, receiver_id), GREATEST(sender_id, receiver_id), id DESC);
CREATE INDEX IF NOT EXISTS messages_receiver_unread ON messages (receiver_id) WHERE NOT viewed;

CREATE TABLE IF NOT EXISTS coin_logs (
    id         BIGSERIAL PRIMARY KEY,
    member_id  BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    diff       INTEGER     NOT NULL,
    balance    INTEGER     NOT NULL,
    reason     TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS coin_logs_member ON coin_logs (member_id, id DESC);

CREATE TABLE IF NOT EXISTS stardust_logs (
    id         BIGSERIAL PRIMARY KEY,
    member_id  BIGINT      NOT NULL,
    peer_id    BIGINT      NOT NULL DEFAULT 0,
    type       TEXT        NOT NULL,
    diff       INTEGER     NOT NULL,
    result     INTEGER     NOT NULL,
    ref_id     BIGINT      NOT NULL DEFAULT 10,
    comment_id BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS stardust_logs_member ON stardust_logs (member_id, ref_id, id DESC);

CREATE TABLE IF NOT EXISTS attendance (
    id         BIGSERIAL PRIMARY KEY,
    member_id  BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    day_id     INTEGER     NOT NULL,
    gain       INTEGER     NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (member_id, day_id)
);
CREATE INDEX IF NOT EXISTS attendance_day ON attendance (day_id, id);

CREATE TABLE IF NOT EXISTS invite_codes (
    code       TEXT PRIMARY KEY,
    member_id  BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    used_by    BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    used_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS invite_codes_member ON invite_codes (member_id, created_at DESC);

CREATE TABLE IF NOT EXISTS votes (
    id         BIGSERIAL PRIMARY KEY,
    member_id  BIGINT      NOT NULL REFERENCES members (id),
    title      TEXT        NOT NULL,
    multiple   BOOLEAN     NOT NULL DEFAULT FALSE,
    is_public  BOOLEAN     NOT NULL DEFAULT TRUE,
    locked     BOOLEAN     NOT NULL DEFAULT FALSE,
    deleted    BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS vote_items (
    id      BIGSERIAL PRIMARY KEY,
    vote_id BIGINT  NOT NULL REFERENCES votes (id) ON DELETE CASCADE,
    text    TEXT    NOT NULL,
    sort    INTEGER NOT NULL,
    count   INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS vote_records (
    vote_id    BIGINT      NOT NULL REFERENCES votes (id) ON DELETE CASCADE,
    item_id    BIGINT      NOT NULL REFERENCES vote_items (id) ON DELETE CASCADE,
    member_id  BIGINT      NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (item_id, member_id)
);
CREATE INDEX IF NOT EXISTS vote_records_vote ON vote_records (vote_id, member_id);

CREATE TABLE IF NOT EXISTS rulings (
    id               BIGSERIAL PRIMARY KEY,
    request          TEXT        NOT NULL,
    admin_member_id  BIGINT      NOT NULL,
    target_member_id BIGINT      NOT NULL,
    post_id          BIGINT      NOT NULL DEFAULT -1,
    comment_id       BIGINT      NOT NULL DEFAULT -1,
    floor_index      INTEGER     NOT NULL DEFAULT -1,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS rulings_target ON rulings (target_member_id, id DESC);

CREATE TABLE IF NOT EXISTS signin_history (
    id         BIGSERIAL PRIMARY KEY,
    member_id  BIGINT      NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    ip         TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS signin_history_member ON signin_history (member_id, id DESC);

CREATE TABLE IF NOT EXISTS preferences (
    member_id BIGINT NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    key       TEXT   NOT NULL,
    value     JSONB  NOT NULL,
    PRIMARY KEY (member_id, key)
);

CREATE TABLE IF NOT EXISTS homepage_prefs (
    member_id     BIGINT  NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    category      TEXT    NOT NULL,
    show_in_index BOOLEAN NOT NULL,
    PRIMARY KEY (member_id, category)
);

CREATE TABLE IF NOT EXISTS promotions (
    id      BIGSERIAL PRIMARY KEY,
    target  TEXT    NOT NULL,
    img     TEXT    NOT NULL,
    title   TEXT    NOT NULL,
    sort    INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE IF NOT EXISTS friend_links (
    id    BIGSERIAL PRIMARY KEY,
    name  TEXT    NOT NULL,
    url   TEXT    NOT NULL,
    icon      TEXT    NOT NULL,
    in_footer BOOLEAN NOT NULL DEFAULT FALSE,
    sort      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS providers (
    id        BIGSERIAL PRIMARY KEY,
    name      TEXT    NOT NULL,
    member_id BIGINT,
    logo      TEXT    NOT NULL,
    sort      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS site_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT        NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
