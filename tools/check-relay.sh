#!/usr/bin/env bash
# Only generated media and loopback HTTP fixtures. Require each named check:
# a missing test or a skipped FFmpeg fixture must not produce a green release.
set -euo pipefail
bin=${1:?provide a compiled ChanMesh test binary}
command -v ffmpeg >/dev/null
cases=(
  TestGameGuardSourceReservation
  TestGameGuardContradictoryPrimaryAndOrdinaryTV
  TestVODRestartPreservesDeadline
  TestSimultaneousSharedLoginPinsOpenOneUpstream
  TestLiveSourceSelectionJoinsOpenFeed
  TestFreshDecoderJoinDoesNotDisturbRoom
  TestSharedLoginCancelledJoinAndThreeRetries
  TestSpliceTrackStartAcrossReads
  TestCadenceBoundedAndLocal
  TestBurstyFeedKeepsSingleReservation
)
pattern=$(IFS='|'; echo "${cases[*]}")
log=$(mktemp)
trap 'rm -f "$log"' EXIT
"$bin" -test.v -test.timeout=3m -test.run="^($pattern)$" | tee "$log"
for name in "${cases[@]}"; do
  grep -q "^--- PASS: $name " "$log" || {
    echo "Required relay check did not pass: $name" >&2
    exit 1
  }
done
if grep -qE '^[[:space:]]*--- SKIP:' "$log"; then
  echo 'A relay scenario was skipped' >&2
  exit 1
fi
