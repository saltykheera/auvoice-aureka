"""Tests for SQLite telemetry store, TelemetryObserver, and /api/audit/* endpoints."""

from __future__ import annotations

from dataclasses import replace
from pathlib import Path
from unittest.mock import MagicMock

import pytest
from fastapi.testclient import TestClient
from pipecat.frames.frames import (
    BotStartedSpeakingFrame,
    ErrorFrame,
    FunctionCallInProgressFrame,
    FunctionCallResultFrame,
    InterruptionFrame,
    MetricsFrame,
    UserStoppedSpeakingFrame,
)
from pipecat.metrics.metrics import (
    LLMTokenUsage,
    LLMUsageMetricsData,
    STTUsage,
    STTUsageMetricsData,
    TTFAMetricsData,
    TTFBMetricsData,
    TTSUsageMetricsData,
)
from pipecat.observers.base_observer import FramePushed
from pipecat.processors.frame_processor import FrameDirection

from app.config import get_settings
from app.main import create_app
from app.telemetry import (
    TelemetryObserver,
    TelemetryStore,
    detect_handoff_escalation,
    sanitize_arguments,
)


def test_sanitize_arguments_masks_mobile_and_secrets() -> None:
    clean = sanitize_arguments(
        {
            "customer_name": "Anjali Sharma",
            "mobile_no": "+91 7107420369",
            "token": "secret-jwt",
            "pin": "1234",
        }
    )
    assert clean == {
        "customer_name": "Anjali Sharma",
        "mobile_no": "******0369",
        "token": "***REDACTED***",
        "pin": "***REDACTED***",
    }


@pytest.mark.anyio
async def test_telemetry_store_and_observer_lifecycle(tmp_path: Path) -> None:
    db_path = tmp_path / "telemetry.db"
    store = TelemetryStore(db_path)
    await store.start()
    try:
        store.record_call_started(
            call_id="call_test123",
            transport="webrtc",
            requested_language=None,
            requested_voice=None,
            stt_model="saaras:v4",
            llm_model="sarvam-105b-conversations",
            tts_model="bulbul:v4-flash",
        )
        observer = TelemetryObserver(
            store=store,
            call_id="call_test123",
            initial_tts_mode="en",
            initial_tts_voice="simran_en_customer",
        )

        src = MagicMock()
        dst = MagicMock()

        async def push(frame) -> None:
            await observer.on_push_frame(
                FramePushed(
                    source=src,
                    destination=dst,
                    frame=frame,
                    direction=FrameDirection.DOWNSTREAM,
                    timestamp=0,
                    first_push=True,
                )
            )

        await push(UserStoppedSpeakingFrame())
        await push(
            FunctionCallInProgressFrame(
                function_name="verify_customer",
                tool_call_id="tc_1",
                arguments={"customer_name": "Anjali Sharma", "mobile_no": "7107420369"},
            )
        )
        await push(
            FunctionCallResultFrame(
                function_name="verify_customer",
                tool_call_id="tc_1",
                arguments={"customer_name": "Anjali Sharma", "mobile_no": "7107420369"},
                result={
                    "success": True,
                    "status_code": 200,
                    "data": {"cif_id": "CIF100001", "customer_name": "Anjali Sharma"},
                },
            )
        )
        await push(
            MetricsFrame(
                data=[
                    TTFBMetricsData(processor="SarvamLLMService#0", value=0.175),
                    TTFBMetricsData(processor="SarvamTTSService#0", value=0.105),
                    TTFAMetricsData(
                        processor="SarvamTTSService#0", ttfa=0.21, ttfb=0.105, leading_silence=0.105
                    ),
                    LLMUsageMetricsData(
                        processor="SarvamLLMService#0",
                        value=LLMTokenUsage(
                            prompt_tokens=900,
                            completion_tokens=20,
                            total_tokens=920,
                            cache_read_input_tokens=800,
                            reasoning_tokens=0,
                        ),
                    ),
                    STTUsageMetricsData(
                        processor="SarvamRealtimeSTTService#0", value=STTUsage(audio_seconds=3.5)
                    ),
                    TTSUsageMetricsData(processor="SarvamTTSService#0", value=48),
                ]
            )
        )
        await push(BotStartedSpeakingFrame())
        await push(InterruptionFrame())
        await push(ErrorFrame(error="transient hiccup", fatal=False))

        observer.set_language_profile("hinglish", "shubh_enhi_ads")
        observer.record_user_turn("Mera balance batao", "hi-IN")
        observer.flush_assistant_turn("Aapka balance 9 lakh 46 thousand hai.", interrupted=False)
        store.record_call_ended(
            call_id="call_test123",
            duration_s=12.4,
            end_reason="client_disconnected",
            barge_in_count=observer.barge_in_count,
        )
        await store.flush()

        summary = store.query_summary()
        assert summary["calls"]["total"] == 1
        assert summary["calls"]["verified"] == 1
        assert summary["calls"]["total_turns"] == 1
        assert summary["calls"]["total_barge_ins"] == 1
        assert summary["languages"] == {"hinglish": 1}
        assert summary["tools"]["total_calls"] == 1
        assert summary["tools"]["success_rate_pct"] == 100.0
        assert summary["latency_ms"]["avg_llm_ttfb_ms"] == 175.0

        detail = store.query_call_detail("call_test123")
        assert detail is not None
        assert detail["call"]["verified_cif_id"] == "CIF100001"
        assert detail["tool_calls"][0]["arguments"]["mobile_no"] == "******0369"
        assert detail["turns"][0]["turn_e2e_ms"] is not None
        assert len(detail["events"]) >= 4
    finally:
        await store.close()


def test_audit_endpoints_and_optional_api_key(tmp_path: Path) -> None:
    db_path = tmp_path / "audit_api.db"
    settings = replace(
        get_settings(),
        telemetry_db_path=str(db_path),
        audit_api_key="top-secret-audit-key",
    )
    app = create_app(settings)

    with TestClient(app) as client:
        store: TelemetryStore = app.state.telemetry_store
        store.record_call_started(
            call_id="call_live_1",
            transport="websocket",
            requested_language="en-IN",
            requested_voice=None,
            stt_model="saaras:v4",
            llm_model="sarvam-105b-conversations",
            tts_model="bulbul:v4-flash",
        )
        store.record_tool_call(
            call_id="call_live_1",
            tool_name="get_fd_rates",
            arguments={"months": 12},
            status_code=200,
            success=True,
            latency_ms=14.2,
            outcome="1 rows",
        )

        unauth = client.get("/api/audit/summary")
        assert unauth.status_code == 401

        headers = {"X-Audit-Key": "top-secret-audit-key"}
        summary = client.get("/api/audit/summary", headers=headers)
        assert summary.status_code == 200
        assert summary.json()["data"]["calls"]["active"] == 1

        calls = client.get("/api/audit/calls?status=active", headers=headers)
        assert calls.status_code == 200
        assert calls.json()["data"]["total"] == 1

        detail = client.get("/api/audit/calls/call_live_1", headers=headers)
        assert detail.status_code == 200
        assert detail.json()["data"]["tool_calls"][0]["tool_name"] == "get_fd_rates"

        missing = client.get("/api/audit/calls/does_not_exist", headers=headers)
        assert missing.status_code == 404

        tools_feed = client.get("/api/audit/tool-calls?limit=10", headers=headers)
        assert tools_feed.status_code == 200
        assert tools_feed.json()["data"][0]["tool_name"] == "get_fd_rates"

        # Log an escalation + confirmation and verify escalations & analytics endpoints
        esc = store.record_escalation(
            call_id="call_live_1",
            turn_index=3,
            department="CARDS_TEAM",
            reason_category="LOW_CONFIDENCE",
            urgency="HIGH",
            recognized_intent="credit_card_features",
            unresolved_query="Need full features & lounge rules for Zenith+ Credit Card",
            context_summary="Checked rate_at_glance; fee found (4999 INR), KB features entry missing.",
            caller_confirmed=True,
            verified_cif_id="CIF100001",
            verified_customer_name="Anjali Sharma",
        )
        store.record_call_ended(
            call_id="call_live_1",
            duration_s=45.0,
            end_reason="human_transfer_agreed",
            barge_in_count=5,
        )

        esc_list = client.get("/api/audit/escalations?status=UNRESOLVED", headers=headers)
        assert esc_list.status_code == 200
        esc_data = esc_list.json()["data"]
        assert esc_data["total"] == 1
        assert esc_data["counts_by_status"]["UNRESOLVED"] == 1
        assert esc_data["escalations"][0]["escalation_id"] == esc["escalation_id"]
        assert esc_data["escalations"][0]["turn_index"] == 3
        assert esc_data["escalations"][0]["caller_confirmed"] is True

        # Call detail includes escalations array
        detail_after = client.get("/api/audit/calls/call_live_1", headers=headers).json()["data"]
        assert detail_after["call"]["escalated"] == 1
        assert detail_after["call"]["outcome"] == "ESCALATED_UNRESOLVED"
        assert detail_after["escalations"][0]["department"] == "CARDS_TEAM"

        # Analytics surfaces unresolved needs & high-friction journeys
        analytics = client.get("/api/audit/analytics", headers=headers)
        assert analytics.status_code == 200
        an_data = analytics.json()["data"]
        assert an_data["overview"]["escalated_calls"] == 1
        assert an_data["overview"]["unresolved_count"] == 1
        assert an_data["unresolved_needs"]["by_department"][0]["department"] == "CARDS_TEAM"
        assert an_data["high_friction_journeys"][0]["call_id"] == "call_live_1"
        assert an_data["high_friction_journeys"][0]["friction_score"] >= 55

        # Patch escalation to RESOLVED
        patch_resp = client.patch(
            f"/api/audit/escalations/{esc['escalation_id']}",
            headers=headers,
            json={
                "resolution_status": "RESOLVED",
                "resolution_notes": "Added Zenith+ KB details and called customer back",
                "resolved_by": "ops_agent_1",
            },
        )
        assert patch_resp.status_code == 200
        assert patch_resp.json()["data"]["resolution_status"] == "RESOLVED"
        assert patch_resp.json()["data"]["resolved_at"] is not None

        esc_after = client.get("/api/audit/escalations?status=UNRESOLVED", headers=headers).json()["data"]
        assert esc_after["total"] == 0
        assert esc_after["counts_by_status"]["RESOLVED"] == 1


def test_legacy_telemetry_db_migrates_safely(tmp_path: Path) -> None:
    import sqlite3

    db_path = tmp_path / "legacy.db"
    with sqlite3.connect(db_path) as conn:
        conn.executescript(
            """
            CREATE TABLE calls (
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
                end_reason TEXT
            );
            CREATE TABLE turns (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                call_id TEXT NOT NULL,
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
                reasoning_tokens INTEGER
            );
            INSERT INTO calls (call_id, status, transport, started_at, ended_at, end_reason)
            VALUES ('call_old_1', 'ended', 'webrtc', '2026-12-17T10:00:00+00:00', '2026-12-17T10:02:00+00:00', 'client_disconnected');
            """
        )

    store = TelemetryStore(db_path)
    summary = store.query_summary()
    assert summary["calls"]["total"] == 1
    assert summary["escalations"]["total"] == 0
    detail = store.query_call_detail("call_old_1")
    assert detail is not None
    assert detail["call"]["outcome"] == "RESOLVED_BY_AGENT"
    assert detail["escalations"] == []


@pytest.mark.anyio
async def test_auto_handoff_detection_and_tool_upgrade_no_duplicate(tmp_path: Path) -> None:
    assert detect_handoff_escalation(
        "मैं आपको हमारी credit card team से connect करा सकता हूँ।",
        "मुझे ज़ेनिथ प्लस कार्ड के फीचर्स जानने हैं।",
    ) == ("CARDS_TEAM", "COMPLEX_CASE")
    assert detect_handoff_escalation(
        "Features की detailed जानकारी मेरे पास अभी नहीं है, मैं आपको हमारी credit card team से connect करा सकता हूँ।",
        "ज़ेनिथ प्लस कार्ड",
    ) == ("CARDS_TEAM", "LOW_CONFIDENCE")
    assert detect_handoff_escalation(
        "The AU Laksya Credit Card annual fee is 1,000 rupees plus applicable taxes.",
        "What is the fee for Laksya card?",
    ) is None

    store = TelemetryStore(tmp_path / "auto_esc.db")
    await store.start()
    try:
        store.record_call_started(
            call_id="call_auto_1",
            transport="webrtc",
            requested_language=None,
            requested_voice=None,
            stt_model="saaras:v4",
            llm_model="sarvam-105b-conversations",
            tts_model="bulbul:v4-flash",
        )
        obs = TelemetryObserver(store=store, call_id="call_auto_1")

        # Turn 1: LLM forgets tool call and says it can connect caller with credit card team
        obs.record_user_turn("मुझे ज़ेनिथ प्लस कार्ड के फीचर्स जानने हैं।", "hi-IN")
        obs.flush_assistant_turn(
            "Features की जानकारी मेरे पास अभी नहीं है, तो मैं आपको हमारी credit card team से connect करा सकता हूँ।",
            interrupted=False,
        )
        await store.flush()

        esc_data = store.query_escalations()
        assert esc_data["total"] == 1
        assert esc_data["escalations"][0]["department"] == "CARDS_TEAM"
        assert esc_data["escalations"][0]["source"] == "auto_detector"
        assert esc_data["escalations"][0]["turn_index"] == 1

        # Turn 2: Caller confirms and LLM explicitly calls escalate_to_human -> upgrades row without duplicate
        obs.record_user_turn("हाँ कनेक्ट करा दीजिए।", "hi-IN")
        upgraded = obs.record_or_upgrade_escalation(
            department="CARDS_TEAM",
            reason_category="LOW_CONFIDENCE",
            unresolved_query="Zenith+ Credit Card features & rewards lookup",
            context_summary="Caller wants Zenith+ features; KB entry missing so confirmed escalation to Cards Team.",
            caller_confirmed=True,
        )
        obs.flush_assistant_turn(
            "ज़रूर, मैंने आपकी request credit card team के लिए log कर दी है।",
            interrupted=False,
        )
        await store.flush()

        esc_after = store.query_escalations()
        assert esc_after["total"] == 1
        assert esc_after["escalations"][0]["escalation_id"] == upgraded["escalation_id"]
        assert esc_after["escalations"][0]["caller_confirmed"] is True
        assert esc_after["escalations"][0]["source"] == "tool"
        assert "Zenith+" in esc_after["escalations"][0]["unresolved_query"]
    finally:
        await store.close()
