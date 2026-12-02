#!/usr/bin/env bash
#
# Hot-path benchmark + pprof harness for EdgeNode.
#
# Runs the benchmarks of the request-critical packages with allocation accounting and
# writes a CPU and memory profile per package, so real CPU/alloc hotspots are found with
# data instead of guessed at. Inspect a profile with:
#     go tool pprof -top   $OUT/<pkg>.cpu.prof
#     go tool pprof -top   $OUT/<pkg>.mem.prof     # allocated space
#     go tool pprof -alloc_objects -top $OUT/<pkg>.mem.prof
#
# For a LIVE node, pprof is already registered (cmd/edge-node imports net/http/pprof);
# expose it on localhost and pull a profile, e.g.:
#     go tool pprof http://127.0.0.1:<pprofPort>/debug/pprof/profile?seconds=30
#     go tool pprof http://127.0.0.1:<pprofPort>/debug/pprof/heap
#
# Env:
#   OUT   output dir (default /tmp/edge-node-bench)
#   PKGS  space-separated package list (default: the hot-path set below)
#   BENCH -bench regexp (default .)
#   TAGS  build tags (default community)
#   COUNT -count (default 1)
set -uo pipefail

export PATH="$PATH:/usr/local/go/bin"
export GOTMPDIR="${GOTMPDIR:-${TMPDIR:-/tmp}/edge-node-gotmp}"
export GOFLAGS="${GOFLAGS:--mod=readonly}"
export CGO_ENABLED=1
mkdir -p "$GOTMPDIR"

OUT="${OUT:-/tmp/edge-node-bench}"
BENCH="${BENCH:-.}"
TAGS="${TAGS:-community}"
COUNT="${COUNT:-1}"
PKGS="${PKGS:-
./internal/waf/injectionutils
./internal/waf
./internal/caches
./internal/delivery
./internal/httpcache
./internal/stats
./internal/utils/bytepool
}"

mkdir -p "$OUT"
OUT="$(cd "$OUT" && pwd)"
cd "$(dirname "$0")/.."

summary="$OUT/summary.txt"
: > "$summary"
failed=0

for pkg in $PKGS; do
  name="$(echo "$pkg" | sed 's#^\./##; s#[/.]#_#g')"
  echo "== benchmarking $pkg =="
  # -o keeps the test binary (which -cpuprofile retains) out of the source tree.
  go test -tags="$TAGS" -run='^$' -bench="$BENCH" -benchmem -count="$COUNT" \
    -o "$OUT/${name}.test" -cpuprofile="$OUT/${name}.cpu.prof" -memprofile="$OUT/${name}.mem.prof" \
    "$pkg" >"$OUT/${name}.txt" 2>&1
  rc=$?
  if [ $rc -ne 0 ]; then
    echo "  FAILED (rc=$rc); see $OUT/${name}.txt"
    echo "### $pkg: FAILED" >>"$summary"
    tail -5 "$OUT/${name}.txt" | sed 's/^/    /'
    failed=1
    continue
  fi
  echo "### $pkg" >>"$summary"
  grep -E '^Benchmark' "$OUT/${name}.txt" >>"$summary" || true
  grep -E '^Benchmark' "$OUT/${name}.txt" | sed 's/^/  /' | head -20
done

echo
echo "profiles + raw output in $OUT"
echo "summary: $summary"
exit $failed
