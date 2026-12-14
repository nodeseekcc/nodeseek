-- Old Discourse URLs (/t/slug/topic/post_number, /u/username, /c/slug) keep
-- working after the import: topics keep their ids, and this table maps the
-- Discourse post numbers to floors.
CREATE TABLE IF NOT EXISTS legacy_post_map (
    topic_id    BIGINT NOT NULL,
    post_number INT    NOT NULL,
    floor       INT    NOT NULL,
    PRIMARY KEY (topic_id, post_number)
);
CREATE TABLE IF NOT EXISTS legacy_category_map (
    slug TEXT PRIMARY KEY, -- Discourse slug, or the numeric id as text
    key  TEXT NOT NULL
);
