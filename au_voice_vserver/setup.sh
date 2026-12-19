#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

if command -v npx >/dev/null 2>&1; then
  echo "Installing Sarvam voice-agents skill..."
  npx --yes skills add sarvamai/skills --skill voice-agents
else
  echo "Warning: npx not found; skipping skill installation (npx skills add sarvamai/skills --skill voice-agents)."
fi

exec ./start.sh --setup
