# shellcheck shell=sh
# Sourced by the scripts that reach production: sets $host and $scripts, defines the helpers below.

# CDPATH emptied: cd would print the directory it found, and might find another scripts/.
scripts=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
# DEPLOY_HOST as make deploy reads it. MAKEFLAGS emptied: a caller's flags (e.g. --trace) would print into it.
host=$(MAKEFLAGS='' make -s --no-print-directory -C "$scripts/.." print-deploy-host)
[ -n "$host" ] || { echo "DEPLOY_HOST is required: set it in local.mk, see docs/operations.md" >&2; exit 1; }

# Reads the database file $1 alone. -init /dev/null: a ~/.sqliterc (.echo, .mode box) would change the output.
# -readonly: a missing file fails instead of being created. immutable: a WAL-mode file gets no -wal/-shm beside it.
# -safe: a tampered file cannot reach .shell or ATTACH.
db_sql() {
	uri=$(printf '%s' "$1" | sed 's/%/%25/g; s/?/%3f/g; s/#/%23/g')
	sqlite3 -init /dev/null -readonly -safe -batch -noheader -list "file:$uri?immutable=1" "$2"
}

# Fails unless $1 is an intact database of this app.
check_db() {
	[ -f "$1" ] && [ -s "$1" ] || { echo "$1: missing or empty" >&2; return 1; }
	[ "$(db_sql "$1" 'PRAGMA integrity_check' 2>&1)" = ok ] || { echo "$1: not a database, or damaged" >&2; return 1; }
	[ "$(db_sql "$1" "SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'groups'")" = 1 ] ||
		{ echo "$1: not a concerts database" >&2; return 1; }
}

# scp reads a colon as a host and a leading - as an option.
local_path() {
	case $1 in
	/*) printf '%s\n' "$1" ;;
	*) printf './%s\n' "$1" ;;
	esac
}

# On exit, signals included (dash runs no EXIT trap on them): deletes $part (and its SQLite siblings) locally
# and, unless $keep is set, $remote on the server. Callers set $remote before the command creating it, and
# $pending while it runs: interrupted, it may still write the file after the deletion.
part=
remote=
pending=
keep=
clean_on_exit() {
	trap 'on_exit' EXIT
	trap 'exit 130' INT
	trap 'exit 143' TERM
	trap 'exit 129' HUP
}
on_exit() {
	status=$?
	trap - EXIT INT TERM HUP
	[ -z "$part" ] || rm -f "$part" "$part-wal" "$part-shm" "$part-journal"
	if [ -n "$remote" ] && [ -n "$keep" ]; then
		echo "uploaded copy kept on the server: $remote" >&2
	elif [ -n "$remote" ]; then
		if ! ssh -n -T "$host" "rm -f '$remote'" || [ -n "$pending" ]; then
			echo "remote copy may be left: $remote (not pruned: delete it)" >&2
		fi
	fi
	exit "$status"
}
