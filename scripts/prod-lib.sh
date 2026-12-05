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

# Quotes each argument for the remote /bin/sh: ssh joins its arguments into one command string.
remote_quote() {
	q=
	for arg; do
		# x: $(…) would strip the argument's trailing newlines.
		arg=$(printf '%sx' "$arg" | sed "s/'/'\\\\''/g")
		q="$q '${arg%x}'"
	done
	printf '%s' "${q# }"
}

# Run on the server by remote_db: $1 the file's immutable URI, $2 its path. trusted_schema off: a tampered
# file's schema cannot call functions. integrity_check(1): one line, nothing for a non-database.
# shellcheck disable=SC2016 # expanded on the server
remote_db_script='
q() { sqlite3 -init /dev/null -readonly -safe -batch -noheader -list -cmd "PRAGMA trusted_schema=OFF" "$1" "$2" 2>/dev/null; }
has() { [ "$(q "$1" "SELECT count(*) FROM sqlite_schema WHERE type = '\''table'\'' AND name = '\''$2'\''")" = 1 ]; }
echo "integrity=$(q "$1" "PRAGMA integrity_check(1)")"
if has "$1" groups; then
	echo groups_table=1
	echo "groups=$(q "$1" "SELECT count(*) FROM groups")"
else
	echo groups_table=0
fi
echo "version=$(q "$1" "PRAGMA user_version")"
if has "$1" push_subscriptions; then
	echo "subscriptions=$(q "$1" "SELECT count(*) FROM push_subscriptions")"
else
	echo subscriptions=-1
fi
echo "size=$(wc -c <"$2" | tr -d " ")"
echo "sha256=$(sha256sum <"$2" | cut -d " " -f 1)"
'

# key=value lines describing the server file $1, one of the scripts' own copies (immutable: nothing writes it).
remote_db() {
	uri=$(printf '%s' "$1" | sed 's/%/%25/g; s/?/%3f/g; s/#/%23/g')
	ssh -n -T "$host" "$(remote_quote sh -c "$remote_db_script" remote_db "file:$uri?immutable=1" "$1")"
}
field() { printf '%s\n' "$1" | sed -n "s/^$2=//p"; }

# Fails unless remote_db's output $1 describes an intact database of this app.
remote_check() {
	# An empty file passes integrity_check.
	case $(field "$1" size) in '' | 0) echo "the copy is missing or empty" >&2; return 1 ;; esac
	[ "$(field "$1" integrity)" = ok ] || { echo "the copy is not a database, or damaged" >&2; return 1; }
	[ "$(field "$1" groups_table)" = 1 ] || { echo "the copy is not a concerts database" >&2; return 1; }
}

# The live database's migration count: plain -readonly, as immutable would ignore its -wal.
live_version() {
	v=$(ssh -n -T "$host" "$(remote_quote sqlite3 -init /dev/null -readonly -batch -noheader -list data/concerts.db 'PRAGMA user_version')")
	case $v in '' | *[!0-9]*) echo "server's database version unreadable: $v" >&2; return 1 ;; esac
	printf '%s\n' "$v"
}

# SHA-256 of the raw database inside the gzip file $1; run gzip -t first, as the pipe hides gzip's status.
local_sha() { gzip -dc -- "$1" | sha256sum | cut -d ' ' -f 1; }
sha_ok() {
	case $1 in '' | *[!0-9a-f]*) echo "checksum missing or malformed: $1" >&2; return 1 ;; esac
	[ ${#1} = 64 ] && [ "$1" = "$2" ] || { echo "checksum mismatch: the copy changed on the way" >&2; return 1; }
}

# A leading - would be read as an option.
local_path() {
	case $1 in
	/*) printf '%s\n' "$1" ;;
	*) printf './%s\n' "$1" ;;
	esac
}

# On exit, signals included (dash runs no EXIT trap on them): deletes $part (and its SQLite siblings) and
# $tmpdir locally and, unless $keep is set, $remote on the server. Callers set $remote before the command
# creating it, and $pending while it runs: interrupted, it may still write the file after the deletion.
part=
tmpdir=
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
	[ -z "$tmpdir" ] || rm -rf "$tmpdir"
	if [ -n "$remote" ] && [ -n "$keep" ]; then
		echo "uploaded copy kept on the server: $remote" >&2
	elif [ -n "$remote" ]; then
		if ! ssh -n -T "$host" "$(remote_quote rm -f -- "$remote")" || [ -n "$pending" ]; then
			echo "remote copy may be left: $remote (not pruned: delete it)" >&2
		fi
	fi
	exit "$status"
}
