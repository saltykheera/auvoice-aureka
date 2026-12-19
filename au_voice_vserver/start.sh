#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

HOST="${HOST:-0.0.0.0}"
PORT="${PORT:-8000}"
RELOAD="${RELOAD:-false}"
RUN_TESTS=false
SETUP_ONLY=false

usage() {
  cat <<'EOF'
Usage: ./start.sh [OPTIONS]

Bootstrap and start the Sarvam + Pipecat FastAPI voice agent server.

Options:
  --port PORT      Port to bind (default: 8000, or $PORT)
  --host HOST      Host to bind (default: 0.0.0.0, or $HOST)
  --reload         Enable uvicorn auto-reload for development
  --setup          Install dependencies and prepare .env without starting the server
  --test           Install dev dependencies and run the pytest suite
  -h, --help       Show this help message
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --port)
      PORT="$2"
      shift 2
      ;;
    --host)
      HOST="$2"
      shift 2
      ;;
    --reload)
      RELOAD=true
      shift
      ;;
    --setup)
      SETUP_ONLY=true
      shift
      ;;
    --test)
      RUN_TESTS=true
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage
      exit 1
      ;;
  esac
done

ensure_env() {
  if [[ ! -f .env && -f .env.example ]]; then
    cp .env.example .env
    echo "Created .env from .env.example"
  fi
}

find_python() {
  for candidate in python3.12 python3.11 python3.13 python3; do
    if command -v "$candidate" >/dev/null 2>&1; then
      if "$candidate" -c 'import sys; raise SystemExit(0 if sys.version_info >= (3, 11) else 1)' 2>/dev/null; then
        echo "$candidate"
        return 0
      fi
    fi
  done
  return 1
}

ensure_venv() {
  if [[ ! -d .venv ]]; then
    echo "Creating virtual environment in .venv..."
    if command -v uv >/dev/null 2>&1; then
      uv venv --python ">=3.11,<3.14" .venv
    else
      local py_bin
      py_bin="$(find_python)" || {
        echo "Error: Python 3.11+ is required (or install uv: https://docs.astral.sh/uv/)." >&2
        exit 1
      }
      "$py_bin" -m venv .venv
    fi
  fi

  local need_install=false
  if [[ ! -x .venv/bin/uvicorn ]]; then
    need_install=true
  fi
  if [[ "$RUN_TESTS" == true && ! -x .venv/bin/pytest ]]; then
    need_install=true
  fi

  if [[ "$need_install" == true ]]; then
    echo "Installing dependencies..."
    if command -v uv >/dev/null 2>&1; then
      if [[ "$RUN_TESTS" == true ]]; then
        uv pip install --python .venv/bin/python -r pyproject.toml --extra dev
      else
        uv pip install --python .venv/bin/python -r pyproject.toml
      fi
    else
      .venv/bin/python -m pip install --upgrade pip
      .venv/bin/pip install -r requirements.txt
      if [[ "$RUN_TESTS" == true ]]; then
        .venv/bin/pip install pytest httpx
      fi
    fi
  fi
}

check_api_key() {
  local key=""
  if [[ -n "${SARVAM_API_KEY:-}" ]]; then
    key="$SARVAM_API_KEY"
  elif [[ -f .env ]]; then
    key="$(grep -E '^SARVAM_API_KEY=' .env | head -n1 | cut -d'=' -f2- | tr -d '"'\''[:space:]')" || true
  fi

  if [[ -z "$key" ]]; then
    echo "Warning: SARVAM_API_KEY is not set in .env or environment."
    echo "         /health will work, but /voice connections will be rejected until you set SARVAM_API_KEY."
  fi
}

ensure_env
ensure_venv

if [[ "$RUN_TESTS" == true ]]; then
  exec .venv/bin/pytest -v
fi

if [[ "$SETUP_ONLY" == true ]]; then
  echo "Setup complete. Run ./start.sh to start the server."
  exit 0
fi

check_api_key

UVICORN_ARGS=(main:app --host "$HOST" --port "$PORT")
if [[ "$RELOAD" == true ]]; then
  UVICORN_ARGS+=(--reload)
fi

echo "Starting Sarvam + Pipecat Voice Agent API on http://${HOST}:${PORT}"
echo "  Health check: http://localhost:${PORT}/health"
echo "  Voice WS:     ws://localhost:${PORT}/voice"
exec .venv/bin/uvicorn "${UVICORN_ARGS[@]}"
