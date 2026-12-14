#!/bin/sh
# Builds internal/markdown/js/nsk_markdown.js: the markdown-it plugins cut out
# of the frontend bundle, plus this project's glue (nsk_glue.js.part), so the
# server renders posts exactly like the editor preview.
set -eu
cd "$(dirname "$0")/.."
src=web/public/assets/markdownEditor-DE42L09T.js
out=internal/markdown/js/nsk_markdown.js
if [ ! -f "$src" ]; then
	echo "missing $src: copy the frontend assets into web/public first (see README)" >&2
	exit 1
fi
# The byte offsets below only hold for this exact bundle.
echo "2bfa597f5470cbcc0190bf407bfac7445026efd2c1525e41e1c656fff2387aaf  $src" | sha256sum -c - >/dev/null 2>&1 || {
	echo "$src does not match the expected bundle" >&2
	exit 1
}
{
	printf '%s\n' '// AUTO-EXTRACTED from site/assets/markdownEditor-DE42L09T.js (offsets 18593..1060704)' \
		'"use strict";' "const markdownit = require('./markdown-it-13.0.1.min.js');" '(function(){'
	tail -c +18594 "$src" | head -c 1042111
	cat internal/markdown/js/nsk_glue.js.part
} >"$out.tmp"
mv "$out.tmp" "$out"
echo "wrote $out"
