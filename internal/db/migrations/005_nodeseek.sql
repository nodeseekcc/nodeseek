-- Remote identity is independent of the (possibly suffixed) local name.
ALTER TABLE members ADD COLUMN ns_uid bigint UNIQUE CHECK (ns_uid > 0),
    ADD COLUMN ns_claimed_at timestamptz;
ALTER TABLE posts ADD COLUMN ns_post_id bigint UNIQUE CHECK (ns_post_id > 0);
-- Persist discoveries before fetching any thread. A slow thread gets one
-- page per turn so it cannot starve new discussions.
CREATE TABLE ns_queue (
    remote_id bigint PRIMARY KEY,
    activity text NOT NULL,
    page integer NOT NULL DEFAULT 1,
    refresh boolean NOT NULL DEFAULT false,
    due timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ns_queue_due ON ns_queue (refresh, due, remote_id);

-- Resume across a long outage without fetching an unbounded list in one run.
CREATE TABLE ns_scan (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    boundary bigint NOT NULL DEFAULT 0,
    resume_page integer NOT NULL DEFAULT 1
);
INSERT INTO ns_scan DEFAULT VALUES;
-- Remote floors need not match local floors when both sites receive replies.
ALTER TABLE comments ADD COLUMN ns_comment_id bigint;
CREATE UNIQUE INDEX comments_ns_id ON comments (post_id, ns_comment_id)
    WHERE ns_comment_id IS NOT NULL;
