#!/usr/bin/env bash
# Publish om's current version from a commit of main: waits for CI, then signs and pushes the tag, and checks that
# the Release workflow published it. The steps are CONTRIBUTING.md's "Releasing"; this script does 4 to 6 of them
# the same way every time, so anyone with push rights and `gh` can release.
#
#   packaging/release.sh [SHA]        SHA defaults to HEAD; it must already be on origin/main
#   DRY=1 packaging/release.sh        wait for CI and report, change nothing
#   RELEASE_YES=1 ...                 do not ask before moving or creating the tag
#
# The version is `Version` in internal/state/state.go, which the Release workflow also checks against the tag.
# If the tag already exists on origin the version is published again (CONTRIBUTING.md, "Publishing the same version
# again"): the tag moves, the old release is deleted, the workflow builds it anew. Otherwise a new tag is created.
#
# "All of CI" means every job of the run except the macOS ones, whose free runners queue for hours. The jobs of a run
# appear one after another, so one finished job is not a finished run: the names to wait for are taken from the last
# finished CI run of another commit, and the run counts as green only when every one of them exists and has finished,
# none failed, there are at least 12, and the list was the same on two checks in a row.
#
# Settings for tests and slow networks: POLL (seconds between checks, 30), TRIES (checks before giving up, 240),
# GH (the gh program).
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
DRY=${DRY:-0}
GH=${GH:-gh}
POLL=${POLL:-30}
TRIES=${TRIES:-240}

command -v "$GH" >/dev/null || { echo "gh is needed (https://cli.github.com)"; exit 1; }
command -v jq >/dev/null || { echo "jq is needed"; exit 1; }

git fetch -q origin main
SHA=$(git rev-parse "${1:-HEAD}")
git merge-base --is-ancestor "$SHA" origin/main || { echo "$SHA is not on origin/main: merge and push it first"; exit 1; }
VERSION=$(git show "$SHA:internal/state/state.go" | sed -n 's/^const Version = "\(.*\)"$/\1/p')
[ -n "$VERSION" ] || { echo "cannot read Version from internal/state/state.go at $SHA"; exit 1; }
TAG="v$VERSION"
CHANGELOG=$(git show "$SHA:CHANGELOG.md")
grep -q "^## $VERSION" <<<"$CHANGELOG" || { echo "CHANGELOG.md has no entry '## $VERSION' at $SHA"; exit 1; }

nonmac() { jq -c '[.jobs[] | select(.name | test("mac"; "i") | not)]'; }

ci_wait() {
  local id base jobs names want missing pending failed count prev="" stable=0
  for _ in $(seq 1 "$TRIES"); do
    id=$($GH run list --workflow ci.yml --commit "$SHA" --json databaseId -q '.[0].databaseId' 2>/dev/null || true)
    if [ -z "$id" ]; then sleep "$POLL"; continue; fi
    base=$($GH run list --workflow ci.yml --branch main --status completed --limit 10 --json databaseId,headSha \
      -q "[.[] | select(.headSha != \"$SHA\")][0].databaseId" 2>/dev/null || true)
    want="[]"
    if [ -n "$base" ] && [ "$base" != null ]; then
      want=$($GH run view "$base" --json jobs 2>/dev/null | nonmac | jq -c '[.[].name]' || echo "[]")
    fi
    jobs=$($GH run view "$id" --json jobs 2>/dev/null | nonmac || true)
    if [ -z "$jobs" ]; then sleep "$POLL"; continue; fi
    failed=$(echo "$jobs" | jq -r '[.[] | select(.status == "completed" and .conclusion != "success" and .conclusion != "skipped") | .name] | join(", ")')
    if [ -n "$failed" ]; then echo "CI FAILED: $failed (run $id)"; return 1; fi
    pending=$(echo "$jobs" | jq '[.[] | select(.status != "completed")] | length')
    names=$(echo "$jobs" | jq -c '[.[].name] | sort')
    missing=$(jq -n -r --argjson want "$want" --argjson have "$names" '$want - $have | join(", ")')
    count=$(echo "$jobs" | jq length)
    if [ "$names" = "$prev" ]; then stable=$((stable + 1)); else stable=0; fi
    prev=$names
    if [ "$pending" = 0 ] && [ -z "$missing" ] && [ "$count" -ge 12 ] && [ "$stable" -ge 1 ]; then
      echo "CI green: $count jobs (not macOS), run $id"; return 0
    fi
    sleep "$POLL"
  done
  echo "CI did not finish in time (jobs missing: ${missing:-none}, pending: ${pending:-?})"
  return 1
}

echo "release $TAG from $(git rev-parse --short=12 "$SHA")"
ci_wait
if [ "$DRY" = 1 ]; then echo "dry run: stopping before the tag"; exit 0; fi

again=0
[ -n "$(git ls-remote --tags origin "refs/tags/$TAG")" ] && again=1
if [ "$again" = 1 ]; then what="MOVE the existing tag $TAG, DELETE its release and publish it again"; else what="create the tag $TAG and publish it"; fi
if [ "${RELEASE_YES:-0}" != 1 ]; then
  [ -t 0 ] || { echo "no terminal to ask on: set RELEASE_YES=1 to go ahead"; exit 1; }
  read -r -p "This will $what from $(git rev-parse --short=12 "$SHA"). Type the tag name to go ahead: " answer
  [ "$answer" = "$TAG" ] || { echo "not confirmed"; exit 1; }
fi

while [ -n "$($GH run list --workflow release.yml --json status -q '.[] | select(.status != "completed") | .status' | head -1)" ]; do
  echo "a Release run is still going; waiting"; sleep 20
done

if [ "$again" = 1 ]; then
  git tag -f -s "$TAG" -m "om $VERSION" "$SHA"
  $GH release delete "$TAG" --yes || true
  git push -q --force origin "refs/tags/$TAG"
else
  git tag -s "$TAG" -m "om $VERSION" "$SHA"
  git push -q origin "refs/tags/$TAG"
fi

sleep "$POLL"
result=""
for _ in $(seq 1 90); do
  r=$($GH run list --workflow release.yml --json status,conclusion,headSha -q ".[] | select(.headSha==\"$SHA\")" | head -1)
  if [ "$(echo "$r" | jq -r .status 2>/dev/null)" = completed ]; then result=$(echo "$r" | jq -r .conclusion); break; fi
  sleep 20
done
echo "Release workflow: ${result:-did not finish}"
$GH release view "$TAG" --json isDraft,assets -q '"draft=\(.isDraft) assets=\(.assets|length)"'
echo "tag $TAG on origin: $(git ls-remote origin "refs/tags/$TAG^{}" | cut -c1-12), wanted $(git rev-parse --short=12 "$SHA")"
[ "$result" = success ]
