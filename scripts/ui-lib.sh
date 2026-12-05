# shellcheck shell=bash
# Sourced by verify-ui.sh and measure-scroll.sh, which set `set -euo pipefail`.
# start_demo creates $work and owns the only EXIT trap: callers set no trap and keep files under $work.

PLAYWRIGHT_VERSION=1.64.1
AXE_VERSION=4.14.0
VNU_VERSION=26.11.3

repo=$(git rev-parse --show-toplevel)
# Shared by every worktree: tools live in the main checkout's bin/tools (git-ignored).
tools=$(cd "$(git rev-parse --git-common-dir)/.." && pwd)/bin/tools
export PLAYWRIGHT_BROWSERS_PATH="$tools/browsers"

ensure_tools() {
	local stamp="$tools/.versions-$PLAYWRIGHT_VERSION-$AXE_VERSION-$VNU_VERSION-chromium"
	[[ -e $stamp ]] && return
	echo "installing verification tools into $tools"
	mkdir -p "$tools"
	npm_config_cache="$tools/.npm-cache" npm install --silent --no-audit --no-fund --prefix "$tools" \
		"playwright-core@$PLAYWRIGHT_VERSION" "axe-core@$AXE_VERSION" "vnu-jar@$VNU_VERSION"
	# Full Chromium too: verify-ui's push checks need notifications, which the headless shell always denies.
	"$tools/node_modules/.bin/playwright-core" install chromium chromium-headless-shell
	touch "$stamp"
}

# Serves a fresh `make demo` on a free local port; sets $addr, $link (the group page path) and $other (the second group's).
start_demo() {
	work=$(mktemp -d)
	trap 'stop_demo; rm -rf "$work"' EXIT
	# Built first, quietly, and not again (-o build): go's output stays out of the log $link is read from.
	make -C "$repo" --no-print-directory build >/dev/null
	# Own process group, so stop_demo also stops the server make started.
	setsid sh -c 'echo $$ >"$0"; exec make -C "$1" --no-print-directory -o build demo DEMO_DB="$2" ADDR=127.0.0.1:0' \
		"$work/demo.pid" "$repo" "$work/demo.db" >"$work/server.log" 2>&1 &
	# Until the server listens or exits; 2 min at most, so a stall still reports its log.
	for _ in $(seq 1200); do
		grep -q 'msg=listening' "$work/server.log" 2>/dev/null && break
		[[ -s $work/demo.pid ]] && ! kill -0 "$(cat "$work/demo.pid")" 2>/dev/null && { cat "$work/server.log"; exit 1; }
		sleep 0.1
	done
	addr=$(sed -n 's/.*msg=listening addr=\([^ ]*\).*/\1/p' "$work/server.log")
	link=$(grep -o '/g/[A-Za-z0-9_-]*' "$work/server.log" | sed -n 1p)
	other=$(grep -o '/g/[A-Za-z0-9_-]*' "$work/server.log" | sed -n 2p)
	[[ -n $addr && -n $link && -n $other ]] || { cat "$work/server.log"; exit 1; }
}

stop_demo() {
	[[ -s ${work:-}/demo.pid ]] || return 0
	kill -- "-$(cat "$work/demo.pid")" 2>/dev/null || true
	rm -f "$work/demo.pid"
	wait 2>/dev/null || true
}
