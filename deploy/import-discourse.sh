#!/bin/sh
# Import (or re-import) a Discourse dump into the running stack.
#   ./import-discourse.sh import/discourse.sql.gz          first import (target must be empty)
#   ./import-discourse.sh import/discourse.sql.gz -reset   replace ALL members and content
# The dump is made on the Discourse host with:
#   docker exec app su postgres -c "pg_dump -d discourse --no-owner --no-privileges \
#     --section=pre-data --section=data -t users -t user_emails -t user_passwords -t user_profiles \
#     -t uploads -t categories -t category_groups -t groups -t topics -t posts -t post_actions \
#     -t bookmarks -t topic_allowed_users" | gzip > discourse.sql.gz
# and /srv/nodeseek/uploads must hold a copy of shared/standalone/uploads.
set -eu
cd "$(dirname "$0")"
DUMP=${1:?usage: $0 dump.sql.gz [-reset]}
RESET=${2:-}
PW=$(grep '^POSTGRES_PASSWORD=' .env | cut -d= -f2)
psql() { docker compose exec -T postgres psql -v ON_ERROR_STOP=0 -q -U nodeseek "$@"; }

echo "== restoring dump into discourse_src"
psql -d nodeseek -c "DROP DATABASE IF EXISTS discourse_src" -c "CREATE DATABASE discourse_src"
gunzip -c "$DUMP" | sed '1{/^pg_dump/d}' | psql -d discourse_src >/dev/null
echo "== importing"
docker compose run --rm --no-deps --entrypoint /app/import-discourse app \
  -src "postgres://nodeseek:$PW@postgres:5432/discourse_src?sslmode=disable" -uploads /discourse-uploads $RESET
psql -d nodeseek -c "DROP DATABASE discourse_src"
docker compose exec -T redis redis-cli DEL cache:stats >/dev/null
echo "== done"
