#!/usr/bin/env bash
# Checks every screen of a fresh `make demo` at 390 and 768 px, light and dark:
# 0 axe-core violations, 0 Nu HTML Checker errors, and the weight of the group page and its longest views.
# Saves a screenshot of each screen, width and mode into $SHOTS (default: shots/now, git-ignored).
set -euo pipefail

MAX_WEIGHT=42000 # bytes, gzip -9 of HTML + CSS + JS + icons of /g/<secret>, ?past=all, /listings and a broad /search

# shellcheck source=scripts/ui-lib.sh
source "$(dirname "$0")/ui-lib.sh"
ensure_tools
shots=${SHOTS:-$repo/shots/now}
rm -rf "$shots"
start_demo

node "$repo/scripts/verify-ui.mjs" "$tools" "http://$addr$link" "$work/html" "$MAX_WEIGHT" "http://$addr$other" "$shots" "$work/demo.db"
java -jar "$tools/node_modules/vnu-jar/build/dist/vnu.jar" --errors-only "$work"/html/*.html
echo "vnu: 0 errors in $(ls "$work"/html/*.html | wc -l) pages"
