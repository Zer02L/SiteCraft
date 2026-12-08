#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT=$(cd "$(dirname "$0")/.." && pwd)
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

find_chrome() {
  local cand
  for cand in "${CHROME_PATH:-}" "${CHROME_BIN:-}"; do
    if [ -n "$cand" ] && [ -x "$cand" ]; then
      echo "$cand"
      return 0
    fi
  done

  for cand in chromium chromium-browser google-chrome google-chrome-stable; do
    if command -v "$cand" >/dev/null 2>&1; then
      command -v "$cand"
      return 0
    fi
  done

  shopt -s nullglob
  for cand in /nix/store/*-chromium-*/bin/chromium; do
    if [[ "$cand" != *unwrapped* ]] && [ -x "$cand" ]; then
      shopt -u nullglob
      echo "$cand"
      return 0
    fi
  done
  shopt -u nullglob

  for cand in brave brave-browser; do
    if command -v "$cand" >/dev/null 2>&1; then
      command -v "$cand"
      return 0
    fi
  done

  return 1
}

CHROME_EXEC=$(find_chrome || true)
if [ -z "$CHROME_EXEC" ]; then
  if [ "${ALLOW_SKIP_LIGHTHOUSE:-0}" = "1" ]; then
    echo "Lighthouse check skipped: Chromium/Chrome binary not found."
    exit 0
  fi
  echo "ERROR: Chromium/Chrome binary not found. Set CHROME_BIN or CHROME_PATH." >&2
  exit 1
fi

LHCI_CMD=()
if command -v lhci >/dev/null 2>&1; then
  LHCI_CMD=(lhci)
elif command -v npx >/dev/null 2>&1; then
  LHCI_CMD=(npx --yes @lhci/cli@0.15.1)
else
  if [ "${ALLOW_SKIP_LIGHTHOUSE:-0}" = "1" ]; then
    echo "Lighthouse check skipped: neither lhci nor npx is installed."
    exit 0
  fi
  echo "ERROR: lhci not found (install @lhci/cli or ensure npx is on PATH)." >&2
  exit 1
fi

if [ ! -x "$REPO_ROOT/bin/server" ]; then
  echo "ERROR: $REPO_ROOT/bin/server not found. Run 'mise run build' first." >&2
  exit 1
fi

PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')
mkdir -p "$TMP_DIR/data" "$TMP_DIR/uploads" "$TMP_DIR/lhci"

(
  cd "$REPO_ROOT"
  exec env -u PORT APP_ENV=development UPLOADS_DIR="$TMP_DIR/uploads" "$REPO_ROOT/bin/server" serve \
    --http "127.0.0.1:$PORT" \
    --dir "$TMP_DIR/data" \
    --db "$TMP_DIR/data/lighthouse.db" \
    --preset presets/b2b_legal.json >"$TMP_DIR/server.log" 2>&1
) &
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
  echo "Server failed to become healthy within 6s" >&2
  cat "$TMP_DIR/server.log" >&2
  exit 1
fi

export CHROME_PATH="$CHROME_EXEC"

(
  cd "$TMP_DIR/lhci"
  "${LHCI_CMD[@]}" collect \
    --config="$REPO_ROOT/.lighthouserc.json" \
    --chromePath="$CHROME_EXEC" \
    --url="http://127.0.0.1:$PORT/" \
    --url="http://127.0.0.1:$PORT/blog" \
    --url="http://127.0.0.1:$PORT/shop"
)

assert_rc=0
(
  cd "$TMP_DIR/lhci"
  "${LHCI_CMD[@]}" assert --config="$REPO_ROOT/.lighthouserc.json"
) || assert_rc=$?

python3 - "$TMP_DIR/lhci/.lighthouseci" "$assert_rc" <<'PY'
import glob, json, os, sys
lh_dir = sys.argv[1]
assert_rc = int(sys.argv[2])
reports = sorted(glob.glob(os.path.join(lh_dir, "lhr-*.json")))
for path in reports:
    with open(path, "r", encoding="utf-8") as f:
        data = json.load(f)
    url = data.get("finalDisplayedUrl") or data.get("requestedUrl") or path
    cats = data.get("categories", {})
    scores = {k: round((v.get("score") or 0) * 100) for k, v in cats.items()}
    print(f"Lighthouse {url}: perf={scores.get('performance')} a11y={scores.get('accessibility')} bp={scores.get('best-practices')} seo={scores.get('seo')}")
    if assert_rc != 0:
        audits = data.get("audits", {})
        for cat_id, cat in cats.items():
            for ref in cat.get("auditRefs", []):
                aid = ref.get("id")
                a = audits.get(aid, {})
                sc = a.get("score")
                if sc is not None and sc < 1:
                    print(f"  FAIL [{cat_id}] {aid}: score={sc} title={a.get('title')} val={a.get('displayValue', '')}")
sys.exit(assert_rc)
PY
