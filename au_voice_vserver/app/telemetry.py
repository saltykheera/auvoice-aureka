"""Asynchronous SQLite telemetry & audit store and Pipecat frame observer."""

from __future__ import annotations

import asyncio
import json
import math
import re
import sqlite3
import time
import uuid
from dataclasses import dataclass, field
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from loguru import logger
from pipecat.frames.frames import (
    BotStartedSpeakingFrame,
    ErrorFrame,
    FunctionCallInProgressFrame,
    FunctionCallResultFrame,
    InterruptionFrame,
    MetricsFrame,
    ProposedUserStoppedSpeakingFrame,
    UserStoppedSpeakingFrame,
)
from pipecat.metrics.metrics import (
    LLMUsageMetricsData,
    STTUsageMetricsData,
    TTFAMetricsData,
    TTFBMetricsData,
    TTSUsageMetricsData,
)
from pipecat.observers.base_observer import BaseObserver, FramePushed

_SENSITIVE_ARG_KEYS = frozenset({"token", "password", "pin", "cvv", "otp", "secret"})

_SCHEMA_SQL = """
PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA foreign_keys=ON;

CREATE TABLE IF NOT EXISTS calls (
    call_id TEXT PRIMARY KEY,
    status TEXT NOT NULL,
    transport TEXT NOT NULL,
    started_at TEXT NOT NULL,
    ended_at TEXT,
    duration_s REAL,
    requested_language TEXT,
    requested_voice TEXT,
    stt_model TEXT,
    llm_model TEXT,
    tts_model TEXT,
    verified_cif_id TEXT,
    verified_customer_name TEXT,
    barge_in_count INTEGER NOT NULL DEFAULT 0,
    turn_count INTEGER NOT NULL DEFAULT 0,
    tool_call_count INTEGER NOT NULL DEFAULT 0,
    error_count INTEGER NOT NULL DEFAULT 0,
    end_reason TEXT,
    escalated INTEGER NOT NULL DEFAULT 0,
    escalation_count INTEGER NOT NULL DEFAULT 0,
    latest_escalation_id TEXT,
    escalated_at TEXT,
    escalation_department TEXT,
    primary_intent TEXT,
    confirmation_count INTEGER NOT NULL DEFAULT 0,
    friction_score REAL NOT NULL DEFAULT 0,
    outcome TEXT NOT NULL DEFAULT 'ACTIVE'
);

CREATE TABLE IF NOT EXISTS turns (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    call_id TEXT NOT NULL REFERENCES calls(call_id) ON DELETE CASCADE,
    turn_index INTEGER NOT NULL,
    started_at TEXT NOT NULL,
    user_text TEXT,
    bot_text TEXT,
    stt_language TEXT,
    tts_mode TEXT,
    tts_voice TEXT,
    interrupted INTEGER NOT NULL DEFAULT 0,
    llm_ttfb_ms REAL,
    tts_ttfb_ms REAL,
    tts_ttfa_ms REAL,
    turn_e2e_ms REAL,
    stt_audio_s REAL,
    tts_chars INTEGER,
    prompt_tokens INTEGER,
    completion_tokens INTEGER,
    cache_read_tokens INTEGER,
    reasoning_tokens INTEGER,
    recognized_intent TEXT
);

CREATE TABLE IF NOT EXISTS tool_calls (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    call_id TEXT NOT NULL REFERENCES calls(call_id) ON DELETE CASCADE,
    tool_name TEXT NOT NULL,
    arguments_json TEXT,
    status_code INTEGER,
    success INTEGER NOT NULL,
    latency_ms REAL,
    outcome TEXT,
    error_msg TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    call_id TEXT NOT NULL REFERENCES calls(call_id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    severity TEXT NOT NULL DEFAULT 'info',
    message TEXT,
    metadata_json TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS escalations (
    escalation_id TEXT PRIMARY KEY,
    call_id TEXT NOT NULL REFERENCES calls(call_id) ON DELETE CASCADE,
    turn_index INTEGER,
    escalated_at TEXT NOT NULL,
    department TEXT NOT NULL,
    reason_category TEXT NOT NULL,
    urgency TEXT NOT NULL DEFAULT 'NORMAL',
    recognized_intent TEXT,
    unresolved_query TEXT NOT NULL,
    context_summary TEXT NOT NULL,
    caller_confirmed INTEGER NOT NULL DEFAULT 0,
    verified_cif_id TEXT,
    verified_customer_name TEXT,
    resolution_status TEXT NOT NULL DEFAULT 'UNRESOLVED',
    resolution_notes TEXT,
    resolved_at TEXT,
    resolved_by TEXT,
    source TEXT NOT NULL DEFAULT 'tool'
);

CREATE INDEX IF NOT EXISTS idx_calls_started_at ON calls(started_at DESC);
CREATE INDEX IF NOT EXISTS idx_calls_status ON calls(status);
CREATE INDEX IF NOT EXISTS idx_turns_call_id ON turns(call_id, turn_index);
CREATE INDEX IF NOT EXISTS idx_tool_calls_call_id ON tool_calls(call_id, id);
CREATE INDEX IF NOT EXISTS idx_tool_calls_created_at ON tool_calls(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_call_id ON audit_events(call_id, id);
CREATE INDEX IF NOT EXISTS idx_escalations_status ON escalations(resolution_status, escalated_at DESC);
CREATE INDEX IF NOT EXISTS idx_escalations_call_id ON escalations(call_id, escalated_at DESC);
CREATE INDEX IF NOT EXISTS idx_escalations_dept ON escalations(department, escalated_at DESC);
"""

ESCALATION_STATUSES = frozenset({"UNRESOLVED", "IN_PROGRESS", "RESOLVED"})

_CALLS_MIGRATION_COLUMNS: tuple[tuple[str, str], ...] = (
    ("escalated", "INTEGER NOT NULL DEFAULT 0"),
    ("escalation_count", "INTEGER NOT NULL DEFAULT 0"),
    ("latest_escalation_id", "TEXT"),
    ("escalated_at", "TEXT"),
    ("escalation_department", "TEXT"),
    ("primary_intent", "TEXT"),
    ("confirmation_count", "INTEGER NOT NULL DEFAULT 0"),
    ("friction_score", "REAL NOT NULL DEFAULT 0"),
    ("outcome", "TEXT NOT NULL DEFAULT 'ACTIVE'"),
)

_TURNS_MIGRATION_COLUMNS: tuple[tuple[str, str], ...] = (
    ("recognized_intent", "TEXT"),
)

_ESCALATIONS_MIGRATION_COLUMNS: tuple[tuple[str, str], ...] = (
    ("source", "TEXT NOT NULL DEFAULT 'tool'"),
)

_HANDOFF_ACTION_RE = re.compile(
    r"(?:"
    r"\b(?:connect|transfer|forward|escalat\w*|hand\s*over|hand\s*off|route|arrange)\b"
    r"|summarize\b.*\bteam\b"
    r"|कनेक्ट|ट्रांसफर|फॉरवर्ड|एस्केलेट|कॉल\s*लगा|बात\s*(?:करवा|करा)|summarize\s*कर"
    r")",
    re.IGNORECASE,
)
_HANDOFF_TARGET_RE = re.compile(
    r"(?:"
    r"\b(?:human\s*(?:team|agent|support|expert|representative)|right\s*(?:human\s*)?team|"
    r"(?:credit\s*card|cards?|business\s*loan|loans?|kyc|accounts?|disputes?|payments?|"
    r"grievance|wealth|insurance|support)\s*team|"
    r"specialist|expert|representative|advisor|relationship\s*manager|senior\s*agent)\b"
    r"|क्रेडिट\s*कार्ड\s*टीम|कार्ड\s*टीम|लोन\s*टीम|ह्यूमन\s*टीम|एक्सपर्ट|स्पेशलिस्ट|टीम\s*(?:से|के\s*लिए)"
    r")",
    re.IGNORECASE,
)
_CALLER_CONFIRMED_RE = re.compile(
    r"\b(?:yes|yeah|yep|sure|please\s+do|go\s+ahead|connect\s+me|ok(?:ay)?|haan|hanji|ji\s+haan|kar\s+do|kara\s+dijiye)\b|हाँ|जी\s*हाँ|करा\s*दीजिए|कर\s*दीजिए",
    re.IGNORECASE,
)


def detect_handoff_escalation(
    bot_text: str, user_text: str | None = None
) -> tuple[str, str] | None:
    """Detect when the assistant offered or committed to connecting a human team."""
    text = (bot_text or "").strip()
    if not text:
        return None
    if not (_HANDOFF_ACTION_RE.search(text) and _HANDOFF_TARGET_RE.search(text)):
        return None

    combined = f"{text} {user_text or ''}".lower()
    if any(k in combined for k in ("grievance", "complaint", "frustrat", "शिकायत", "नाराज़")):
        department = "GRIEVANCE_REDRESSAL"
    elif any(k in combined for k in ("credit card", "debit card", "cards team", "card team", "क्रेडिट कार्ड", "डेबिट कार्ड")):
        department = "CARDS_TEAM"
    elif any(k in combined for k in ("loan", "emi", "working capital", "collateral", "लोन", "ईएमआई")):
        department = "LOANS_CREDIT"
    elif any(k in combined for k in ("dispute", "fraud", "unauthorized", "upi", "neft", "imps", "rtgs", "money transfer", "ट्रांसफर")):
        department = "PAYMENTS_DISPUTES"
    elif any(k in combined for k in ("kyc", "mobile number", "dormant", "frozen", "account closure", "केवाईसी", "मोबाइल")):
        department = "ACCOUNTS_KYC"
    elif any(k in combined for k in ("mutual fund", "insurance", "policy", "claim", "3-in-1", "three in one", "म्यूचुअल फंड", "इंश्योरेंस")):
        department = "WEALTH_INSURANCE"
    else:
        department = "CUSTOMER_SUPPORT"

    if any(k in combined for k in ("not available", "don't have", "cannot confirm", "नहीं मिल", "नहीं है", "missing", "unclear")):
        reason_category = "LOW_CONFIDENCE"
    elif any(k in combined for k in ("cannot transfer", "not support", "unsupported", "update mobile")):
        reason_category = "UNSUPPORTED_REQUEST"
    elif any(k in combined for k in ("fraud", "blocked", "dispute", "unauthorized")):
        reason_category = "SENSITIVE_ACTION"
    elif any(k in combined for k in ("grievance", "complaint", "frustrat", "sorry", "apolog")):
        reason_category = "CUSTOMER_FRUSTRATION"
    else:
        reason_category = "COMPLEX_CASE"

    return department, reason_category

_TOOL_INTENT_MAP: dict[str, str] = {
    "verify_customer": "caller_verification",
    "get_accounts": "account_balance_inquiry",
    "get_account_transactions": "account_transactions_inquiry",
    "get_transactions": "transactions_inquiry",
    "get_cards": "customer_cards_inquiry",
    "get_fd": "fixed_deposit_inquiry",
    "get_loans": "customer_loans_inquiry",
    "update_debit_card_controls": "debit_card_controls_update",
    "block_debit_card": "debit_card_block",
    "unblock_debit_card": "debit_card_unblock",
    "block_credit_card": "credit_card_block",
    "unblock_credit_card": "credit_card_unblock",
    "get_rates_meta": "rates_metadata",
    "search_rates": "product_rate_search",
    "get_savings_variants": "savings_account_rules",
    "get_savings_interest": "savings_interest_rate",
    "get_fd_rates": "fd_interest_rates",
    "get_fcnr_rates": "fcnr_rates",
    "get_loan_rates": "loan_interest_rates",
    "get_locker_rent": "locker_charges",
    "get_credit_card_rates": "credit_card_rates",
    "get_credit_card_details": "credit_card_features",
    "search_credit_card_kb": "credit_card_kb_search",
    "get_debit_card_rates": "debit_card_rates",
    "get_transfer_charges": "transfer_charges",
    "get_service_charges": "service_charges",
    "kb_filter_products": "casa_td_discovery",
    "kb_get_product": "casa_td_details",
    "kb_search": "casa_td_search",
    "kb_compare_products": "casa_td_comparison",
    "kb_category_overview": "casa_td_overview",
    "kb_data_notices": "product_notices",
    "get_loan_product": "loan_product_details",
    "filter_loan_products": "loan_product_discovery",
    "search_loan_kb": "loan_kb_search",
    "get_wealth_or_insurance_product": "wealth_insurance_details",
    "search_wealth_and_insurance_kb": "wealth_insurance_search",
    "end_call": "call_completion",
    "escalate_to_human": "human_escalation",
}


def utc_now_iso() -> str:
    """Return current UTC ISO-8601 timestamp."""
    return datetime.now(timezone.utc).isoformat()


def sanitize_arguments(args: dict[str, Any] | None) -> dict[str, Any]:
    """Redact sensitive secrets and mask mobile numbers for safe audit storage."""
    if not args:
        return {}
    clean: dict[str, Any] = {}
    for key, value in args.items():
        lowered = key.lower()
        if lowered in _SENSITIVE_ARG_KEYS:
            clean[key] = "***REDACTED***"
        elif lowered == "mobile_no" and isinstance(value, str):
            digits = "".join(ch for ch in value if ch.isdigit())
            clean[key] = f"******{digits[-4:]}" if len(digits) >= 4 else "****"
        else:
            clean[key] = value
    return clean


def _percentile(sorted_vals: list[float], pct: float) -> float | None:
    if not sorted_vals:
        return None
    if len(sorted_vals) == 1:
        return round(sorted_vals[0], 2)
    idx = (len(sorted_vals) - 1) * pct
    low = math.floor(idx)
    high = math.ceil(idx)
    if low == high:
        return round(sorted_vals[low], 2)
    frac = idx - low
    return round(sorted_vals[low] * (1 - frac) + sorted_vals[high] * frac, 2)


class TelemetryStore:
    """Non-blocking SQLite WAL telemetry & audit store."""

    def __init__(self, db_path: str | Path) -> None:
        self.db_path = Path(db_path)
        self.db_path.parent.mkdir(parents=True, exist_ok=True)
        self._init_schema()
        self._queue: asyncio.Queue[tuple[str, tuple[Any, ...]] | None] | None = None
        self._worker_task: asyncio.Task[None] | None = None

    def _connect(self) -> sqlite3.Connection:
        conn = sqlite3.connect(self.db_path, timeout=10.0, check_same_thread=False)
        conn.row_factory = sqlite3.Row
        conn.execute("PRAGMA foreign_keys=ON;")
        return conn

    def _ensure_columns(
        self,
        conn: sqlite3.Connection,
        table: str,
        columns: tuple[tuple[str, str], ...],
    ) -> None:
        existing = {
            row["name"] for row in conn.execute(f"PRAGMA table_info({table})").fetchall()
        }
        for col_name, col_def in columns:
            if col_name not in existing:
                conn.execute(f"ALTER TABLE {table} ADD COLUMN {col_name} {col_def}")

    def _init_schema(self) -> None:
        with self._connect() as conn:
            conn.executescript(_SCHEMA_SQL)
            self._ensure_columns(conn, "calls", _CALLS_MIGRATION_COLUMNS)
            self._ensure_columns(conn, "turns", _TURNS_MIGRATION_COLUMNS)
            self._ensure_columns(conn, "escalations", _ESCALATIONS_MIGRATION_COLUMNS)
            conn.execute(
                "CREATE INDEX IF NOT EXISTS idx_calls_escalated ON calls(escalated, started_at DESC)"
            )
            # Backfill outcome for legacy ended rows that predate the outcome column.
            conn.execute(
                """
                UPDATE calls
                SET outcome = CASE
                    WHEN escalated = 1 THEN 'ESCALATED_UNRESOLVED'
                    WHEN end_reason = 'idle_hangup' THEN 'ABANDONED_IDLE'
                    WHEN end_reason IN ('error', 'stt_unusable') THEN 'FAILED_ERROR'
                    ELSE 'RESOLVED_BY_AGENT'
                END
                WHERE status = 'ended' AND outcome = 'ACTIVE'
                """
            )
            # Mark orphaned active calls from an unclean server restart as ended.
            conn.execute(
                "UPDATE calls SET status = 'ended', end_reason = COALESCE(end_reason, 'server_restart'), "
                "outcome = CASE WHEN escalated = 1 THEN 'ESCALATED_UNRESOLVED' ELSE 'RESOLVED_BY_AGENT' END, "
                "ended_at = COALESCE(ended_at, ?) WHERE status = 'active'",
                (utc_now_iso(),),
            )

    async def start(self) -> None:
        """Start the background SQLite writer task."""
        if self._worker_task is not None and not self._worker_task.done():
            return
        self._queue = asyncio.Queue()
        self._worker_task = asyncio.create_task(self._writer_loop(), name="telemetry-writer")

    async def flush(self) -> None:
        """Wait until all queued writes have been committed to SQLite."""
        if self._queue is not None:
            await self._queue.join()

    async def close(self) -> None:
        """Flush pending writes and stop the background writer task."""
        if self._queue is not None and self._worker_task is not None:
            await self._queue.join()
            await self._queue.put(None)
            await self._worker_task
        self._queue = None
        self._worker_task = None

    async def _writer_loop(self) -> None:
        assert self._queue is not None
        conn = self._connect()
        try:
            while True:
                item = await self._queue.get()
                if item is None:
                    self._queue.task_done()
                    break
                batch: list[tuple[str, tuple[Any, ...]]] = [item]
                stop_after = False
                while not self._queue.empty() and len(batch) < 64:
                    nxt = self._queue.get_nowait()
                    if nxt is None:
                        stop_after = True
                        break
                    batch.append(nxt)
                try:
                    with conn:
                        for sql, params in batch:
                            conn.execute(sql, params)
                except Exception as exc:
                    logger.error(f"Telemetry SQLite write failed: {exc}")
                finally:
                    for _ in batch:
                        self._queue.task_done()
                    if stop_after:
                        self._queue.task_done()
                        break
        finally:
            conn.close()

    def _enqueue(self, sql: str, params: tuple[Any, ...]) -> None:
        if self._queue is not None and self._worker_task is not None and not self._worker_task.done():
            self._queue.put_nowait((sql, params))
        else:
            with self._connect() as conn:
                conn.execute(sql, params)

    def record_call_started(
        self,
        *,
        call_id: str,
        transport: str,
        requested_language: str | None,
        requested_voice: str | None,
        stt_model: str,
        llm_model: str,
        tts_model: str,
    ) -> None:
        now = utc_now_iso()
        self._enqueue(
            """
            INSERT INTO calls (
                call_id, status, outcome, transport, started_at,
                requested_language, requested_voice, stt_model, llm_model, tts_model
            ) VALUES (?, 'active', 'ACTIVE', ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                call_id,
                transport,
                now,
                requested_language,
                requested_voice,
                stt_model,
                llm_model,
                tts_model,
            ),
        )
        self.record_event(
            call_id=call_id,
            event_type="call_started",
            message=f"Call connected via {transport}",
            metadata={"transport": transport, "language": requested_language},
        )

    def record_call_ended(
        self,
        *,
        call_id: str,
        duration_s: float,
        end_reason: str,
        barge_in_count: int,
    ) -> None:
        now = utc_now_iso()
        if end_reason == "idle_hangup":
            fallback_outcome = "ABANDONED_IDLE"
        elif end_reason in ("error", "stt_unusable"):
            fallback_outcome = "FAILED_ERROR"
        else:
            fallback_outcome = "RESOLVED_BY_AGENT"

        self._enqueue(
            """
            UPDATE calls
            SET status = 'ended',
                ended_at = ?,
                duration_s = ?,
                end_reason = ?,
                barge_in_count = ?,
                outcome = CASE
                    WHEN escalated = 1 THEN 'ESCALATED_UNRESOLVED'
                    ELSE ?
                END,
                friction_score = (
                    (CASE WHEN escalated = 1 THEN 40 ELSE 0 END)
                    + (error_count * 15)
                    + ((SELECT COUNT(*) FROM tool_calls tc WHERE tc.call_id = calls.call_id AND tc.success = 0) * 15)
                    + (? * 3)
                    + ((SELECT COUNT(*) FROM turns t WHERE t.call_id = calls.call_id AND t.turn_e2e_ms >= 1500) * 8)
                    + (CASE WHEN turn_count > 12 THEN (turn_count - 12) * 2 ELSE 0 END)
                    + (CASE WHEN ? IN ('idle_hangup', 'error', 'stt_unusable') THEN 20 ELSE 0 END)
                )
            WHERE call_id = ?
            """,
            (
                now,
                round(duration_s, 3),
                end_reason,
                barge_in_count,
                fallback_outcome,
                barge_in_count,
                end_reason,
                call_id,
            ),
        )
        self.record_event(
            call_id=call_id,
            event_type="call_ended",
            message=f"Call ended ({end_reason})",
            metadata={"duration_s": round(duration_s, 3), "end_reason": end_reason},
        )

    def record_verified_customer(
        self, *, call_id: str, cif_id: str, customer_name: str | None
    ) -> None:
        self._enqueue(
            "UPDATE calls SET verified_cif_id = ?, verified_customer_name = ? WHERE call_id = ?",
            (cif_id, customer_name, call_id),
        )
        self.record_event(
            call_id=call_id,
            event_type="customer_verified",
            message=f"Verified customer {cif_id}",
            metadata={"cif_id": cif_id, "customer_name": customer_name},
        )

    def record_turn(self, turn: dict[str, Any]) -> None:
        self._enqueue(
            """
            INSERT INTO turns (
                call_id, turn_index, started_at, user_text, bot_text,
                stt_language, tts_mode, tts_voice, interrupted,
                llm_ttfb_ms, tts_ttfb_ms, tts_ttfa_ms, turn_e2e_ms,
                stt_audio_s, tts_chars, prompt_tokens, completion_tokens,
                cache_read_tokens, reasoning_tokens, recognized_intent
            ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                turn["call_id"],
                turn["turn_index"],
                turn["started_at"],
                turn.get("user_text"),
                turn.get("bot_text"),
                turn.get("stt_language"),
                turn.get("tts_mode"),
                turn.get("tts_voice"),
                1 if turn.get("interrupted") else 0,
                turn.get("llm_ttfb_ms"),
                turn.get("tts_ttfb_ms"),
                turn.get("tts_ttfa_ms"),
                turn.get("turn_e2e_ms"),
                turn.get("stt_audio_s"),
                turn.get("tts_chars"),
                turn.get("prompt_tokens"),
                turn.get("completion_tokens"),
                turn.get("cache_read_tokens"),
                turn.get("reasoning_tokens"),
                turn.get("recognized_intent"),
            ),
        )
        self._enqueue(
            "UPDATE calls SET turn_count = turn_count + 1 WHERE call_id = ?",
            (turn["call_id"],),
        )

    def record_call_intent(self, *, call_id: str, intent: str) -> None:
        """Persist the latest recognized intent on the call (and first non-auth primary intent)."""
        if not intent:
            return
        self._enqueue(
            """
            UPDATE calls
            SET primary_intent = CASE
                WHEN primary_intent IS NULL OR primary_intent = 'caller_verification' THEN ?
                ELSE primary_intent
            END
            WHERE call_id = ?
            """,
            (intent, call_id),
        )

    def record_confirmation(
        self,
        *,
        call_id: str,
        action: str,
        confirmed: bool,
        turn_index: int | None = None,
        metadata: dict[str, Any] | None = None,
    ) -> None:
        """Record explicit caller confirmation or confirmation-gate prompt."""
        payload = {"action": action, "confirmed": confirmed, "turn_index": turn_index}
        if metadata:
            payload.update(metadata)
        self.record_event(
            call_id=call_id,
            event_type="confirmation",
            severity="info",
            message=f"Confirmation {'granted' if confirmed else 'requested'} for {action}",
            metadata=payload,
        )
        if confirmed:
            self._enqueue(
                "UPDATE calls SET confirmation_count = confirmation_count + 1 WHERE call_id = ?",
                (call_id,),
            )

    def record_escalation(
        self,
        *,
        call_id: str,
        department: str,
        reason_category: str,
        unresolved_query: str,
        context_summary: str,
        recognized_intent: str | None = None,
        urgency: str = "NORMAL",
        caller_confirmed: bool = False,
        turn_index: int | None = None,
        verified_cif_id: str | None = None,
        verified_customer_name: str | None = None,
        source: str = "tool",
    ) -> dict[str, Any]:
        """Persist a human-escalation / unresolved-query entry and audit event."""
        escalation_id = f"esc_{uuid.uuid4().hex[:12]}"
        escalated_at = utc_now_iso()
        self._enqueue(
            """
            INSERT INTO escalations (
                escalation_id, call_id, turn_index, escalated_at,
                department, reason_category, urgency, recognized_intent,
                unresolved_query, context_summary, caller_confirmed,
                verified_cif_id, verified_customer_name, resolution_status, source
            ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'UNRESOLVED', ?)
            """,
            (
                escalation_id,
                call_id,
                turn_index,
                escalated_at,
                department,
                reason_category,
                urgency,
                recognized_intent,
                unresolved_query,
                context_summary,
                1 if caller_confirmed else 0,
                verified_cif_id,
                verified_customer_name,
                source,
            ),
        )
        self._enqueue(
            """
            UPDATE calls
            SET escalated = 1,
                escalation_count = escalation_count + 1,
                latest_escalation_id = ?,
                escalated_at = COALESCE(escalated_at, ?),
                escalation_department = ?,
                primary_intent = COALESCE(primary_intent, ?),
                outcome = 'ESCALATED_UNRESOLVED'
            WHERE call_id = ?
            """,
            (escalation_id, escalated_at, department, recognized_intent, call_id),
        )
        severity = "warning" if urgency in ("HIGH", "CRITICAL") else "info"
        self.record_event(
            call_id=call_id,
            event_type="human_escalation",
            severity=severity,
            message=f"Escalated to {department} ({reason_category}) at turn {turn_index or '-'}",
            metadata={
                "escalation_id": escalation_id,
                "escalated_at": escalated_at,
                "turn_index": turn_index,
                "department": department,
                "reason_category": reason_category,
                "urgency": urgency,
                "recognized_intent": recognized_intent,
                "unresolved_query": unresolved_query,
                "context_summary": context_summary,
                "caller_confirmed": caller_confirmed,
                "source": source,
            },
        )
        return {
            "escalation_id": escalation_id,
            "escalated_at": escalated_at,
            "turn_index": turn_index,
            "department": department,
            "reason_category": reason_category,
            "urgency": urgency,
            "resolution_status": "UNRESOLVED",
            "source": source,
        }

    def upgrade_escalation(
        self,
        *,
        escalation_id: str,
        call_id: str,
        department: str,
        reason_category: str,
        unresolved_query: str,
        context_summary: str,
        recognized_intent: str | None = None,
        urgency: str = "NORMAL",
        caller_confirmed: bool = False,
        turn_index: int | None = None,
        verified_cif_id: str | None = None,
        verified_customer_name: str | None = None,
    ) -> dict[str, Any]:
        """Upgrade an auto-captured escalation with explicit tool summary & confirmation."""
        escalated_at = utc_now_iso()
        self._enqueue(
            """
            UPDATE escalations
            SET department = ?,
                reason_category = ?,
                urgency = ?,
                recognized_intent = COALESCE(?, recognized_intent),
                unresolved_query = ?,
                context_summary = ?,
                caller_confirmed = MAX(caller_confirmed, ?),
                verified_cif_id = COALESCE(?, verified_cif_id),
                verified_customer_name = COALESCE(?, verified_customer_name),
                source = 'tool'
            WHERE escalation_id = ?
            """,
            (
                department,
                reason_category,
                urgency,
                recognized_intent,
                unresolved_query,
                context_summary,
                1 if caller_confirmed else 0,
                verified_cif_id,
                verified_customer_name,
                escalation_id,
            ),
        )
        self.record_event(
            call_id=call_id,
            event_type="human_escalation",
            severity="warning" if urgency in ("HIGH", "CRITICAL") else "info",
            message=f"Confirmed escalation {escalation_id} for {department} at turn {turn_index or '-'}",
            metadata={
                "escalation_id": escalation_id,
                "turn_index": turn_index,
                "department": department,
                "reason_category": reason_category,
                "urgency": urgency,
                "recognized_intent": recognized_intent,
                "unresolved_query": unresolved_query,
                "context_summary": context_summary,
                "caller_confirmed": caller_confirmed,
                "source": "tool",
            },
        )
        return {
            "escalation_id": escalation_id,
            "escalated_at": escalated_at,
            "turn_index": turn_index,
            "department": department,
            "reason_category": reason_category,
            "urgency": urgency,
            "resolution_status": "UNRESOLVED",
            "source": "tool",
        }

    def update_escalation_status(
        self,
        escalation_id: str,
        *,
        resolution_status: str,
        resolution_notes: str | None = None,
        resolved_by: str | None = None,
    ) -> dict[str, Any] | None:
        """Update resolution status of an escalation record and log audit trail."""
        normalized = resolution_status.strip().upper()
        if normalized not in ESCALATION_STATUSES:
            raise ValueError(f"Unsupported resolution_status: {resolution_status}")

        with self._connect() as conn:
            existing = conn.execute(
                "SELECT * FROM escalations WHERE escalation_id = ?",
                (escalation_id,),
            ).fetchone()
            if existing is None:
                return None

            resolved_at = utc_now_iso() if normalized == "RESOLVED" else None
            conn.execute(
                """
                UPDATE escalations
                SET resolution_status = ?,
                    resolution_notes = COALESCE(?, resolution_notes),
                    resolved_by = COALESCE(?, resolved_by),
                    resolved_at = ?
                WHERE escalation_id = ?
                """,
                (normalized, resolution_notes, resolved_by, resolved_at, escalation_id),
            )
            conn.execute(
                """
                INSERT INTO audit_events (
                    call_id, event_type, severity, message, metadata_json, created_at
                ) VALUES (?, 'escalation_status_updated', 'info', ?, ?, ?)
                """,
                (
                    existing["call_id"],
                    f"Escalation {escalation_id} marked {normalized}",
                    json.dumps(
                        {
                            "escalation_id": escalation_id,
                            "previous_status": existing["resolution_status"],
                            "resolution_status": normalized,
                            "resolution_notes": resolution_notes,
                            "resolved_by": resolved_by,
                        },
                        ensure_ascii=False,
                    ),
                    utc_now_iso(),
                ),
            )
            updated = conn.execute(
                """
                SELECT e.*, c.transport, c.started_at AS call_started_at, c.ended_at AS call_ended_at,
                       c.duration_s AS call_duration_s, c.turn_count, c.tool_call_count,
                       c.error_count, c.barge_in_count, c.friction_score
                FROM escalations e
                LEFT JOIN calls c ON c.call_id = e.call_id
                WHERE e.escalation_id = ?
                """,
                (escalation_id,),
            ).fetchone()
            return dict(updated) if updated is not None else None

    def record_tool_call(
        self,
        *,
        call_id: str,
        tool_name: str,
        arguments: dict[str, Any] | None,
        status_code: int | None,
        success: bool,
        latency_ms: float,
        outcome: str | None = None,
        error_msg: str | None = None,
    ) -> None:
        self._enqueue(
            """
            INSERT INTO tool_calls (
                call_id, tool_name, arguments_json, status_code,
                success, latency_ms, outcome, error_msg, created_at
            ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                call_id,
                tool_name,
                json.dumps(sanitize_arguments(arguments), ensure_ascii=False),
                status_code,
                1 if success else 0,
                round(latency_ms, 2),
                outcome,
                error_msg,
                utc_now_iso(),
            ),
        )
        self._enqueue(
            "UPDATE calls SET tool_call_count = tool_call_count + 1 WHERE call_id = ?",
            (call_id,),
        )

    def record_event(
        self,
        *,
        call_id: str,
        event_type: str,
        severity: str = "info",
        message: str | None = None,
        metadata: dict[str, Any] | None = None,
    ) -> None:
        self._enqueue(
            """
            INSERT INTO audit_events (
                call_id, event_type, severity, message, metadata_json, created_at
            ) VALUES (?, ?, ?, ?, ?, ?)
            """,
            (
                call_id,
                event_type,
                severity,
                message,
                json.dumps(metadata, ensure_ascii=False) if metadata else None,
                utc_now_iso(),
            ),
        )
        if severity == "error":
            self._enqueue(
                "UPDATE calls SET error_count = error_count + 1 WHERE call_id = ?",
                (call_id,),
            )

    # --- Read Queries for Audit Dashboard APIs ---

    def query_summary(self, *, hours: int | None = None) -> dict[str, Any]:
        with self._connect() as conn:
            where = ""
            params: list[Any] = []
            if hours is not None and hours > 0:
                where = "WHERE started_at >= datetime('now', ?)"
                params.append(f"-{hours} hours")

            row = conn.execute(
                f"""
                SELECT
                    COUNT(*) AS total_calls,
                    SUM(CASE WHEN status = 'active' THEN 1 ELSE 0 END) AS active_calls,
                    SUM(CASE WHEN status = 'ended' THEN 1 ELSE 0 END) AS ended_calls,
                    SUM(CASE WHEN verified_cif_id IS NOT NULL THEN 1 ELSE 0 END) AS verified_calls,
                    ROUND(AVG(duration_s), 2) AS avg_duration_s,
                    COALESCE(SUM(turn_count), 0) AS total_turns,
                    COALESCE(SUM(barge_in_count), 0) AS total_barge_ins,
                    COALESCE(SUM(tool_call_count), 0) AS total_tool_calls,
                    COALESCE(SUM(error_count), 0) AS total_errors
                FROM calls
                {where}
                """,
                params,
            ).fetchone()

            turn_where = ""
            turn_params: list[Any] = []
            if hours is not None and hours > 0:
                turn_where = "WHERE t.started_at >= datetime('now', ?)"
                turn_params.append(f"-{hours} hours")

            e2e_rows = conn.execute(
                f"SELECT t.turn_e2e_ms FROM turns t {turn_where} "
                + ("AND " if turn_where else "WHERE ")
                + "t.turn_e2e_ms IS NOT NULL ORDER BY t.turn_e2e_ms",
                turn_params,
            ).fetchall()
            e2e_vals = [float(r[0]) for r in e2e_rows]

            lat_row = conn.execute(
                f"""
                SELECT
                    ROUND(AVG(t.turn_e2e_ms), 2) AS avg_e2e_ms,
                    ROUND(AVG(t.llm_ttfb_ms), 2) AS avg_llm_ttfb_ms,
                    ROUND(AVG(t.tts_ttfb_ms), 2) AS avg_tts_ttfb_ms,
                    ROUND(AVG(t.tts_ttfa_ms), 2) AS avg_tts_ttfa_ms
                FROM turns t
                {turn_where}
                """,
                turn_params,
            ).fetchone()

            lang_rows = conn.execute(
                f"""
                SELECT COALESCE(t.tts_mode, 'unknown') AS mode, COUNT(*) AS count
                FROM turns t
                {turn_where}
                GROUP BY mode
                ORDER BY count DESC
                """,
                turn_params,
            ).fetchall()

            tool_where = ""
            tool_params: list[Any] = []
            if hours is not None and hours > 0:
                tool_where = "WHERE created_at >= datetime('now', ?)"
                tool_params.append(f"-{hours} hours")

            tool_stats = conn.execute(
                f"""
                SELECT
                    tool_name,
                    COUNT(*) AS calls,
                    SUM(success) AS success_count,
                    ROUND(AVG(latency_ms), 2) AS avg_latency_ms
                FROM tool_calls
                {tool_where}
                GROUP BY tool_name
                ORDER BY calls DESC
                LIMIT 20
                """,
                tool_params,
            ).fetchall()

            tool_totals = conn.execute(
                f"""
                SELECT COUNT(*) AS total, COALESCE(SUM(success), 0) AS ok
                FROM tool_calls
                {tool_where}
                """,
                tool_params,
            ).fetchone()

            esc_where = ""
            esc_params: list[Any] = []
            if hours is not None and hours > 0:
                esc_where = "WHERE escalated_at >= datetime('now', ?)"
                esc_params.append(f"-{hours} hours")

            esc_row = conn.execute(
                f"""
                SELECT
                    COUNT(*) AS total,
                    SUM(CASE WHEN resolution_status = 'UNRESOLVED' THEN 1 ELSE 0 END) AS unresolved,
                    SUM(CASE WHEN resolution_status = 'IN_PROGRESS' THEN 1 ELSE 0 END) AS in_progress,
                    SUM(CASE WHEN resolution_status = 'RESOLVED' THEN 1 ELSE 0 END) AS resolved
                FROM escalations
                {esc_where}
                """,
                esc_params,
            ).fetchone()

            call_esc_row = conn.execute(
                f"""
                SELECT
                    SUM(CASE WHEN escalated = 1 THEN 1 ELSE 0 END) AS escalated_calls,
                    SUM(CASE WHEN friction_score >= 40 THEN 1 ELSE 0 END) AS high_friction_calls
                FROM calls
                {where}
                """,
                params,
            ).fetchone()

        total_tc = int(tool_totals["total"] or 0)
        ok_tc = int(tool_totals["ok"] or 0)
        success_rate = round((ok_tc / total_tc) * 100, 2) if total_tc > 0 else 100.0
        total_calls = int(row["total_calls"] or 0)
        escalated_calls = int(call_esc_row["escalated_calls"] or 0)
        escalation_rate = (
            round((escalated_calls / total_calls) * 100, 2) if total_calls > 0 else 0.0
        )

        return {
            "calls": {
                "total": total_calls,
                "active": int(row["active_calls"] or 0),
                "ended": int(row["ended_calls"] or 0),
                "verified": int(row["verified_calls"] or 0),
                "escalated": escalated_calls,
                "avg_duration_s": row["avg_duration_s"],
                "total_turns": int(row["total_turns"] or 0),
                "total_barge_ins": int(row["total_barge_ins"] or 0),
                "total_errors": int(row["total_errors"] or 0),
            },
            "escalations": {
                "total": int(esc_row["total"] or 0),
                "unresolved": int(esc_row["unresolved"] or 0),
                "in_progress": int(esc_row["in_progress"] or 0),
                "resolved": int(esc_row["resolved"] or 0),
                "escalation_rate_pct": escalation_rate,
                "high_friction_calls": int(call_esc_row["high_friction_calls"] or 0),
            },
            "latency_ms": {
                "avg_e2e_ms": lat_row["avg_e2e_ms"],
                "p50_e2e_ms": _percentile(e2e_vals, 0.50),
                "p95_e2e_ms": _percentile(e2e_vals, 0.95),
                "avg_llm_ttfb_ms": lat_row["avg_llm_ttfb_ms"],
                "avg_tts_ttfb_ms": lat_row["avg_tts_ttfb_ms"],
                "avg_tts_ttfa_ms": lat_row["avg_tts_ttfa_ms"],
            },
            "languages": {r["mode"]: int(r["count"]) for r in lang_rows},
            "tools": {
                "total_calls": total_tc,
                "success_rate_pct": success_rate,
                "by_tool": [dict(r) for r in tool_stats],
            },
        }

    def query_calls(
        self,
        *,
        limit: int = 50,
        offset: int = 0,
        status: str | None = None,
        cif_id: str | None = None,
        escalated: bool | None = None,
        outcome: str | None = None,
    ) -> dict[str, Any]:
        clauses: list[str] = []
        params: list[Any] = []
        if status in ("active", "ended"):
            clauses.append("status = ?")
            params.append(status)
        if cif_id:
            clauses.append("verified_cif_id = ?")
            params.append(cif_id)
        if escalated is not None:
            clauses.append("escalated = ?")
            params.append(1 if escalated else 0)
        if outcome:
            clauses.append("outcome = ?")
            params.append(outcome)
        where = f"WHERE {' AND '.join(clauses)}" if clauses else ""

        with self._connect() as conn:
            total = conn.execute(f"SELECT COUNT(*) FROM calls {where}", params).fetchone()[0]
            rows = conn.execute(
                f"SELECT * FROM calls {where} ORDER BY started_at DESC LIMIT ? OFFSET ?",
                [*params, limit, offset],
            ).fetchall()
        return {
            "calls": [dict(r) for r in rows],
            "total": int(total),
            "limit": limit,
            "offset": offset,
        }

    def query_call_detail(self, call_id: str) -> dict[str, Any] | None:
        with self._connect() as conn:
            call = conn.execute(
                "SELECT * FROM calls WHERE call_id = ?", (call_id,)
            ).fetchone()
            if call is None:
                return None
            turns = conn.execute(
                "SELECT * FROM turns WHERE call_id = ? ORDER BY turn_index ASC, id ASC",
                (call_id,),
            ).fetchall()
            tool_calls = conn.execute(
                "SELECT * FROM tool_calls WHERE call_id = ? ORDER BY id ASC",
                (call_id,),
            ).fetchall()
            events = conn.execute(
                "SELECT * FROM audit_events WHERE call_id = ? ORDER BY id ASC",
                (call_id,),
            ).fetchall()
            escalations = conn.execute(
                "SELECT * FROM escalations WHERE call_id = ? ORDER BY escalated_at ASC",
                (call_id,),
            ).fetchall()

        parsed_tools = []
        for row in tool_calls:
            item = dict(row)
            if item.get("arguments_json"):
                item["arguments"] = json.loads(item["arguments_json"])
            parsed_tools.append(item)

        parsed_events = []
        for row in events:
            item = dict(row)
            if item.get("metadata_json"):
                item["metadata"] = json.loads(item["metadata_json"])
            parsed_events.append(item)

        return {
            "call": dict(call),
            "turns": [dict(r) for r in turns],
            "tool_calls": parsed_tools,
            "events": parsed_events,
            "escalations": [dict(r) for r in escalations],
        }

    def query_tool_calls(
        self,
        *,
        limit: int = 50,
        tool_name: str | None = None,
        success: bool | None = None,
    ) -> list[dict[str, Any]]:
        clauses: list[str] = []
        params: list[Any] = []
        if tool_name:
            clauses.append("tc.tool_name = ?")
            params.append(tool_name)
        if success is not None:
            clauses.append("tc.success = ?")
            params.append(1 if success else 0)
        where = f"WHERE {' AND '.join(clauses)}" if clauses else ""

        with self._connect() as conn:
            rows = conn.execute(
                f"""
                SELECT tc.*, c.verified_cif_id, c.verified_customer_name, c.transport
                FROM tool_calls tc
                LEFT JOIN calls c ON c.call_id = tc.call_id
                {where}
                ORDER BY tc.id DESC
                LIMIT ?
                """,
                [*params, limit],
            ).fetchall()

        out: list[dict[str, Any]] = []
        for row in rows:
            item = dict(row)
            if item.get("arguments_json"):
                item["arguments"] = json.loads(item["arguments_json"])
            out.append(item)
        return out

    def query_escalations(
        self,
        *,
        limit: int = 50,
        offset: int = 0,
        resolution_status: str | None = None,
        department: str | None = None,
        reason_category: str | None = None,
        urgency: str | None = None,
        hours: int | None = None,
    ) -> dict[str, Any]:
        """List human escalation records with call metadata and status badge counts."""
        clauses: list[str] = []
        params: list[Any] = []
        if resolution_status:
            clauses.append("e.resolution_status = ?")
            params.append(resolution_status.upper())
        if department:
            clauses.append("e.department = ?")
            params.append(department.upper())
        if reason_category:
            clauses.append("e.reason_category = ?")
            params.append(reason_category.upper())
        if urgency:
            clauses.append("e.urgency = ?")
            params.append(urgency.upper())
        if hours is not None and hours > 0:
            clauses.append("e.escalated_at >= datetime('now', ?)")
            params.append(f"-{hours} hours")
        where = f"WHERE {' AND '.join(clauses)}" if clauses else ""

        count_where = ""
        count_params: list[Any] = []
        if hours is not None and hours > 0:
            count_where = "WHERE escalated_at >= datetime('now', ?)"
            count_params.append(f"-{hours} hours")

        with self._connect() as conn:
            total = conn.execute(
                f"SELECT COUNT(*) FROM escalations e {where}", params
            ).fetchone()[0]
            rows = conn.execute(
                f"""
                SELECT e.*,
                       c.status AS call_status,
                       c.transport,
                       c.started_at AS call_started_at,
                       c.ended_at AS call_ended_at,
                       c.duration_s AS call_duration_s,
                       c.turn_count,
                       c.tool_call_count,
                       c.error_count,
                       c.barge_in_count,
                       c.friction_score,
                       c.end_reason
                FROM escalations e
                LEFT JOIN calls c ON c.call_id = e.call_id
                {where}
                ORDER BY
                    CASE e.resolution_status
                        WHEN 'UNRESOLVED' THEN 0
                        WHEN 'IN_PROGRESS' THEN 1
                        ELSE 2
                    END ASC,
                    CASE e.urgency
                        WHEN 'CRITICAL' THEN 0
                        WHEN 'HIGH' THEN 1
                        WHEN 'NORMAL' THEN 2
                        ELSE 3
                    END ASC,
                    e.escalated_at DESC
                LIMIT ? OFFSET ?
                """,
                [*params, limit, offset],
            ).fetchall()
            status_rows = conn.execute(
                f"""
                SELECT resolution_status, COUNT(*) AS cnt
                FROM escalations
                {count_where}
                GROUP BY resolution_status
                """,
                count_params,
            ).fetchall()

        counts_by_status = {"UNRESOLVED": 0, "IN_PROGRESS": 0, "RESOLVED": 0}
        for sr in status_rows:
            counts_by_status[str(sr["resolution_status"])] = int(sr["cnt"])

        items = []
        for r in rows:
            item = dict(r)
            item["caller_confirmed"] = bool(item.get("caller_confirmed"))
            items.append(item)

        return {
            "escalations": items,
            "total": int(total),
            "limit": limit,
            "offset": offset,
            "counts_by_status": counts_by_status,
        }

    def query_analytics(
        self,
        *,
        hours: int | None = None,
        limit: int = 20,
    ) -> dict[str, Any]:
        """Reporting analytics surfacing unresolved needs, friction journeys, and tool hotspots."""
        call_where = ""
        call_params: list[Any] = []
        esc_where = ""
        esc_params: list[Any] = []
        tool_where = ""
        tool_params: list[Any] = []
        if hours is not None and hours > 0:
            offset_str = f"-{hours} hours"
            call_where = "WHERE c.started_at >= datetime('now', ?)"
            call_params.append(offset_str)
            esc_where = "WHERE escalated_at >= datetime('now', ?)"
            esc_params.append(offset_str)
            tool_where = "WHERE created_at >= datetime('now', ?)"
            tool_params.append(offset_str)

        with self._connect() as conn:
            overview_row = conn.execute(
                f"""
                SELECT
                    COUNT(*) AS total_calls,
                    SUM(CASE WHEN c.escalated = 1 THEN 1 ELSE 0 END) AS escalated_calls,
                    SUM(CASE WHEN c.outcome = 'RESOLVED_BY_AGENT' THEN 1 ELSE 0 END) AS resolved_by_agent_calls,
                    ROUND(AVG(c.friction_score), 2) AS avg_friction_score
                FROM calls c
                {call_where}
                """,
                call_params,
            ).fetchone()

            outcome_rows = conn.execute(
                f"""
                SELECT COALESCE(c.outcome, 'ACTIVE') AS outcome, COUNT(*) AS count
                FROM calls c
                {call_where}
                GROUP BY outcome
                ORDER BY count DESC
                """,
                call_params,
            ).fetchall()

            dept_rows = conn.execute(
                f"""
                SELECT
                    department,
                    COUNT(*) AS total,
                    SUM(CASE WHEN resolution_status = 'UNRESOLVED' THEN 1 ELSE 0 END) AS unresolved,
                    SUM(CASE WHEN resolution_status = 'IN_PROGRESS' THEN 1 ELSE 0 END) AS in_progress,
                    SUM(CASE WHEN resolution_status = 'RESOLVED' THEN 1 ELSE 0 END) AS resolved
                FROM escalations
                {esc_where}
                GROUP BY department
                ORDER BY unresolved DESC, total DESC
                """,
                esc_params,
            ).fetchall()

            reason_rows = conn.execute(
                f"""
                SELECT
                    reason_category,
                    COUNT(*) AS total,
                    SUM(CASE WHEN resolution_status = 'UNRESOLVED' THEN 1 ELSE 0 END) AS unresolved
                FROM escalations
                {esc_where}
                GROUP BY reason_category
                ORDER BY unresolved DESC, total DESC
                """,
                esc_params,
            ).fetchall()

            unresolved_where = (
                f"{esc_where} AND resolution_status != 'RESOLVED'"
                if esc_where
                else "WHERE resolution_status != 'RESOLVED'"
            )
            unresolved_queries = conn.execute(
                f"""
                SELECT
                    escalation_id, call_id, turn_index, escalated_at,
                    department, reason_category, urgency, recognized_intent,
                    unresolved_query, context_summary, resolution_status,
                    verified_cif_id, verified_customer_name
                FROM escalations
                {unresolved_where}
                ORDER BY escalated_at DESC
                LIMIT ?
                """,
                [*esc_params, limit],
            ).fetchall()

            journey_rows = conn.execute(
                f"""
                SELECT
                    c.call_id,
                    c.status,
                    c.transport,
                    c.started_at,
                    c.ended_at,
                    c.duration_s,
                    c.verified_cif_id,
                    c.verified_customer_name,
                    c.primary_intent,
                    c.turn_count,
                    c.tool_call_count,
                    c.barge_in_count,
                    c.error_count,
                    c.confirmation_count,
                    c.escalated,
                    c.escalation_department,
                    c.escalated_at,
                    c.latest_escalation_id,
                    c.end_reason,
                    c.outcome,
                    (SELECT COUNT(*) FROM tool_calls tc WHERE tc.call_id = c.call_id AND tc.success = 0) AS failed_tool_count,
                    (SELECT COUNT(*) FROM turns t WHERE t.call_id = c.call_id AND t.turn_e2e_ms >= 1500) AS slow_turn_count,
                    (SELECT e.unresolved_query FROM escalations e WHERE e.escalation_id = c.latest_escalation_id) AS unresolved_query,
                    (SELECT e.reason_category FROM escalations e WHERE e.escalation_id = c.latest_escalation_id) AS escalation_reason
                FROM calls c
                {call_where}
                """,
                call_params,
            ).fetchall()

            tool_hotspots = conn.execute(
                f"""
                SELECT
                    tool_name,
                    COUNT(*) AS calls,
                    SUM(CASE WHEN success = 0 THEN 1 ELSE 0 END) AS failed_calls,
                    ROUND(AVG(latency_ms), 2) AS avg_latency_ms,
                    MAX(CASE WHEN success = 0 THEN error_msg ELSE NULL END) AS sample_error
                FROM tool_calls
                {tool_where}
                GROUP BY tool_name
                ORDER BY failed_calls DESC, avg_latency_ms DESC
                LIMIT 15
                """,
                tool_params,
            ).fetchall()

        high_friction_journeys: list[dict[str, Any]] = []
        for jr in journey_rows:
            item = dict(jr)
            failed_tools = int(item.get("failed_tool_count") or 0)
            slow_turns = int(item.get("slow_turn_count") or 0)
            errors = int(item.get("error_count") or 0)
            barge_ins = int(item.get("barge_in_count") or 0)
            turns = int(item.get("turn_count") or 0)
            escalated = bool(item.get("escalated"))
            end_reason = item.get("end_reason")

            score = (
                (40 if escalated else 0)
                + (errors * 15)
                + (failed_tools * 15)
                + (barge_ins * 3)
                + (slow_turns * 8)
                + (max(0, turns - 12) * 2)
                + (20 if end_reason in ("idle_hangup", "error", "stt_unusable") else 0)
            )
            reasons: list[str] = []
            if escalated:
                reasons.append(f"escalated ({item.get('escalation_department') or 'HUMAN'})")
            if failed_tools:
                reasons.append(f"{failed_tools} failed tool call{'s' if failed_tools > 1 else ''}")
            if errors:
                reasons.append(f"{errors} runtime error{'s' if errors > 1 else ''}")
            if slow_turns:
                reasons.append(f"{slow_turns} slow turn{'s' if slow_turns > 1 else ''} (>=1.5s)")
            if barge_ins >= 4:
                reasons.append(f"{barge_ins} barge-ins")
            if turns > 12:
                reasons.append(f"long journey ({turns} turns)")
            if end_reason in ("idle_hangup", "error", "stt_unusable"):
                reasons.append(f"ended via {end_reason}")

            item["escalated"] = escalated
            item["friction_score"] = score
            item["friction_reasons"] = reasons
            if score > 0:
                high_friction_journeys.append(item)

        high_friction_journeys.sort(
            key=lambda x: (x["friction_score"], x.get("started_at") or ""),
            reverse=True,
        )

        total_calls = int(overview_row["total_calls"] or 0)
        escalated_calls = int(overview_row["escalated_calls"] or 0)
        esc_counts = {"UNRESOLVED": 0, "IN_PROGRESS": 0, "RESOLVED": 0}
        for dr in dept_rows:
            esc_counts["UNRESOLVED"] += int(dr["unresolved"] or 0)
            esc_counts["IN_PROGRESS"] += int(dr["in_progress"] or 0)
            esc_counts["RESOLVED"] += int(dr["resolved"] or 0)

        tool_list = []
        for th in tool_hotspots:
            t = dict(th)
            total_c = int(t["calls"] or 0)
            fail_c = int(t["failed_calls"] or 0)
            t["failure_rate_pct"] = round((fail_c / total_c) * 100, 2) if total_c else 0.0
            tool_list.append(t)

        return {
            "overview": {
                "total_calls": total_calls,
                "resolved_by_agent_calls": int(overview_row["resolved_by_agent_calls"] or 0),
                "escalated_calls": escalated_calls,
                "escalation_rate_pct": round((escalated_calls / total_calls) * 100, 2)
                if total_calls
                else 0.0,
                "unresolved_count": esc_counts["UNRESOLVED"],
                "in_progress_count": esc_counts["IN_PROGRESS"],
                "resolved_escalation_count": esc_counts["RESOLVED"],
                "avg_friction_score": overview_row["avg_friction_score"] or 0.0,
            },
            "unresolved_needs": {
                "by_department": [dict(r) for r in dept_rows],
                "by_reason": [dict(r) for r in reason_rows],
                "top_unresolved_queries": [dict(r) for r in unresolved_queries],
            },
            "high_friction_journeys": high_friction_journeys[:limit],
            "tool_friction": tool_list,
            "outcomes": {r["outcome"]: int(r["count"]) for r in outcome_rows},
        }


@dataclass
class _TurnAccumulator:
    turn_index: int
    started_at: str = field(default_factory=utc_now_iso)
    user_text: str | None = None
    bot_text: str | None = None
    stt_language: str | None = None
    tts_mode: str = "en"
    tts_voice: str = "shubh_enhi_banking"
    interrupted: bool = False
    llm_ttfb_ms: float | None = None
    tts_ttfb_ms: float | None = None
    tts_ttfa_ms: float | None = None
    turn_e2e_ms: float | None = None
    stt_audio_s: float | None = None
    tts_chars: int = 0
    prompt_tokens: int | None = None
    completion_tokens: int | None = None
    cache_read_tokens: int | None = None
    reasoning_tokens: int | None = None
    recognized_intent: str | None = None


class TelemetryObserver(BaseObserver):
    """Collects per-turn latency, token/audio usage, barge-ins, and errors into ``TelemetryStore``."""

    def __init__(
        self,
        *,
        store: TelemetryStore,
        call_id: str,
        initial_tts_mode: str = "en",
        initial_tts_voice: str = "shubh_enhi_banking",
    ) -> None:
        super().__init__()
        self._store = store
        self._call_id = call_id
        self._current_tts_mode = initial_tts_mode
        self._current_tts_voice = initial_tts_voice

        self._turn_index = 0
        self._current = _TurnAccumulator(
            turn_index=1,
            tts_mode=initial_tts_mode,
            tts_voice=initial_tts_voice,
        )
        self._user_stopped_mono: float | None = None
        self._tool_starts: dict[str, float] = {}
        self._seen_tool_calls: set[str] = set()
        self.barge_in_count = 0
        self._verified_cif_id: str | None = None
        self._verified_customer_name: str | None = None
        self._last_user_text: str | None = None
        self._last_tool_escalation_turn: int | None = None
        self._auto_escalations_by_dept: dict[str, tuple[int, str]] = {}

    @property
    def current_turn_index(self) -> int:
        """1-based index of the turn currently in progress."""
        return self._turn_index + 1

    def record_or_upgrade_escalation(
        self,
        *,
        verified_cif_id: str | None = None,
        verified_customer_name: str | None = None,
        **kwargs: Any,
    ) -> dict[str, Any]:
        """Record a tool escalation, or upgrade a recent auto-captured row for the same dept."""
        turn_idx = self.current_turn_index
        self._last_tool_escalation_turn = turn_idx
        dept = str(kwargs.get("department") or "CUSTOMER_SUPPORT").upper()
        prev = self._auto_escalations_by_dept.get(dept)
        if prev is not None and (turn_idx - prev[0]) <= 2:
            self._auto_escalations_by_dept.pop(dept, None)
            return self._store.upgrade_escalation(
                escalation_id=prev[1],
                call_id=self._call_id,
                turn_index=turn_idx,
                verified_cif_id=verified_cif_id or self._verified_cif_id,
                verified_customer_name=verified_customer_name or self._verified_customer_name,
                **kwargs,
            )
        return self._store.record_escalation(
            call_id=self._call_id,
            turn_index=turn_idx,
            verified_cif_id=verified_cif_id or self._verified_cif_id,
            verified_customer_name=verified_customer_name or self._verified_customer_name,
            source="tool",
            **kwargs,
        )

    def set_language_profile(self, mode: str, voice: str) -> None:
        """Update active TTS mode/voice when ``AutoLanguageTTSRouter`` switches."""
        if mode != self._current_tts_mode or voice != self._current_tts_voice:
            self._current_tts_mode = mode
            self._current_tts_voice = voice
            self._current.tts_mode = mode
            self._current.tts_voice = voice
            self._store.record_event(
                call_id=self._call_id,
                event_type="language_switched",
                message=f"Switched TTS to {mode} ({voice})",
                metadata={"mode": mode, "voice": voice},
            )

    def record_user_turn(self, text: str, stt_language: str | None) -> None:
        self._current.user_text = text
        if text:
            self._last_user_text = text
        if stt_language:
            self._current.stt_language = stt_language

    def flush_assistant_turn(self, bot_text: str, *, interrupted: bool) -> None:
        self._current.bot_text = bot_text
        self._current.interrupted = interrupted
        self._turn_index += 1
        user_query = self._current.user_text or self._last_user_text
        recognized_intent = self._current.recognized_intent
        self._store.record_turn(
            {
                "call_id": self._call_id,
                "turn_index": self._turn_index,
                "started_at": self._current.started_at,
                "user_text": self._current.user_text,
                "bot_text": self._current.bot_text,
                "stt_language": self._current.stt_language,
                "tts_mode": self._current.tts_mode,
                "tts_voice": self._current.tts_voice,
                "interrupted": self._current.interrupted,
                "llm_ttfb_ms": self._current.llm_ttfb_ms,
                "tts_ttfb_ms": self._current.tts_ttfb_ms,
                "tts_ttfa_ms": self._current.tts_ttfa_ms,
                "turn_e2e_ms": self._current.turn_e2e_ms,
                "stt_audio_s": self._current.stt_audio_s,
                "tts_chars": self._current.tts_chars or None,
                "prompt_tokens": self._current.prompt_tokens,
                "completion_tokens": self._current.completion_tokens,
                "cache_read_tokens": self._current.cache_read_tokens,
                "reasoning_tokens": self._current.reasoning_tokens,
                "recognized_intent": recognized_intent,
            }
        )

        # Deterministic safety net: if the agent verbally offered/initiated a human-team
        # connect/handoff without calling escalate_to_human in this turn, mark it immediately.
        if (
            bot_text.strip()
            and self._last_tool_escalation_turn != self._turn_index
            and (self._last_tool_escalation_turn is None or (self._turn_index - self._last_tool_escalation_turn) > 1)
        ):
            detected = detect_handoff_escalation(bot_text, user_query)
            if detected is not None:
                dept, reason_cat = detected
                prev_auto = self._auto_escalations_by_dept.get(dept)
                if prev_auto is None or (self._turn_index - prev_auto[0]) > 2:
                    esc = self._store.record_escalation(
                        call_id=self._call_id,
                        turn_index=self._turn_index,
                        department=dept,
                        reason_category=reason_cat,
                        recognized_intent=recognized_intent or "human_escalation",
                        unresolved_query=(user_query or bot_text).strip()[:280],
                        context_summary=(
                            f"Auto-captured when agent initiated/offered handoff to {dept}. "
                            f"Agent response: {bot_text.strip()[:300]}"
                        ),
                        caller_confirmed=bool(_CALLER_CONFIRMED_RE.search(user_query or "")),
                        verified_cif_id=self._verified_cif_id,
                        verified_customer_name=self._verified_customer_name,
                        source="auto_detector",
                    )
                    self._auto_escalations_by_dept[dept] = (
                        self._turn_index,
                        esc["escalation_id"],
                    )

        self._current = _TurnAccumulator(
            turn_index=self._turn_index + 1,
            tts_mode=self._current_tts_mode,
            tts_voice=self._current_tts_voice,
        )

    def flush_pending_if_any(self) -> None:
        """Persist any partial turn when a call ends before assistant turn completes."""
        if self._current.user_text or self._current.bot_text:
            self.flush_assistant_turn(self._current.bot_text or "", interrupted=True)

    async def on_push_frame(self, data: FramePushed) -> None:
        if not data.first_push:
            return
        frame = data.frame

        if isinstance(frame, (UserStoppedSpeakingFrame, ProposedUserStoppedSpeakingFrame)):
            self._user_stopped_mono = time.monotonic()
            return

        if isinstance(frame, BotStartedSpeakingFrame):
            if self._user_stopped_mono is not None:
                self._current.turn_e2e_ms = round(
                    (time.monotonic() - self._user_stopped_mono) * 1000, 2
                )
                self._user_stopped_mono = None
            return

        if isinstance(frame, InterruptionFrame):
            self.barge_in_count += 1
            self._store.record_event(
                call_id=self._call_id,
                event_type="barge_in",
                message="Caller interrupted bot speech",
            )
            return

        if isinstance(frame, ErrorFrame):
            self._store.record_event(
                call_id=self._call_id,
                event_type="pipeline_error",
                severity="error" if frame.fatal else "warning",
                message=str(frame.error),
                metadata={"fatal": frame.fatal},
            )
            return

        if isinstance(frame, FunctionCallInProgressFrame):
            self._tool_starts[frame.tool_call_id] = time.monotonic()
            return

        if isinstance(frame, FunctionCallResultFrame):
            self._record_tool_result(frame)
            return

        if isinstance(frame, MetricsFrame):
            self._record_metrics(frame)

    def _record_tool_result(self, frame: FunctionCallResultFrame) -> None:
        if frame.tool_call_id:
            if frame.tool_call_id in self._seen_tool_calls:
                return
            self._seen_tool_calls.add(frame.tool_call_id)
        started = self._tool_starts.pop(frame.tool_call_id, None)
        latency_ms = ((time.monotonic() - started) * 1000) if started is not None else 0.0
        result = frame.result if isinstance(frame.result, dict) else {}
        status_code = result.get("status_code") if isinstance(result, dict) else None
        if frame.error:
            success = False
            error_msg = str(frame.error)
        elif isinstance(result, dict) and "success" in result:
            success = bool(result["success"])
            error_msg = result.get("error") or result.get("message")
        else:
            success = True
            error_msg = None

        data = result.get("data") if isinstance(result, dict) else None
        outcome: str | None = None
        if isinstance(data, dict):
            if frame.function_name == "verify_customer" and success:
                cif_id = data.get("cif_id")
                customer_name = data.get("customer_name")
                if cif_id:
                    self._verified_cif_id = str(cif_id)
                    self._verified_customer_name = str(customer_name) if customer_name else None
                    self._store.record_verified_customer(
                        call_id=self._call_id,
                        cif_id=str(cif_id),
                        customer_name=str(customer_name) if customer_name else None,
                    )
                outcome = f"VERIFIED:{cif_id}" if cif_id else "VERIFIED"
            elif "status" in data:
                outcome = str(data["status"])
            elif "id" in data:
                outcome = str(data["id"])
        elif isinstance(data, list):
            outcome = f"{len(data)} rows"
        elif isinstance(result, dict) and "status" in result:
            outcome = str(result["status"])

        args = dict(frame.arguments or {})
        intent = (
            str(args["recognized_intent"]).strip()
            if frame.function_name == "escalate_to_human" and args.get("recognized_intent")
            else _TOOL_INTENT_MAP.get(frame.function_name)
        )
        if intent:
            self._current.recognized_intent = intent
            self._store.record_call_intent(call_id=self._call_id, intent=intent)

        if "confirmed" in args:
            self._store.record_confirmation(
                call_id=self._call_id,
                action=frame.function_name,
                confirmed=bool(args.get("confirmed")),
                turn_index=self.current_turn_index,
            )
        elif "caller_confirmed" in args:
            self._store.record_confirmation(
                call_id=self._call_id,
                action=frame.function_name,
                confirmed=bool(args.get("caller_confirmed")),
                turn_index=self.current_turn_index,
            )

        self._store.record_tool_call(
            call_id=self._call_id,
            tool_name=frame.function_name,
            arguments=args,
            status_code=int(status_code) if status_code is not None else None,
            success=success,
            latency_ms=latency_ms,
            outcome=outcome,
            error_msg=str(error_msg) if error_msg else None,
        )

    def _record_metrics(self, frame: MetricsFrame) -> None:
        for item in frame.data:
            if isinstance(item, TTFBMetricsData) and item.value > 0:
                ms = round(item.value * 1000, 2)
                if "LLM" in item.processor:
                    self._current.llm_ttfb_ms = ms
                elif "TTS" in item.processor:
                    self._current.tts_ttfb_ms = ms
            elif isinstance(item, TTFAMetricsData) and item.ttfa > 0:
                self._current.tts_ttfa_ms = round(item.ttfa * 1000, 2)
            elif isinstance(item, LLMUsageMetricsData):
                u = item.value
                self._current.prompt_tokens = u.prompt_tokens
                self._current.completion_tokens = u.completion_tokens
                self._current.cache_read_tokens = u.cache_read_input_tokens
                self._current.reasoning_tokens = u.reasoning_tokens
            elif isinstance(item, STTUsageMetricsData):
                self._current.stt_audio_s = round(item.value.audio_seconds, 3)
            elif isinstance(item, TTSUsageMetricsData):
                self._current.tts_chars += int(item.value)
