#!/bin/bash
# scripts/copy-data.sh <data folder> <copy> : the data folder of a running service, whole (trash, shares, settings, what
# the owner has seen, request ids), as release.sh keeps it: an APFS clone, made at once, sharing the files' blocks
# (elsewhere, a copy). Fails, leaving no copy, when it can't be made or holds no artifact.
# Uploads under way come and go meanwhile: .tmp (and a *.tmp beside it) is left out, and a copy that met an artifact's
# (its meta.json.tmp, renamed as it was read) is made again, twice at most. A version published (or a comment's picture
# added) while its artifact was copied may
# be in the copied meta.json and not beside it: that artifact is copied again.
set -eo pipefail
DATA=${1:?usage: scripts/copy-data.sh <data folder> <copy>}
DATA=${DATA%/}
COPY=${2:?usage: scripts/copy-data.sh <data folder> <copy>}
CP=${CP:-/bin/cp} # its -c: not a GNU cp on the PATH. (Another: for the test)
[ ! -e "$COPY" ] || { echo "no backup: $COPY is there already" >&2; exit 1; }
fail() { rm -rf "$COPY"; echo "no backup: $1" >&2; exit 1; }
clone() {
  rm -rf "$COPY" && mkdir -m 700 "$COPY" || return 1
  for f in "$DATA"/* "$DATA"/.[!.]*; do
    case ${f##*/} in .tmp | *.tmp) continue ;; esac
    [ -e "$f" ] || continue # a pattern nothing matched, or gone meanwhile
    "$CP" -cR "$f" "$COPY/" || return 1
  done
}
# What the copied artifacts list and isn't there, a version's folder or a comment's picture: "<id> <its path>" a line
missing() {
  python3 - "$COPY" <<'P'
import glob, json, os, sys
for m in glob.glob(os.path.join(glob.escape(sys.argv[1]), "*", "meta.json")):
    d = os.path.dirname(m)
    try:
        a = json.load(open(m))
        there = ["v%d" % v["version"] for v in a["versions"]]
        there += ["comments/%s-%d.jpg" % (c["id"], n + 1) for c in a.get("comments") or [] for n in range(c.get("images") or 0)]
    except (ValueError, KeyError, TypeError, AttributeError):
        print("warning: " + m + " isn't an artifact's: copied as it is", file=sys.stderr)
        continue
    for f in there:
        if not os.path.exists(os.path.join(d, f)):
            print(os.path.basename(d), f)
P
}
{ clone 2>/dev/null || clone 2>/dev/null || clone; } && [ -n "$(find "$COPY" -mindepth 2 -maxdepth 2 -name meta.json -print -quit)" ] ||
  fail "$DATA not copied to $COPY (its errors above), or no artifact in it"
one() { rm -rf "${COPY:?}/$1" && "$CP" -cR "$DATA/$1" "$COPY/"; }
for i in 1 2 3; do
  again=
  list=$(missing) || fail "the copy couldn't be checked"
  while read -r id f; do
    [ -n "$id" ] || continue
    if [ -e "$DATA/$id/$f" ]; then again="$again $id"; else [ "$i" != 1 ] || echo "warning: $id has no $f, in $DATA either" >&2; fi
  done <<<"$list"
  [ -n "$again" ] || exit 0
  for id in $(printf '%s\n' $again | sort -u); do one "$id" 2>/dev/null || one "$id" || fail "$id not copied"; done
done
fail "parts of$again kept missing from the copy"
