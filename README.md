<div align="center">
  <img src="auvoice_banner.png" alt="AU Voice Agent Banner" />
</div>

# AU Voice Agent

A real-time conversational AI banking assistant built with a **Next.js** frontend, a **FastAPI + Pipecat** voice server powered by **Sarvam AI** (`saaras:v4` STT, `sarvam-105b` LLM, `bulbul:v4-flash` TTS), and a **Go + SQLite** mock banking backend.

---

## Architecture

<div align="center">
  <img src="architecture.png" alt="System Architecture" />
</div>

1. **Client (`auvoice_client`)** streams microphone audio over WebSocket (`ws://localhost:8000/voice`) and plays back synthesized responses with live transcripts.
2. **Voice Server (`au_voice_vserver`)** orchestrates the real-time audio pipeline (STT → LLM → TTS), handles barge-in, queries the RAG knowledge base, and routes tool calls.
3. **Bank API (`au_voice_bankapi`)** serves mock customer auth, profiles, savings, FDs, loans, EMIs, cards, and transactions backed by SQLite.

---

## Repositories

| Component | Directory | Repository |
| :--- | :--- | :--- |
| **Client** (Frontend) | `auvoice_client/` | [saltykheera/auvoice-frontend](https://github.com/saltykheera/auvoice-frontend) |
| **Voice Server** (FastAPI + Pipecat) | `au_voice_vserver/` | [saltykheera/auvoice](https://github.com/saltykheera/auvoice) |
| **Bank API** (Go + SQLite) | `au_voice_bankapi/` | [saltykheera/bank-backend](https://github.com/saltykheera/bank-backend) |

---

## Quick Start (All-in-One)

- **Mac / Linux:** `./start.sh`
- **Windows:** `start.bat`
- **Docker:** `docker compose up --build`

---

## 1. Client (`auvoice_client`)

Next.js (React 19) web client using `@pipecat-ai/client-js` and `@pipecat-ai/websocket-transport`.

### Run Locally (Mac & Windows)

```bash
cd auvoice_client
npm install
npm run dev
```

Open [http://localhost:3000](http://localhost:3000) in your browser.

---

## 2. Voice Server (`au_voice_vserver`)

<div align="center">
  <img src="voice-agent-architecture.png" alt="Voice Agent Architecture" />
</div>

FastAPI server using **Pipecat** to stream VAD, STT, LLM, and TTS frames concurrently without waiting for the previous stage to finish, with tool calling and RAG knowledge base support.

### Setup Environment

Create `au_voice_vserver/.env` from `.env.example` and add your `SARVAM_API_KEY`:

```env
SARVAM_API_KEY=your_sarvam_api_key
BANK_API_URL=http://localhost:8080
```

### Run Locally

**Mac / Linux:**

```bash
cd au_voice_vserver
./start.sh
```

**Windows (PowerShell):**

```powershell
cd au_voice_vserver
python -m venv .venv
.venv\Scripts\Activate.ps1
pip install -r requirements.txt
uvicorn main:app --host 0.0.0.0 --port 8000
```

Health check: [http://localhost:8000/health](http://localhost:8000/health)

---

## 3. Bank API (`au_voice_bankapi`)

Go mock banking API backed by SQLite (`bank.db`).

### Run Locally (Mac & Windows)

```bash
cd au_voice_bankapi
go mod download
go run .
```

The server starts on `http://localhost:8080` by default.
