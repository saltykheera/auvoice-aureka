#!/usr/bin/env bash
set -e

ROOT_DIR="$(cd "$(dirname "$0")" && pwd)"
PIDS=()

cleanup() {
  echo ""
  echo "Stopping all services..."
  for pid in "${PIDS[@]}"; do
    kill "$pid" 2>/dev/null || true
  done
  exit 0
}
trap cleanup INT TERM

# Check prerequisites
for cmd in go python3 node npm; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "Error: '$cmd' is not installed. Please install it first."
    exit 1
  fi
done

# 1. Start Bank API (Go)
echo "[1/3] Starting Bank API (http://localhost:8080)..."
(
  cd "$ROOT_DIR/au_voice_bankapi"
  if [ ! -f .env.local ] && [ -f .env.example ]; then
    cp .env.example .env.local
  fi
  export PORT="${PORT:-8080}"
  go mod download
  exec go run .
) &
PIDS+=($!)

# 2. Start Voice Server (Python / FastAPI)
echo "[2/3] Starting Voice Server (http://localhost:8000)..."
(
  cd "$ROOT_DIR/au_voice_vserver"
  if [ ! -f .env ] && [ -f .env.example ]; then
    cp .env.example .env
    echo "Created au_voice_vserver/.env from .env.example (please set SARVAM_API_KEY)."
  fi
  if [ ! -f .env.local ] && [ -f .env.example ]; then
    cp .env.example .env.local
  fi
  if [ ! -d .venv ]; then
    python3 -m venv .venv
  fi
  source .venv/bin/activate
  pip install -q -r requirements.txt
  exec uvicorn main:app --host 0.0.0.0 --port 8000
) &
PIDS+=($!)

# 3. Start Client (Next.js)
echo "[3/3] Starting Client (http://localhost:3000)..."
(
  cd "$ROOT_DIR/auvoice_client"
  if [ ! -f .env.local ] && [ -f .env.example ]; then
    cp .env.example .env.local
  fi
  if [ ! -d node_modules ]; then
    npm install
  fi
  exec npm run dev
) &
PIDS+=($!)

echo ""
echo "All services started:"
echo "  - Client:       http://localhost:3000"
echo "  - Voice Server: http://localhost:8000/health"
echo "  - Bank API:     http://localhost:8080"
echo "Press Ctrl+C to stop all services."

wait
