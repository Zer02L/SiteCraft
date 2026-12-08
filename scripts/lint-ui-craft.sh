#!/usr/bin/env bash
set -euo pipefail

LINT_BIN=""
for candidate in \
  "${UI_CRAFT_LINT:-}" \
  ".agents/skills/ui-craft/scripts/ui-lint.py" \
  "$HOME/.agents/skills/ui-craft/scripts/ui-lint.py" \
  "$HOME/.claude/skills/ui-craft/scripts/ui-lint.py" \
  "$HOME/.skills-manager/skills/ui-craft/scripts/ui-lint.py" \
  "$HOME/.config/skills/ui-craft/scripts/ui-lint.py"; do
  if [ -n "$candidate" ] && [ -f "$candidate" ]; then
    LINT_BIN="$candidate"
    break
  fi
done

if [ -z "$LINT_BIN" ]; then
  echo "INFO: ui-craft ui-lint.py not installed on this machine; skipping optional lint:ui-craft."
  exit 0
fi

python3 "$LINT_BIN" lint --profile commercial ui/layouts ui/components ui/sections ui/pages
