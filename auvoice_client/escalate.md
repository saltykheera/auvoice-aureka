# Frontend Implementation Guide — Human Escalation, Unresolved Queries & High-Friction Analytics

> **Backend Base URL:** `https://13.201.186.110.sslip.io` (Local dev: `http://localhost:8000`)  
> **Auth Header (if `AUDIT_API_KEY` set):** `X-Audit-Key: <AUDIT_API_KEY>` or `Authorization: Bearer <AUDIT_API_KEY>`  
> **Companion Telemetry Doc:** [`telementry.md`](file:///Users/vishalkumar/voice-agent/telementry.md)

This guide covers all backend APIs, data schemas, and UI views needed on the Next.js frontend to display:
1. **Unresolved Queries Queue** (calls escalated to human departments instead of live-transferred)
2. **Call Detail Timeline Escalation Markers** (exactly *when* and *at what turn* the call escalated, plus confirmations and tool calls)
3. **High-Friction Journeys & Reporting Analytics** (friction scores, tool failure hotspots, unresolved needs by department/reason)

---

## 1. How Backend Human Escalation Works

When the voice agent detects an unsupported request, sensitive/blocked workflow, complex case, low confidence/missing KB info, or customer frustration, it calls `escalate_to_human(...)` instead of forwarding live audio:
- Inserts a persistent row in SQLite `escalations` with `resolution_status = "UNRESOLVED"`.
- Captures exact **`escalated_at`** (UTC ISO-8601), **`turn_index`** (which turn in the call triggered it), **`department`**, **`reason_category`**, **`urgency`**, **`recognized_intent`**, **`unresolved_query`**, **`context_summary`**, and **`caller_confirmed`**.
- Marks the parent row in `calls` (`escalated = 1`, `escalated_at`, `escalation_department`, `latest_escalation_id`, `outcome = "ESCALATED_UNRESOLVED"`).
- Writes an `audit_events` entry (`event_type = "human_escalation"`).
- Separately logs confirmations (`event_type = "confirmation"`, `calls.confirmation_count`), `primary_intent`, per-turn `recognized_intent`, tool outcomes, errors, and computed `friction_score`.

---

## 2. New & Updated REST APIs

### 2.1 `GET /api/audit/escalations` — Unresolved Queries Queue
Lists escalation records sorted by status (`UNRESOLVED` → `IN_PROGRESS` → `RESOLVED`), then urgency (`CRITICAL` → `HIGH` → `NORMAL` → `LOW`), then newest `escalated_at`.

**Query Parameters:**
- `status` *(optional)*: `UNRESOLVED` | `IN_PROGRESS` | `RESOLVED` (omit for all)
- `department` *(optional)*: `CUSTOMER_SUPPORT` | `CARDS_TEAM` | `LOANS_CREDIT` | `ACCOUNTS_KYC` | `PAYMENTS_DISPUTES` | `WEALTH_INSURANCE` | `GRIEVANCE_REDRESSAL`
- `reason_category` *(optional)*: `UNSUPPORTED_REQUEST` | `SENSITIVE_ACTION` | `COMPLEX_CASE` | `LOW_CONFIDENCE` | `CUSTOMER_FRUSTRATION`
- `urgency` *(optional)*: `LOW` | `NORMAL` | `HIGH` | `CRITICAL`
- `hours` *(optional integer, `1–720`)*
- `limit` *(default `50`, `1–200`)*, `offset` *(default `0`)*

**Example Response:**
```json
{
  "success": true,
  "data": {
    "escalations": [
      {
        "escalation_id": "esc_a91f4c2b8e10",
        "call_id": "call_0d0f017cab85",
        "turn_index": 3,
        "escalated_at": "2026-12-18T12:15:30.112233+00:00",
        "department": "CARDS_TEAM",
        "reason_category": "LOW_CONFIDENCE",
        "urgency": "NORMAL",
        "recognized_intent": "credit_card_features",
        "unresolved_query": "Zenith+ Credit Card features, rewards & lounge access details",
        "context_summary": "Caller asked in Hindi for Zenith+ Credit Card features. Annual fee (4,999 INR) was confirmed via rates DB, but credit_card_kb had no Zenith+ entry. Needs Cards Team callback with full benefit sheet.",
        "caller_confirmed": true,
        "verified_cif_id": "CIF100001",
        "verified_customer_name": "Anjali Sharma",
        "resolution_status": "UNRESOLVED",
        "resolution_notes": null,
        "resolved_at": null,
        "resolved_by": null,
        "call_status": "ended",
        "transport": "webrtc",
        "call_started_at": "2026-12-18T12:14:55.000000+00:00",
        "call_ended_at": "2026-12-18T12:16:02.000000+00:00",
        "call_duration_s": 67.0,
        "turn_count": 4,
        "tool_call_count": 3,
        "error_count": 0,
        "barge_in_count": 1,
        "friction_score": 43.0,
        "end_reason": "human_transfer_agreed"
      }
    ],
    "total": 1,
    "limit": 50,
    "offset": 0,
    "counts_by_status": {
      "UNRESOLVED": 1,
      "IN_PROGRESS": 0,
      "RESOLVED": 0
    }
  }
}
```

---

### 2.2 `PATCH /api/audit/escalations/{escalation_id}` — Resolve / Assign Unresolved Query
Allows human operators in the frontend dashboard to move an escalation to `IN_PROGRESS` or `RESOLVED`.

**Request Body:**
```json
{
  "resolution_status": "RESOLVED",
  "resolution_notes": "Sent Zenith+ benefit PDF and called back customer",
  "resolved_by": "ops_riya"
}
```

**Response (`200 OK`):**
```json
{
  "success": true,
  "data": {
    "escalation_id": "esc_a91f4c2b8e10",
    "resolution_status": "RESOLVED",
    "resolution_notes": "Sent Zenith+ benefit PDF and called back customer",
    "resolved_by": "ops_riya",
    "resolved_at": "2026-12-18T12:40:10.000000+00:00"
  }
}
```
*(Also logs an `escalation_status_updated` event in `audit_events` for the call.)*

---

### 2.3 `GET /api/audit/analytics` — Unresolved Needs & High-Friction Journeys
Returns aggregate reporting data for dashboards and friction tables.

**Query Parameters:**
- `hours` *(optional integer, `1–720`)*
- `limit` *(default `20`, `1–100`)* — max rows in `high_friction_journeys` and `top_unresolved_queries`

**Example Response:**
```json
{
  "success": true,
  "data": {
    "overview": {
      "total_calls": 22,
      "resolved_by_agent_calls": 18,
      "escalated_calls": 4,
      "escalation_rate_pct": 18.18,
      "unresolved_count": 3,
      "in_progress_count": 1,
      "resolved_escalation_count": 0,
      "avg_friction_score": 19.4
    },
    "unresolved_needs": {
      "by_department": [
        { "department": "CARDS_TEAM", "total": 2, "unresolved": 2, "in_progress": 0, "resolved": 0 },
        { "department": "PAYMENTS_DISPUTES", "total": 1, "unresolved": 1, "in_progress": 0, "resolved": 0 }
      ],
      "by_reason": [
        { "reason_category": "LOW_CONFIDENCE", "total": 2, "unresolved": 2 },
        { "reason_category": "UNSUPPORTED_REQUEST", "total": 1, "unresolved": 1 }
      ],
      "top_unresolved_queries": [
        {
          "escalation_id": "esc_a91f4c2b8e10",
          "call_id": "call_0d0f017cab85",
          "turn_index": 3,
          "escalated_at": "2026-12-18T12:15:30.112233+00:00",
          "department": "CARDS_TEAM",
          "reason_category": "LOW_CONFIDENCE",
          "urgency": "NORMAL",
          "recognized_intent": "credit_card_features",
          "unresolved_query": "Zenith+ Credit Card features, rewards & lounge access details",
          "context_summary": "...",
          "resolution_status": "UNRESOLVED",
          "verified_cif_id": "CIF100001",
          "verified_customer_name": "Anjali Sharma"
        }
      ]
    },
    "high_friction_journeys": [
      {
        "call_id": "call_0d0f017cab85",
        "status": "ended",
        "transport": "webrtc",
        "started_at": "2026-12-18T12:14:55+00:00",
        "ended_at": "2026-12-18T12:16:02+00:00",
        "duration_s": 67.0,
        "verified_cif_id": "CIF100001",
        "verified_customer_name": "Anjali Sharma",
        "primary_intent": "credit_card_features",
        "turn_count": 4,
        "tool_call_count": 3,
        "barge_in_count": 1,
        "error_count": 0,
        "confirmation_count": 1,
        "escalated": true,
        "escalation_department": "CARDS_TEAM",
        "escalation_reason": "LOW_CONFIDENCE",
        "escalated_at": "2026-12-18T12:15:30.112233+00:00",
        "latest_escalation_id": "esc_a91f4c2b8e10",
        "unresolved_query": "Zenith+ Credit Card features, rewards & lounge access details",
        "failed_tool_count": 1,
        "slow_turn_count": 0,
        "end_reason": "human_transfer_agreed",
        "outcome": "ESCALATED_UNRESOLVED",
        "friction_score": 58,
        "friction_reasons": ["escalated (CARDS_TEAM)", "1 failed tool call"]
      }
    ],
    "tool_friction": [
      {
        "tool_name": "get_credit_card_details",
        "calls": 8,
        "failed_calls": 2,
        "avg_latency_ms": 9.4,
        "sample_error": "credit card knowledge base entry not found",
        "failure_rate_pct": 25.0
      }
    ],
    "outcomes": {
      "RESOLVED_BY_AGENT": 18,
      "ESCALATED_UNRESOLVED": 4
    }
  }
}
```

**Friction Score Formula (server-computed):**
- `+40` if call escalated
- `+15` per runtime error (`error_count`)
- `+15` per failed tool call
- `+8` per slow turn (`turn_e2e_ms >= 1500 ms`)
- `+3` per barge-in (`barge_in_count`)
- `+2` per turn beyond 12 turns
- `+20` if ended abnormally (`idle_hangup`, `error`, `stt_unusable`)

---

### 2.4 Existing Endpoints — Enriched Fields
- **`GET /api/audit/summary`**: Now includes `"escalations": { "total", "unresolved", "in_progress", "resolved", "escalation_rate_pct", "high_friction_calls" }` and `calls.escalated`.
- **`GET /api/audit/calls`**: Supports new query params `?escalated=true|false` and `?outcome=ESCALATED_UNRESOLVED|RESOLVED_BY_AGENT|ABANDONED_IDLE|FAILED_ERROR|ACTIVE`. Call rows now include `escalated`, `escalation_count`, `latest_escalation_id`, `escalated_at`, `escalation_department`, `primary_intent`, `confirmation_count`, `friction_score`, `outcome`.
- **`GET /api/audit/calls/{call_id}`**: Now includes `"escalations": [...]` alongside `call`, `turns`, `tool_calls`, and `events` (and each turn includes `recognized_intent`; `events` includes `human_escalation`, `confirmation`, `escalation_status_updated`).

---

## 3. TypeScript Interfaces

```ts
export type EscalationStatus = "UNRESOLVED" | "IN_PROGRESS" | "RESOLVED";
export type EscalationUrgency = "LOW" | "NORMAL" | "HIGH" | "CRITICAL";
export type EscalationReason =
  | "UNSUPPORTED_REQUEST"
  | "SENSITIVE_ACTION"
  | "COMPLEX_CASE"
  | "LOW_CONFIDENCE"
  | "CUSTOMER_FRUSTRATION";

export interface EscalationRecord {
  escalation_id: string;
  call_id: string;
  turn_index: number | null;
  escalated_at: string;
  department: string;
  reason_category: EscalationReason;
  urgency: EscalationUrgency;
  recognized_intent: string | null;
  unresolved_query: string;
  context_summary: string;
  caller_confirmed: boolean;
  verified_cif_id: string | null;
  verified_customer_name: string | null;
  resolution_status: EscalationStatus;
  resolution_notes: string | null;
  resolved_at: string | null;
  resolved_by: string | null;
  call_status?: string;
  transport?: string;
  call_started_at?: string;
  call_ended_at?: string | null;
  call_duration_s?: number | null;
  turn_count?: number;
  tool_call_count?: number;
  error_count?: number;
  barge_in_count?: number;
  friction_score?: number;
  end_reason?: string | null;
}

export interface FrictionJourney {
  call_id: string;
  status: string;
  transport: string;
  started_at: string;
  ended_at: string | null;
  duration_s: number | null;
  verified_cif_id: string | null;
  verified_customer_name: string | null;
  primary_intent: string | null;
  turn_count: number;
  tool_call_count: number;
  barge_in_count: number;
  error_count: number;
  confirmation_count: number;
  escalated: boolean;
  escalation_department: string | null;
  escalation_reason: string | null;
  escalated_at: string | null;
  latest_escalation_id: string | null;
  unresolved_query: string | null;
  failed_tool_count: number;
  slow_turn_count: number;
  end_reason: string | null;
  outcome: string;
  friction_score: number;
  friction_reasons: string[];
}
```

---

## 4. Recommended Next.js UI Views

1. **Unresolved Queries Queue (`/escalations` or Dashboard Tab)**
   - **KPI / Filter Tabs** using `counts_by_status`: `Unresolved (badge)`, `In Progress`, `Resolved`, plus Department & Urgency dropdown filters.
   - **Table Columns:**
     - **Status & Urgency Badge** (`UNRESOLVED` amber/red pill, `CRITICAL`/`HIGH` flag)
     - **Unresolved Query** (`unresolved_query`) + `recognized_intent` tag
     - **Department & Reason** (`CARDS_TEAM` · `LOW_CONFIDENCE`)
     - **When & Where Escalated:** formatted `escalated_at` timestamp + `Turn #<turn_index>` chip + clickable `call_id` link opening the Call Detail drawer
     - **Caller:** `verified_customer_name` / `verified_cif_id` (or `"Unverified"`)
     - **Context Summary:** expandable `context_summary` for the human agent
     - **Actions:** `"Start Review"` (`IN_PROGRESS`) and `"Mark Resolved"` (`RESOLVED` modal prompting optional `resolution_notes` + `resolved_by`) calling `PATCH /api/audit/escalations/{escalation_id}`.

2. **Call Detail Timeline Marker (`/calls/[call_id]`)**
   - Header badge if `call.escalated === 1`: `"Escalated at Turn <turn_index> • <escalated_at> → <escalation_department>"` + `outcome` pill (`ESCALATED_UNRESOLVED`, `RESOLVED_BY_AGENT`, etc.) + `friction_score` badge.
   - Render `escalations[]` and `events` (`human_escalation`, `confirmation`) **inline inside the chronological call timeline** right after the matching `turn_index` / timestamp alongside `tool_calls` (showing exact `escalated_at`, `unresolved_query`, `context_summary`, and confirmation status).

3. **High-Friction & Unresolved Needs Analytics (`/analytics`)**
   - Top cards from `analytics.overview`: `Escalation Rate %`, `Unresolved Queries`, `Avg Friction Score`, `Agent-Resolved Calls`.
   - **Bar / Breakdown Charts:** `unresolved_needs.by_department` and `unresolved_needs.by_reason`.
   - **High-Friction Journeys Table (`high_friction_journeys`):** Show `friction_score` pill, `friction_reasons[]` chips (e.g. `escalated (CARDS_TEAM)`, `2 failed tool calls`, `6 barge-ins`), `unresolved_query`, and link to call detail.
   - **Tool Friction Hotspots (`tool_friction`):** Surface tools with high `failure_rate_pct` or `avg_latency_ms` plus `sample_error` (e.g. missing KB entries so ops/engineering know which KB gaps to backfill).
