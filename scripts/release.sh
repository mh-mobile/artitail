#!/bin/bash
# scripts/release.sh 1.2.3 : gate, push main and wait for its CI, back up the data, then tag v1.2.3, update the Homebrew
# tap, upgrade and restart the service, check it's live. ARTITAIL_DATA is the service's data folder (by default ~/Library/Application Support/artitail/data),
# ARTITAIL_BACKUPS where its copies go (by default ~/Library/Application Support/artitail-backups).
# Failed after its tag was made: run again, on the same commit, it goes on from the tag (each step after it can be repeated).
# The gate runs on a clean export of HEAD (what the tag's tarball holds), so an untracked file can't make it pass.
# ARTITAIL_URL (e.g. https://artitail.<tailnet>.ts.net) is the live app; by default it is found with `tailscale status`.
set -eo pipefail
V=${1:?usage: scripts/release.sh 1.2.3}
V=${V#v}
cd "$(dirname "$0")/.."
LOG=$(mktemp -d)

[ "$(git rev-parse --abbrev-ref HEAD)" = main ] || { echo "not on main"; exit 1; }
[ -z "$(git status --porcelain --untracked-files=no)" ] || { echo "uncommitted changes"; exit 1; }
[ -n "$GATE_ONLY" ] || command -v gh >/dev/null || { echo "gh is missing: CI's run can't be read"; exit 1; }
HEAD_SHA=$(git rev-parse HEAD) # what is tested, pushed and tagged: a commit made meanwhile isn't
TAG_SHA=$(git rev-parse -q --verify "refs/tags/v$V^{commit}" || true) # made by a run of this that failed after it
[ -z "$TAG_SHA" ] || [ "$TAG_SHA" = "$HEAD_SHA" ] || { echo "v$V exists, on another commit ($TAG_SHA)"; exit 1; }
if [ -n "$TAG_SHA" ] && [ -z "$GATE_ONLY" ]; then echo "v$V exists on this commit: going on from it"; else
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
  # CI's random runs, for less long: what they find is known here, not after the push
  go test ./internal/server -run '^$' -fuzz '^FuzzFaults$' -fuzztime 20s -fuzzminimizetime 0x > "$LOG/fuzz.log" 2>&1 || { echo "FuzzFaults failed: $LOG/fuzz.log"; exit 1; }
  GOVULN=$(command -v govulncheck || echo "$(go env GOPATH)/bin/govulncheck")
  "$GOVULN" ./... > "$LOG/vuln.log" 2>&1 || { echo "govulncheck: $LOG/vuln.log"; exit 1; }
)
rm -rf "$SRC"
echo "gate: ok"
fi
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

# The data folder as the version running left it, before anything is published or restarted (copy-data.sh). Without a
# copy, no release. The newest 5 are kept, by the time in their names; nothing else there is touched. They hold what the
# data folder does (share links' tokens, too): left out of Time Machine when that is
DATA=${ARTITAIL_DATA:-$HOME/Library/Application Support/artitail/data}
BACKUPS=${ARTITAIL_BACKUPS:-$HOME/Library/Application Support/artitail-backups}
BIN=$(brew --prefix)/opt/artitail/bin/artitail
[ -x "$BIN" ] || { echo "no artitail installed at $BIN"; exit 1; }
if [ -z "$ARTITAIL_URL" ]; then
  SUFFIX=$(tailscale status --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["MagicDNSSuffix"])')
  ARTITAIL_URL=https://artitail.$SUFFIX
fi
# The one running, not the one installed: a run that failed between the two left the version before writing on
RUNNING=$(curl -sf --max-time 5 "$ARTITAIL_URL/api/artifacts?limit=1" | python3 -c 'import json,sys; print(json.load(sys.stdin)["version"])' 2>/dev/null) || RUNNING=
if [ "$RUNNING" != "v$V" ]; then # else a run before has started it, the data copied just before that
mkdir -p "$BACKUPS"
if tmutil isexcluded "$DATA" 2>/dev/null | grep -q '^\[Excluded\]'; then tmutil addexclusion "$BACKUPS"; fi
COPY="$BACKUPS/data-${RUNNING:-$("$BIN" -version | cut -d' ' -f2)}-$(date +%Y%m%d-%H%M%S)"
scripts/copy-data.sh "$DATA" "$COPY"
ls "$BACKUPS" | { grep -E '^data-.+-[0-9]{8}-[0-9]{6}$' || true; } | sed -E 's/^(.*-([0-9]{8}-[0-9]{6}))$/\2 \1/' | sort -r | tail -n +6 | cut -d' ' -f2- |
  while IFS= read -r d; do if [ -d "$BACKUPS/$d" ]; then rm -rf -- "${BACKUPS:?}/$d"; fi; done
echo "backup: $COPY"
fi

[ -n "$TAG_SHA" ] || git tag "v$V" "$HEAD_SHA"
trap '[ $? = 0 ] || echo "v$V is tagged and not all out: once that is mended, scripts/release.sh $V goes on from here (on $HEAD_SHA)"' EXIT
git push -q origin "v$V"
TAP=$(brew --repo mh-mobile/tap)
URL=https://github.com/mh-mobile/artitail/archive/refs/tags/v$V.tar.gz
EMPTY=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855 # sha256 of nothing: the tarball isn't there yet
SHA= # only from a download that finished: a cut one's hash would be kept otherwise
for i in $(seq 1 20); do S=$(curl -sfL --max-time 60 "$URL" | shasum -a 256 | cut -d' ' -f1) && [ "$S" != "$EMPTY" ] && { SHA=$S; break; }; sleep 3; done
[ -n "$SHA" ] && [ "$SHA" != "$EMPTY" ] || { echo "no tarball at $URL: the tag is pushed"; exit 1; }
sed -E -i '' "s|^  url \".*\"|  url \"$URL\"|; s|^  sha256 \".*\"|  sha256 \"$SHA\"|" "$TAP/Formula/artitail.rb"
grep -qF "  url \"$URL\"" "$TAP/Formula/artitail.rb" && grep -qF "  sha256 \"$SHA\"" "$TAP/Formula/artitail.rb" || { echo "the formula didn't take the new url and sha256: $TAP/Formula/artitail.rb"; exit 1; }
brew upgrade mh-mobile/tap/artitail > "$LOG/brew.log" 2>&1 || { echo "brew upgrade: $LOG/brew.log"; exit 1; }
[ "$("$BIN" -version | cut -d' ' -f2)" = "v$V" ] || { echo "brew upgrade left $("$BIN" -version): $LOG/brew.log"; exit 1; }
brew test mh-mobile/tap/artitail > "$LOG/brewtest.log" 2>&1 || { echo "brew test: $LOG/brewtest.log"; exit 1; }
# The formula built and passed: it goes out whatever the service does next
(cd "$TAP" && git add Formula/artitail.rb && { git diff --cached --quiet || git -c user.email="$(git -C "$OLDPWD" config user.email)" commit -q -m "artitail $V"; } && git push -q)
echo "tap: $(cd "$TAP" && git log --oneline -1)"
brew services restart artitail >/dev/null
for i in $(seq 1 30); do
  R=$(curl -sf --max-time 5 "$ARTITAIL_URL/api/artifacts" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["version"], len(d["artifacts"]))' 2>/dev/null) && [ "${R%% *}" = "v$V" ] && break
  R=
  sleep 2
done
[ -n "$R" ] || { echo "not live as v$V after 30 tries: brew services info artitail, and the service's log"; exit 1; }
echo "live: $R"
# A GitHub release for the tag, its notes the commits since the last one; the release is out even if this fails
PREV=$(git describe --tags --abbrev=0 "v$V^" 2>/dev/null || true)
NOTES=$(git log --format='- %s' ${PREV:+$PREV..}"v$V")
gh release view "v$V" >/dev/null 2>&1 || gh release create "v$V" --verify-tag --title "v$V" --notes "$NOTES" >/dev/null 2>"$LOG/gh.log" && echo "github: release v$V" || echo "warning: no GitHub release ($LOG/gh.log); the rest is out"
