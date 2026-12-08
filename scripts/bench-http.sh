#!/usr/bin/env bash
set -euo pipefail

TMP_DIR=$(mktemp -d)
SRV_PID=""

cleanup() {
  if [ -n "$SRV_PID" ]; then
    kill "$SRV_PID" >/dev/null 2>&1 || true
    wait "$SRV_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')
mkdir -p "$TMP_DIR/data" "$TMP_DIR/uploads"

env -u PORT UPLOADS_DIR="$TMP_DIR/uploads" ./bin/server serve \
  --http "127.0.0.1:$PORT" \
  --dir "$TMP_DIR/data" \
  --db "$TMP_DIR/data/bench.db" \
  --preset presets/b2c_auto.json >"$TMP_DIR/server.log" 2>&1 &
SRV_PID=$!

ready=0
for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:$PORT/health" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then
  echo "Server failed to become healthy within 6s"
  cat "$TMP_DIR/server.log"
  exit 1
fi

# Warmup cache before measuring concurrency
curl -fsS "http://127.0.0.1:$PORT/" >/dev/null

oha -n 500 -c 20 --no-tui --output-format json "http://127.0.0.1:$PORT/" >"$TMP_DIR/oha.json"

jq -e '
  .metrics.success_rate == 1 and
  (.statusCodeDistribution["200"] // 0) == 500 and
  ((.errorDistribution // {}) | length) == 0
' "$TMP_DIR/oha.json" >/dev/null

if grep -qi "SQLITE_BUSY" "$TMP_DIR/server.log"; then
  echo "ERROR: SQLITE_BUSY detected in server logs:"
  grep -i "SQLITE_BUSY" "$TMP_DIR/server.log"
  exit 1
fi

jq -r '
  "HTTP Load Check (500 reqs, 20 concurrency): 500/500 OK, 0 SQLITE_BUSY | " +
  "RPS=" + (.metrics.requests_per_sec | round | tostring) +
  " p50=" + (.metrics.latency_ms.p50 | tostring) + "ms" +
  " p95=" + (.metrics.latency_ms.p95 | tostring) + "ms" +
  " p99=" + (.metrics.latency_ms.p99 | tostring) + "ms" +
  (if (.firstBytePercentiles.p95 // null) != null then " ttfb_p95=" + (((.firstBytePercentiles.p95 * 100000) | round) / 100 | tostring) + "ms" else "" end)
' "$TMP_DIR/oha.json"
