# Sarvam AI + Pipecat FastAPI Voice Agent API

Low-latency FastAPI backend for a real-time voice agent using **Pipecat** (`1.18+`) for pipeline orchestration and **Sarvam AI** for STT (`saaras:v4`), LLM (`sarvam-105b-conversations`), and TTS (`bulbul:v4-flash`).

Designed to be consumed by a separate Next.js frontend.

## Endpoints

- `GET /health` — Health & model configuration check.
- `WS /voice` — Bidirectional WebSocket endpoint using Pipecat `FastAPIWebsocketTransport` + `ProtobufFrameSerializer` (compatible with `@pipecat-ai/client-js` + `@pipecat-ai/websocket-transport` / RTVI).
  - Optional query params:
    - `language`: `auto` (default, auto-detects & auto-switches English/Hindi/Hinglish), `en-IN`, `hi-IN`, or `hinglish`
    - `voice`: Override Bulbul v4 persona ID (e.g. `simran_en_customer`, `aparna_hi_customer`, `shubh_enhi_ads`)
    - `mode`: `transcribe` or `translate`
    - `auto_switch_language`: `true` or `false` (default `true` when `language` is unset/`auto`)
    - `greet_on_connect`: `true` or `false` (default `false`; greets on RTVI `on_client_ready` by default)

## Environment

`app/config.py` loads `.env` first and falls back to `.env.example` (where `SARVAM_API_KEY` is currently set).

Defaults when env values are blank:
- `STT_MODEL=saaras:v4` (`stream_type=fast`, server-side `endpointing="vad"`, `language=None` auto-detect)
- `LLM_MODEL=sarvam-105b-conversations`
- `TTS_MODEL=bulbul:v4-flash` (`min_buffer_size=30`)
  - English: `TTS_LANGUAGE_EN=en-IN`, `TTS_VOICE_EN=simran_en_customer`
  - Hindi: `TTS_LANGUAGE_HI=hi-IN`, `TTS_VOICE_HI=aparna_hi_customer`
  - Hinglish: `TTS_LANGUAGE_HINGLISH=hi-IN`, `TTS_VOICE_HINGLISH=shubh_enhi_ads`
- `AUTO_SWITCH_LANGUAGE=true`
- Audio sample rates: `16000` Hz input, `24000` Hz output

## Quick Start

```bash
./start.sh
```

`start.sh` automatically:
1. Creates `.env` from `.env.example` if missing.
2. Creates `.venv` (using `uv` if installed, or `python3 -m venv`) and installs dependencies.
3. Starts the FastAPI server on `http://0.0.0.0:8000`.

Useful flags:
```bash
./start.sh --reload        # Auto-reload during development
./start.sh --port 8080     # Custom port
./start.sh --test          # Run pytest suite
./start.sh --setup         # Install dependencies and create .env without starting
```

Check health:

```bash
curl http://localhost:8000/health
```

## Connecting from Next.js

Point your Next.js Pipecat WebSocket client (`@pipecat-ai/websocket-transport`) at:

```text
ws://localhost:8000/voice
```
