# Telemetry & Audit Dashboard API Guide (`telemetry.db`)

Reference for building the **Next.js Audit & Analytics Dashboard** on top of the `auvoice` SQLite telemetry database (`data/telemetry.db`).

---

## 1. Connection & Auth

- **Production Base URL:** `https://13.201.186.110.sslip.io`
- **Local Dev Base URL:** `http://localhost:8000`
- **CORS:** Enabled (`ALLOWED_ORIGINS`, default `*`).
- **Authentication:** Optional. If `AUDIT_API_KEY` is configured on the server, pass it via **either**:
  - `X-Audit-Key: <AUDIT_API_KEY>`
  - `Authorization: Bearer <AUDIT_API_KEY>`
  *(If `AUDIT_API_KEY` is not set, all `/api/audit/*` endpoints are open for local/dev testing.)*

---

## 2. REST Endpoints

### 2.1 `GET /api/audit/summary`
Returns aggregate KPIs for dashboard cards and charts.

- **Query Params:**
  - `hours` *(optional integer, `1–720`)*: filter metrics to the last `N` hours (omit for all-time).

- **Response:**
```json
{
  "success": true,
  "data": {
    "calls": {
      "total": 24,
      "active": 1,
      "ended": 23,
      "verified": 18,
      "avg_duration_s": 64.5,
      "total_turns": 142,
      "total_barge_ins": 11,
      "total_errors": 0
    },
    "latency_ms": {
      "avg_e2e_ms": 298.4,
      "p50_e2e_ms": 286.0,
      "p95_e2e_ms": 442.1,
      "avg_llm_ttfb_ms": 176.2,
      "avg_tts_ttfb_ms": 108.5,
      "avg_tts_ttfa_ms": 219.0
    },
    "languages": {
      "en": 62,
      "hinglish": 54,
      "hi": 26
    },
    "tools": {
      "total_calls": 47,
      "success_rate_pct": 97.87,
      "by_tool": [
        {
          "tool_name": "verify_customer",
          "calls": 18,
          "success_count": 18,
          "avg_latency_ms": 12.4
        }
      ]
    }
  }
}
```

---

### 2.2 `GET /api/audit/calls`
Lists live (`active`) and completed (`ended`) voice sessions, newest first.

- **Query Params:**
  - `limit` *(1–200, default `50`)*
  - `offset` *(default `0`)*
  - `status` *(`active` | `ended`, optional)*
  - `cif_id` *(e.g. `CIF100001`, optional)*

- **Response:**
```json
{
  "success": true,
  "data": {
    "calls": [
      {
        "call_id": "call_a1b2c3d4e5f6",
        "status": "active",
        "transport": "webrtc",
        "started_at": "2026-12-16T08:05:12.123456+00:00",
        "ended_at": null,
        "duration_s": null,
        "requested_language": null,
        "requested_voice": null,
        "stt_model": "saaras:v4",
        "llm_model": "sarvam-105b-conversations",
        "tts_model": "bulbul:v4-flash",
        "verified_cif_id": "CIF100001",
        "verified_customer_name": "Anjali Sharma",
        "barge_in_count": 1,
        "turn_count": 4,
        "tool_call_count": 3,
        "error_count": 0,
        "end_reason": null
      }
    ],
    "total": 24,
    "limit": 50,
    "offset": 0
  }
}
```

---

### 2.3 `GET /api/audit/calls/{call_id}`
Returns the full audit timeline for a single call: session metadata, every conversation turn (transcript + latency + token/audio usage), every tool call (with sanitized args and HTTP status), and system events (`client_ready`, `customer_verified`, `language_switched`, `barge_in`, `idle_nudge`, `stt_error`, `pipeline_error`).

- **Response:**
```json
{
  "success": true,
  "data": {
    "call": { "...": "same shape as /api/audit/calls item" },
    "turns": [
      {
        "id": 1,
        "call_id": "call_a1b2c3d4e5f6",
        "turn_index": 1,
        "started_at": "2026-12-16T08:05:18.000000+00:00",
        "user_text": "Mera balance check karna hai",
        "bot_text": "Zaroor, verify karne ke liye apna poora naam aur mobile number batayein.",
        "stt_language": "hi-IN",
        "tts_mode": "hinglish",
        "tts_voice": "shubh_enhi_ads",
        "interrupted": 0,
        "llm_ttfb_ms": 173.4,
        "tts_ttfb_ms": 102.1,
        "tts_ttfa_ms": 215.8,
        "turn_e2e_ms": 291.0,
        "stt_audio_s": 3.52,
        "tts_chars": 72,
        "prompt_tokens": 914,
        "completion_tokens": 28,
        "cache_read_tokens": 864,
        "reasoning_tokens": 0
      }
    ],
    "tool_calls": [
      {
        "id": 1,
        "call_id": "call_a1b2c3d4e5f6",
        "tool_name": "verify_customer",
        "arguments": { "customer_name": "Anjali Sharma", "mobile_no": "******0369" },
        "status_code": 200,
        "success": 1,
        "latency_ms": 11.8,
        "outcome": "VERIFIED:CIF100001",
        "error_msg": null,
        "created_at": "2026-12-16T08:05:25.000000+00:00"
      }
    ],
    "events": [
      {
        "id": 1,
        "call_id": "call_a1b2c3d4e5f6",
        "event_type": "call_started",
        "severity": "info",
        "message": "Call connected via webrtc",
        "metadata": { "transport": "webrtc", "language": null },
        "created_at": "2026-12-16T08:05:12.123456+00:00"
      }
    ]
  }
}
```

---

### 2.4 `GET /api/audit/tool-calls`
Live feed of recent tool invocations across all calls.

- **Query Params:**
  - `limit` *(1–200, default `50`)*
  - `tool_name` *(optional exact name, e.g. `verify_customer`, `get_fd_rates`)*
  - `success` *(`true` | `false`, optional)*

- **Response:**
```json
{
  "success": true,
  "data": [
    {
      "id": 12,
      "call_id": "call_a1b2c3d4e5f6",
      "tool_name": "get_fd_rates",
      "arguments": { "residency": "DOMESTIC", "customer_type": "SENIOR_CITIZEN", "months": 12 },
      "status_code": 200,
      "success": 1,
      "latency_ms": 8.4,
      "outcome": "1 rows",
      "error_msg": null,
      "created_at": "2026-12-16T08:06:01.000000+00:00",
      "verified_cif_id": "CIF100001",
      "verified_customer_name": "Anjali Sharma",
      "transport": "webrtc"
    }
  ]
}
```

---

## 3. Recommended Next.js Dashboard UI (`/audit` page)

1. **Top KPI Bar** (`GET /api/audit/summary?hours=24`, poll every `5s`):
   - **Active Callers** (`calls.active` with live green dot)
   - **Total Calls / Verified Rate** (`calls.total`, `calls.verified`)
   - **Latency (p50 / p95 E2E + LLM TTFB + TTS TTFA)**
   - **Tool Success Rate** (`tools.success_rate_pct`) & **Barge-ins**
2. **Multilingual & Tool Breakdown Charts:**
   - Language distribution (`en` vs `hinglish` vs `hi`)
   - Top tools bar table (`by_tool`: calls, success count, avg ms)
3. **Calls Table (`GET /api/audit/calls`):**
   - Filter tabs: `All` | `Active` | `Ended`, plus search by `cif_id`
   - Columns: Status badge, Caller (`verified_customer_name` / `verified_cif_id` or `Unverified`), Transport (`webrtc` / `websocket`), Turns, Tools, Barge-ins, Duration, Started At
   - Clicking a row opens a **Call Inspector Drawer** calling `GET /api/audit/calls/{call_id}` with 3 tabs:
     - **Transcript & Latency** (turn-by-turn user/bot bubbles + `stt_language`, `tts_mode`, `llm_ttfb_ms`, `tts_ttfa_ms`, `turn_e2e_ms`)
     - **Tool Calls** (sanitized args, status code, outcome, latency ms)
     - **Audit Events** (`call_started`, `customer_verified`, `language_switched`, `barge_in`, `idle_nudge`, `call_ended`)
4. **Live Tool Activity Feed (`GET /api/audit/tool-calls?limit=25`):**
   - Shows real-time tool invocations across active sessions.

---

## 4. TypeScript Types for Next.js

```ts
export interface AuditSummary {
  calls: {
    total: number;
    active: number;
    ended: number;
    verified: number;
    avg_duration_s: number | null;
    total_turns: number;
    total_barge_ins: number;
    total_errors: number;
  };
  latency_ms: {
    avg_e2e_ms: number | null;
    p50_e2e_ms: number | null;
    p95_e2e_ms: number | null;
    avg_llm_ttfb_ms: number | null;
    avg_tts_ttfb_ms: number | null;
    avg_tts_ttfa_ms: number | null;
  };
  languages: Record<string, number>;
  tools: {
    total_calls: number;
    success_rate_pct: number;
    by_tool: Array<{
      tool_name: string;
      calls: number;
      success_count: number;
      avg_latency_ms: number | null;
    }>;
  };
}

export interface AuditCall {
  call_id: string;
  status: "active" | "ended";
  transport: "webrtc" | "websocket";
  started_at: string;
  ended_at: string | null;
  duration_s: number | null;
  requested_language: string | null;
  requested_voice: string | null;
  stt_model: string;
  llm_model: string;
  tts_model: string;
  verified_cif_id: string | null;
  verified_customer_name: string | null;
  barge_in_count: number;
  turn_count: number;
  tool_call_count: number;
  error_count: number;
  end_reason: string | null;
}

export interface AuditTurn {
  id: number;
  call_id: string;
  turn_index: number;
  started_at: string;
  user_text: string | null;
  bot_text: string | null;
  stt_language: string | null;
  tts_mode: string | null;
  tts_voice: string | null;
  interrupted: number;
  llm_ttfb_ms: number | null;
  tts_ttfb_ms: number | null;
  tts_ttfa_ms: number | null;
  turn_e2e_ms: number | null;
  stt_audio_s: number | null;
  tts_chars: number | null;
  prompt_tokens: number | null;
  completion_tokens: number | null;
  cache_read_tokens: number | null;
  reasoning_tokens: number | null;
}

export interface AuditToolCall {
  id: number;
  call_id: string;
  tool_name: string;
  arguments?: Record<string, unknown>;
  status_code: number | null;
  success: number;
  latency_ms: number | null;
  outcome: string | null;
  error_msg: string | null;
  created_at: string;
  verified_cif_id?: string | null;
  verified_customer_name?: string | null;
  transport?: string;
}

export interface AuditEvent {
  id: number;
  call_id: string;
  event_type: string;
  severity: "info" | "warning" | "error";
  message: string | null;
  metadata?: Record<string, unknown>;
  created_at: string;
}
```

---

## 5. Human Escalations, Unresolved Queue & High-Friction Analytics

For the full specification of `GET /api/audit/escalations`, `PATCH /api/audit/escalations/{escalation_id}`, `GET /api/audit/analytics`, enriched `escalations[]` inside `GET /api/audit/calls/{call_id}`, TypeScript interfaces, and Next.js UI layouts, see [`escalation_audit_frontend.md`](file:///Users/vishalkumar/voice-agent/escalation_audit_frontend.md).
