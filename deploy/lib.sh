# shellcheck shell=sh
# Sourced by install.sh, uninstall.sh and keys.sh (as root), and by make to check arguments locally
# before they reach a remote shell.

# First line of every unit install.sh writes: what is not marked belongs to someone else.
MARKER='# Installed by concerts install.sh, which replaces the NAME and PROXY_USER placeholders.'
UNITS='.socket .service -backup.service -backup.timer -sync.service -sync.timer -notify.service -notify.timer'

die() {
	echo "${0##*/}: $*" >&2
	exit 1
}

# Names end up in sed, sudoers, unit files and rm paths.
check_name() {
	case $2 in
	'' | [!a-z_]* | *[!a-z0-9_-]*) die "$1 '$2': lowercase letters, digits, _ and -, not starting with a digit or -" ;;
	esac
	[ ${#2} -le 32 ] || die "$1 '$2': 32 characters at most"
}

check_url() {
	case $1 in
	https://*) ;;
	*) die "base URL '$1': must start with https://" ;;
	esac
	case $1 in
	*[!A-Za-z0-9._~:/-]*) die "base URL '$1': letters, digits and . _ ~ : / - only" ;;
	esac
	# One trailing slash is allowed (install.sh strips it); after it, host[:port] only.
	case ${1%/} in
	https:/ | https:// | https://:*) die "base URL '$1': no host name" ;;
	https://*/* | *:) die "base URL '$1': https://host[:port] only, no path" ;;
	https://*:*:* | https://*:*[!0-9]*) die "base URL '$1': the port must be a number" ;;
	https://*:*) port=${1%/}; port=${port##*:}
		[ "${#port}" -le 5 ] && [ "$port" -ge 1 ] && [ "$port" -le 65535 ] || die "base URL '$1': port 1 to 65535" ;;
	esac
}

# Deploy keys: authorized_keys lines prefixed with restrict (no forwarding, agent or pty).
# The fingerprint ends up in a remote shell command line.
check_fingerprint() {
	fp=${1#SHA256:}
	case $1 in SHA256:*) ;; *) fp=x ;; esac
	case $fp in *[!A-Za-z0-9+/]*) fp=x ;; esac
	[ ${#fp} = 43 ] || die "fingerprint '$1': SHA256:… as make keys prints it"
}

# Prints the fingerprint of the single SSH public key in file $1.
key_fingerprint() {
	{ [ "$(grep -c . "$1")" = 1 ] && grep -Eq '^(ssh-|ecdsa-|sk-)' "$1"; } || die "$1: one SSH public key expected"
	out=$(ssh-keygen -lf "$1" 2>/dev/null) || die "$1: not a valid SSH public key"
	echo "$out" | awk '{ print $2 }'
}

# Adds the key in file $2 to authorized_keys file $1 (created if missing), unless already there.
keys_add() {
	fp=$(key_fingerprint "$2") || exit 1
	if [ -s "$1" ] && ssh-keygen -lf "$1" 2>/dev/null | grep -qF " $fp "; then
		echo "already allowed: $fp"
		return
	fi
	{ if [ -f "$1" ]; then cat "$1"; fi; printf 'restrict %s\n' "$(cat "$2")"; } >"$1.new"
	chmod 0644 "$1.new"
	mv "$1.new" "$1"
}

# Removes the keys of fingerprint $2 from authorized_keys file $1; refuses to remove the last one.
keys_remove() {
	check_fingerprint "$2"
	n=0
	: >"$1.new"
	while IFS= read -r line; do
		if [ "$(printf '%s\n' "$line" | ssh-keygen -lf - 2>/dev/null | awk '{ print $2 }')" = "$2" ]; then
			n=$((n + 1))
		else
			printf '%s\n' "$line" >>"$1.new"
		fi
	done <"$1"
	[ "$n" -gt 0 ] || { rm -f "$1.new"; die "no key $2"; }
	ssh-keygen -lf "$1.new" >/dev/null 2>&1 || { rm -f "$1.new"; die "$2 is the last key: add another first"; }
	chmod 0644 "$1.new"
	mv "$1.new" "$1"
}

# True when $1's units are ours; dies if a unit with that name exists that is not.
installed() {
	ours=false
	for s in $UNITS; do
		f=$(systemctl show -P FragmentPath "$1$s" 2>/dev/null || true)
		[ -n "$f" ] || continue
		head -n 1 "$f" | grep -qxF "$MARKER" ||
			die "$f exists and was not installed by concerts: pick another name"
		ours=true
	done
	$ours
}
