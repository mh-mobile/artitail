#!/bin/bash
# scripts/copy-data.sh <data folder> <copy> : the data folder of a running service, whole (trash, shares, settings, what
# the owner has seen, request ids), as release.sh keeps it: an APFS clone, made at once, sharing the files' blocks
# (elsewhere, a copy). Fails, leaving no copy, when it can't be made or holds no artifact.
# Uploads under way come and go meanwhile: .tmp (and a *.tmp beside it) is left out, and a copy that met an artifact's
# (its meta.json.tmp, renamed as it was read) is made again, once. A version published while its artifact was copied may
# be in the copied meta.json and not beside it: that artifact is copied again.
set -eo pipefail
DATA=${1:?usage: scripts/copy-data.sh <data folder> <copy>}
DATA=${DATA%/}
COPY=${2:?usage: scripts/copy-data.sh <data folder> <copy>}
CP=${CP:-/bin/cp} # its -c: not a GNU cp on the PATH. (Another: for the test)
fail() { rm -rf "$COPY"; echo "no backup: $1" >&2; exit 1; }
clone() {
  rm -rf "$COPY" && mkdir -m 700 "$COPY" || return 1
  for f in "$DATA"/* "$DATA"/.[!.]*; do
    case ${f##*/} in .tmp | *.tmp) continue ;; esac
    [ -e "$f" ] || continue # a pattern nothing matched, or gone meanwhile
    "$CP" -cR "$f" "$COPY/" || return 1
  done
}
# The artifacts in the copy with a version listed whose folder isn't there: "<id> <version>" a line
missing() {
  python3 - "$COPY" <<'P'
import glob, json, os, sys
for m in glob.glob(os.path.join(glob.escape(sys.argv[1]), "*", "meta.json")):
    d = os.path.dirname(m)
    try:
        vs = [v["version"] for v in json.load(open(m))["versions"]]
    except (ValueError, KeyError, TypeError):
        print("warning: " + m + " isn't an artifact's: copied as it is", file=sys.stderr)
        continue
    for v in vs:
        if not os.path.isdir(os.path.join(d, "v%d" % v)):
            print(os.path.basename(d), v)
P
}
{ clone 2>/dev/null || clone; } && [ -n "$(find "$COPY" -mindepth 2 -maxdepth 2 -name meta.json -print -quit)" ] ||
  fail "$DATA not copied to $COPY (its errors above), or no artifact in it"
one() { rm -rf "${COPY:?}/$1" && "$CP" -cR "$DATA/$1" "$COPY/"; }
for i in 1 2 3; do
  again=
  while read -r id v; do
    if [ -d "$DATA/$id/v$v" ]; then again="$again $id"; else [ "$i" != 1 ] || echo "warning: $id v$v has no files, in $DATA either" >&2; fi
  done < <(missing)
  [ -n "$again" ] || exit 0
  for id in $(printf '%s\n' $again | sort -u); do one "$id" 2>/dev/null || one "$id" || fail "$id not copied"; done
done
fail "versions of$again kept missing from the copy"
