#!/usr/bin/env bash
set -euo pipefail

mkdir -p tmp
if ! test_out=$(heavy -- go test -coverprofile=tmp/cover.out ./... 2>&1); then
  echo "$test_out"
  exit 1
fi

awk '
NR == 1 { next }
{
  split($1, parts, ":")
  file = parts[1]
  n = split(file, segs, "/")
  pkg = segs[1]
  for (i = 2; i < n; i++) {
    pkg = pkg "/" segs[i]
  }
  key = $1
  stmts[key] = $2 + 0
  if (($3 + 0) > 0) {
    hit[key] = 1
  } else if (!(key in hit)) {
    hit[key] = 0
  }
  pkg_of[key] = pkg
}
END {
  for (k in stmts) {
    p = pkg_of[k]
    total[p] += stmts[k]
    if (hit[k] > 0) {
      covered[p] += stmts[k]
    }
  }

  req["sitecraft/internal/auth"] = 70.0
  req["sitecraft/internal/data"] = 65.0
  req["sitecraft/ui/sections"] = 50.0
  req["sitecraft/ui/sections/hero"] = 50.0
  req["sitecraft/ui/pages/admin_articles"] = 50.0
  req["sitecraft/ui/pages/admin_blocks"] = 50.0
  req["sitecraft/ui/pages/admin_leads"] = 50.0

  failed = 0
  for (p in req) {
    pct = 0.0
    if (total[p] > 0) {
      pct = (covered[p] * 100.0) / total[p]
    }
    status = "PASS"
    if (pct < req[p]) {
      status = "FAIL"
      failed = 1
    }
    printf "%-4s %-38s %6.2f%% (min %5.1f%%)\n", status, p, pct, req[p]
  }
  exit failed
}
' tmp/cover.out
