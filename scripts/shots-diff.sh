#!/usr/bin/env bash
# Runs verify-ui, then compares its screenshots with REF's (default main). Per screen that changed,
# one image in shots/diff, REF | working tree cropped to the rows that changed (390 px light first),
# and shots/diff/overview.png with all of them.
# REF's screenshots are kept per commit in the main checkout's shots/, so a second run reuses them.
set -euo pipefail

ref=${1:-main}
repo=$(git rev-parse --show-toplevel)
common=$(cd "$(git rev-parse --git-common-dir)/.." && pwd)
sha=$(git rev-parse --verify --quiet "$ref^{commit}") || { echo "unknown REF: $ref" >&2; exit 1; }
git cat-file -e "$sha:scripts/shots-diff.sh" 2>/dev/null ||
	{ echo "$ref predates screenshots in verify-ui" >&2; exit 1; }

"$repo/scripts/verify-ui.sh"

base=$common/shots/$sha
if [[ ! -d $base ]]; then
	echo "screenshots of $ref (${sha:0:7}), once per commit"
	rm -rf "$base.tmp"
	tree=$(mktemp -d)
	trap 'git worktree remove "$tree/src" 2>/dev/null; rm -rf "$tree"' EXIT
	git worktree add --quiet --detach "$tree/src" "$sha"
	# REF's own checks may fail (a known issue at REF): its screenshots still serve as the baseline.
	# From REF's tree: ui-lib.sh finds the repository to build and serve from the working directory.
	(cd "$tree/src" && SHOTS=$base.tmp scripts/verify-ui.sh) >"$tree/verify-ui.log" 2>&1 ||
		echo "verify-ui failed at $ref, comparing anyway"
	mv "$base.tmp" "$base"
	# One baseline is enough: drop the other commits'.
	find "$common/shots" -mindepth 1 -maxdepth 1 -type d -name '[0-9a-f]*' ! -name "$sha" -exec rm -rf {} +
fi

out=$repo/shots/diff
now=$repo/shots/now
rm -rf "$out"
mkdir -p "$out"

# Succeeds if $1 and $2 differ beyond 2 % per pixel; with $3, writes the crop there.
differs() {
	cmp -s "$1" "$2" && return 1
	# Same size first (a page that grew or shrank is padded at the bottom).
	local w h box y bh top rows pad mask
	read -r w h < <(magick identify -format '%w %h\n' "$1" "$2" | sort -n -k2 | tail -1)
	pad=(-background white -gravity north -extent "${w}x$h")
	mask=(\( "$1" "${pad[@]}" \) \( "$2" "${pad[@]}" \) -compose difference -composite -colorspace gray -threshold 2%)
	[[ $(magick "${mask[@]}" -format '%[fx:maxima]' info:) != 0 ]] || return 1
	[[ -n ${3:-} ]] || return 0
	box=$(magick "${mask[@]}" -format '%@' info:)
	y=${box##*+} bh=${box#*x} bh=${bh%%+*}
	top=$((y > 40 ? y - 40 : 0))
	rows=$((bh + 80 > 1600 ? 1600 : bh + 80))
	magick \( "$1" "${pad[@]}" -crop "${w}x$rows+0+$top" +repage \) \
		\( -size 8x1 xc:red -scale "8x$rows!" \) \
		\( "$2" "${pad[@]}" -crop "${w}x$rows+0+$top" +repage \) +append "$3"
}

screens=0 lines=() images=()
for f in "$now"/*-390-light.png; do
	screen=$(basename "$f" -390-light.png)
	screens=$((screens + 1))
	if [[ ! -e $base/$screen-390-light.png ]]; then
		cp "$f" "$out/$screen.png"
		lines+=("shots/diff/$screen.png (new screen)") images+=("$out/$screen.png")
		continue
	fi
	shown='' also=()
	for v in 390-light 390-dark 768-light 768-dark; do
		if [[ -z $shown ]]; then
			differs "$base/$screen-$v.png" "$now/$screen-$v.png" "$out/$screen-$v.png" && shown=$v
		else
			differs "$base/$screen-$v.png" "$now/$screen-$v.png" && also+=("$v")
		fi
	done
	[[ -n $shown ]] || continue
	lines+=("shots/diff/$screen-$shown.png${also:+ (also ${also[*]})}") images+=("$out/$screen-$shown.png")
done
gone=()
for f in "$base"/*-390-light.png; do
	[[ -e $now/$(basename "$f") ]] || gone+=("$(basename "$f" -390-light.png)")
done

echo "shots: ${#lines[@]} of $screens screens differ from $ref (${sha:0:7})${gone:+; gone: ${gone[*]}}"
[[ ${#lines[@]} -eq 0 ]] && exit
printf '  %s\n' "${lines[@]}"
magick montage -label '%t' -pointsize 14 "${images[@]}" -geometry +8+8 -tile 2x "$out/overview.png"
echo "  all: shots/diff/overview.png"
