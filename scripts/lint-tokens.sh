#!/usr/bin/env bash
# ==============================================================================
# Design Token Linter & Anti-Slop Guard for SiteCraft
# Recursively verifies that UI templates under ui/ do not use hardcoded palette
# utilities (e.g. text-gray-500, bg-slate-800, border-stone-800) and adhere to
# semantic design tokens.
#
# Explicit documented waiver:
# - ui/pages/invoice.templ: A4 print-ready B2B invoice intentionally uses a
#   fixed high-contrast print slate palette independent of storefront themes
#   (matches // ui-craft-waive: RFX-CLR-RAW-GRAY).
# ==============================================================================

set -euo pipefail

echo "==> Linting UI templates recursively for semantic design token compliance..."

VIOLATIONS=$(find ui/ -name '*.templ' ! -path 'ui/pages/invoice.templ' -print0 |
  xargs -0 grep -Hn -E '\b(bg|text|border)-(gray|slate|zinc|neutral|stone)-[0-9]+' || true)

if [ -n "$VIOLATIONS" ]; then
  echo "❌ Error: Found hardcoded color utilities in UI templates!"
  echo "Always use semantic tokens (e.g. bg-surface, text-content, text-on-primary, border-content/10):"
  echo ""
  echo "$VIOLATIONS"
  exit 1
fi

echo "✅ All UI templates strictly comply with semantic design tokens."
exit 0
