#!/bin/sh
# Adds or removes a key allowed to log in as <name>, then lists them; run as root by make key-add/key-remove.
# Usage: keys.sh <name> add <public-key-file> | keys.sh <name> remove <SHA256:fingerprint>
set -eu
umask 022
cd "$(dirname "$0")"
# shellcheck source=deploy/lib.sh
. ./lib.sh

[ $# = 3 ] || die "usage: keys.sh <name> add <public-key-file> | remove <SHA256:fingerprint>"
NAME=$1
H=/home/$NAME
A=$H/.ssh/authorized_keys

[ "$(id -u)" = 0 ] || die "run as root"
check_name name "$NAME"
# Root-owned, as install.sh creates them: the key holder cannot plant links or lift restrict.
[ "$(stat -c %U:%G "$H" 2>/dev/null)" = "root:$NAME" ] || die "$H is not the root:$NAME home install.sh creates"
[ ! -L "$H/.ssh" ] && [ "$(stat -c %U "$H/.ssh" 2>/dev/null)" = root ] || die "$H/.ssh is not the root-owned directory install.sh creates"

case $2 in
add) keys_add "$A" "$3" ;;
remove) keys_remove "$A" "$3" ;;
*) die "usage: keys.sh <name> add <public-key-file> | remove <SHA256:fingerprint>" ;;
esac
ssh-keygen -lf "$A"
