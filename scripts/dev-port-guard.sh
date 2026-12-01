#!/usr/bin/env bash
# Pre-start guard для `mise run dev`: убирает осиротевший tmp/main прошлого air-сеанса,
# который держит порт и мешает новому серверу сделать bind.
set -euo pipefail

port="${PORT:-8080}"
root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"

listening="$(ss -ltnH "( sport = :${port} )" 2>/dev/null || true)"
[[ -z "$listening" ]] && exit 0

listener="$(ss -ltnpH "( sport = :${port} )" 2>/dev/null | sed -n 's/.*pid=\([0-9]*\).*/\1/p' | head -n1 || true)"

pids=()
if [[ -n "$listener" ]]; then
  exe="$(readlink "/proc/${listener}/exe" 2>/dev/null || true)"
  exe="${exe% \(deleted\)}"
  cwd="$(readlink -f "/proc/${listener}/cwd" 2>/dev/null || true)"
  # Чужой процесс не трогаем — только наш dev-билд из этого репозитория.
  if [[ "$exe" == "$root/tmp/main" && "$cwd" == "$root" ]]; then
    pids=("$listener")
  elif [[ -n "$exe" || -n "$cwd" ]]; then
    echo "[dev] Port ${port} is in use by PID ${listener} (${exe:-unknown}). Stop it manually." >&2
    exit 1
  fi
fi

# Fallback при yama ptrace_scope=1 / sandbox: `ss -p` и `/proc/<pid>/{exe,cwd}`
# могут быть скрыты, но `/proc/<pid>/cmdline` у процессов того же UID доступен.
if [[ ${#pids[@]} -eq 0 ]]; then
  my_uid="$(id -u)"
  for cmdline_file in /proc/[0-9]*/cmdline; do
    [[ -r "$cmdline_file" ]] || continue
    pid="${cmdline_file#/proc/}"
    pid="${pid%/cmdline}"
    [[ "$pid" == "$$" ]] && continue
    proc_uid="$(stat -c %u "/proc/${pid}" 2>/dev/null || true)"
    [[ "$proc_uid" == "$my_uid" ]] || continue
    argv0=""
    { IFS= read -r -d '' argv0 < "$cmdline_file"; } 2>/dev/null || true
    if [[ "$argv0" == "$root/tmp/main" ]]; then
      pids+=("$pid")
    elif [[ "$argv0" == "./tmp/main" ]]; then
      cwd="$(readlink -f "/proc/${pid}/cwd" 2>/dev/null || true)"
      if [[ "$cwd" == "$root" ]]; then
        pids+=("$pid")
      fi
    fi
  done
fi

if [[ ${#pids[@]} -eq 0 ]]; then
  echo "[dev] Port ${port} is in use by another process (PID ${listener:-unavailable}). Stop it manually." >&2
  exit 1
fi

echo "[dev] Stopping stale dev server PID(s) ${pids[*]} on :${port}"
for pid in "${pids[@]}"; do
  kill "$pid" 2>/dev/null || true
done
for _ in {1..20}; do
  still_alive=0
  for pid in "${pids[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      still_alive=1
      break
    fi
  done
  [[ "$still_alive" -eq 0 ]] && break
  sleep 0.1
done
forced=0
for pid in "${pids[@]}"; do
  if kill -0 "$pid" 2>/dev/null; then
    kill -9 "$pid" 2>/dev/null || true
    forced=1
  fi
done
if [[ "$forced" -eq 1 ]]; then
  sleep 0.2
fi

remaining="$(ss -ltnH "( sport = :${port} )" 2>/dev/null || true)"
if [[ -n "$remaining" ]]; then
  echo "[dev] Port ${port} is still busy after cleanup." >&2
  exit 1
fi
