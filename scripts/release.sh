#!/bin/bash
# scripts/release.sh 1.2.3 : gate, push main and wait for its CI, back up the data, then tag v1.2.3, update the Homebrew
# tap, upgrade and restart the service, check it's live. ARTITAIL_DATA is the service's data folder (by default ~/Library/Application Support/artitail/data),
# ARTITAIL_BACKUPS where its copies go (by default ~/Library/Application Support/artitail-backups).
# The gate runs on a clean export of HEAD (what the tag's tarball holds), so an untracked file can't make it pass.
# ARTITAIL_URL (e.g. https://artitail.<tailnet>.ts.net) is the live app; by default it is found with `tailscale status`.
set -eo pipefail
V=${1:?usage: scripts/release.sh 1.2.3}
V=${V#v}
cd "$(dirname "$0")/.."
LOG=$(mktemp -d)

[ "$(git rev-parse --abbrev-ref HEAD)" = main ] || { echo "not on main"; exit 1; }
[ -z "$(git status --porcelain --untracked-files=no)" ] || { echo "uncommitted changes"; exit 1; }
! git rev-parse -q --verify "refs/tags/v$V" >/dev/null || { echo "v$V exists"; exit 1; }
[ -n "$GATE_ONLY" ] || command -v gh >/dev/null || { echo "gh is missing: CI's run can't be read"; exit 1; }
HEAD_SHA=$(git rev-parse HEAD) # what is tested, pushed and tagged: a commit made meanwhile isn't
SRC=$(mktemp -d)
git archive "$HEAD_SHA" | tar -x -C "$SRC"
(
  cd "$SRC"
  [ -z "$(gofmt -l .)" ] || { echo "gofmt"; exit 1; }
  go vet ./...
  command -v ffmpeg >/dev/null || { echo "ffmpeg is missing: its tests would be skipped"; exit 1; }
  command -v node >/dev/null || { echo "node is missing: the page's tests would be skipped"; exit 1; }
  P=${PLAYWRIGHT_BROWSERS_PATH:-$HOME/Library/Caches/ms-playwright} # where browser_ui_test.go looks
  compgen -G "$P/chromium_headless_shell-*/chrome-headless-shell-*/chrome-headless-shell" >/dev/null ||
    compgen -G "$P/chromium-*/chrome-mac*/Chromium.app/Contents/MacOS/Chromium" >/dev/null ||
    { echo "Chromium is missing (npx playwright install chromium): the page's browser tests would fail"; exit 1; }
  # ARTITAIL_STRICT: a test that needs a program not installed (ffmpeg, node, qlmanage) fails here, not skipped
  ARTITAIL_STRICT=1 go test -race -count=1 -timeout 20m ./... > "$LOG/test.log" 2>&1 || { echo "tests failed: $LOG/test.log"; exit 1; }
  GOVULN=$(command -v govulncheck || echo "$(go env GOPATH)/bin/govulncheck")
  "$GOVULN" ./... > "$LOG/vuln.log" 2>&1 || { echo "govulncheck: $LOG/vuln.log"; exit 1; }
)
rm -rf "$SRC"
echo "gate: ok"
[ -z "$GATE_ONLY" ] || exit 0 # GATE_ONLY=1: check without releasing

# Released only as CI passed it: the tests on GitHub's Mac with the browser and ffmpeg, and the app built and tested
# with Xcode 26, which this gate doesn't do. main pushed, its run for HEAD waited for (at once, pushed before), then
# the backup, so it is made just before the service changes
git push -q origin "$HEAD_SHA:refs/heads/main"
RUN=
for i in $(seq 1 60); do
  RUN=$(gh run list --workflow test.yml --commit "$HEAD_SHA" --event push --limit 1 --json databaseId -q '.[0].databaseId') && [ -n "$RUN" ] && break
  sleep 5
done
[ -n "$RUN" ] || { echo "no CI run for $HEAD_SHA after 5 minutes: main is pushed, no tag"; exit 1; }
echo "ci: waiting for run $RUN"
gh run watch "$RUN" --exit-status --interval 15 >"$LOG/ci.log" 2>&1 ||
  { echo "CI not passed for $HEAD_SHA: $(gh run view "$RUN" --json status,conclusion,url -q '"\(.status) \(.conclusion) \(.url)"' || tail -1 "$LOG/ci.log"). main is pushed, no tag"; exit 1; }
echo "ci: ok (run $RUN)"

# The data folder as the version installed left it, whole (trash, shares, settings, what the owner has seen, request
# ids), before anything is published or restarted: an APFS clone, made at once, sharing the files' blocks (elsewhere,
# a copy). Without one, no release. The newest 5 of these copies are kept, by the time in their names; nothing else
# there is touched. Uploads under way come and go meanwhile: .tmp (and a *.tmp beside it) is left out, and a copy that
# met an artifact's (its meta.json.tmp, renamed as it was read) is made again, once
DATA=${ARTITAIL_DATA:-$HOME/Library/Application Support/artitail/data}
DATA=${DATA%/}
BACKUPS=${ARTITAIL_BACKUPS:-$HOME/Library/Application Support/artitail-backups}
BIN=$(brew --prefix)/opt/artitail/bin/artitail
[ -x "$BIN" ] || { echo "no artitail installed at $BIN"; exit 1; }
mkdir -p "$BACKUPS"
COPY="$BACKUPS/data-$("$BIN" -version | cut -d' ' -f2)-$(date +%Y%m%d-%H%M%S)"
clone() {
  rm -rf "$COPY" && mkdir -m 700 "$COPY" || return 1
  for f in "$DATA"/* "$DATA"/.[!.]*; do
    case ${f##*/} in .tmp | *.tmp) continue ;; esac
    [ -e "$f" ] || continue # a pattern nothing matched, or gone meanwhile
    /bin/cp -cR "$f" "$COPY/" || return 1
  done
}
{ clone 2>/dev/null || clone; } && [ -n "$(find "$COPY" -mindepth 2 -maxdepth 2 -name meta.json -print -quit)" ] ||
  { rm -rf "$COPY"; echo "no backup: $DATA not copied to $COPY (its errors above), or no artifact in it"; exit 1; }
ls "$BACKUPS" | { grep -E '^data-.+-[0-9]{8}-[0-9]{6}$' || true; } | sed -E 's/^(.*-([0-9]{8}-[0-9]{6}))$/\2 \1/' | sort -r | tail -n +6 | cut -d' ' -f2- |
  while IFS= read -r d; do if [ -d "$BACKUPS/$d" ]; then rm -rf -- "${BACKUPS:?}/$d"; fi; done
echo "backup: $COPY"

if [ -z "$ARTITAIL_URL" ]; then
  SUFFIX=$(tailscale status --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["MagicDNSSuffix"])')
  ARTITAIL_URL=https://artitail.$SUFFIX
fi
git tag "v$V" "$HEAD_SHA"
git push -q origin "v$V"
TAP=$(brew --repo mh-mobile/tap)
URL=https://github.com/mh-mobile/artitail/archive/refs/tags/v$V.tar.gz
EMPTY=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855 # sha256 of nothing: the tarball isn't there yet
SHA= # only from a download that finished: a cut one's hash would be kept otherwise
for i in 1 2 3 4 5; do S=$(curl -sfL "$URL" | shasum -a 256 | cut -d' ' -f1) && [ "$S" != "$EMPTY" ] && { SHA=$S; break; }; sleep 3; done
[ -n "$SHA" ] && [ "$SHA" != "$EMPTY" ] || { echo "no tarball at $URL: the tag is pushed; set the formula's url and sha256 by hand"; exit 1; }
sed -E -i '' "s|^  url \".*\"|  url \"$URL\"|; s|^  sha256 \".*\"|  sha256 \"$SHA\"|" "$TAP/Formula/artitail.rb"
brew upgrade mh-mobile/tap/artitail > "$LOG/brew.log" 2>&1 || { echo "brew upgrade: $LOG/brew.log"; exit 1; }
brew test mh-mobile/tap/artitail > "$LOG/brewtest.log" 2>&1 || { echo "brew test: $LOG/brewtest.log"; exit 1; }
# The formula built and passed: it goes out whatever the service does next
(cd "$TAP" && git add Formula/artitail.rb && git -c user.email="$(git -C "$OLDPWD" config user.email)" commit -q -m "artitail $V" && git push -q)
echo "tap: $(cd "$TAP" && git log --oneline -1)"
brew services restart artitail >/dev/null
for i in $(seq 1 30); do
  R=$(curl -sf "$ARTITAIL_URL/api/artifacts" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["version"], len(d["artifacts"]))' 2>/dev/null) && [ "${R%% *}" = "v$V" ] && break
  R=
  sleep 2
done
[ -n "$R" ] || { echo "not live as v$V after a minute: brew services info artitail, and the service's log"; exit 1; }
echo "live: $R"
# A GitHub release for the tag, its notes the commits since the last one; the release is out even if this fails
PREV=$(git describe --tags --abbrev=0 "v$V^" 2>/dev/null || true)
NOTES=$(git log --format='- %s' ${PREV:+$PREV..}"v$V")
gh release create "v$V" --verify-tag --title "v$V" --notes "$NOTES" >/dev/null 2>"$LOG/gh.log" && echo "github: release v$V" || echo "warning: no GitHub release ($LOG/gh.log); the rest is out"
