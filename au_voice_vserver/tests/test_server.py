"""Tests for the FastAPI Sarvam + Pipecat voice agent server."""

from __future__ import annotations

from dataclasses import replace
from unittest.mock import AsyncMock, patch

import pytest
from fastapi.testclient import TestClient
from pipecat.frames.frames import (
    LLMFullResponseEndFrame,
    LLMFullResponseStartFrame,
    LLMTextFrame,
    TranscriptionFrame,
    TTSSpeakFrame,
    TTSUpdateSettingsFrame,
)
from pipecat.processors.frame_processor import FrameDirection
from pipecat.services.sarvam.tts import SarvamTTSService
from pipecat.transcriptions.language import Language
from starlette.websockets import WebSocketDisconnect

from app.config import Settings, get_settings
from app.language import (
    AutoLanguageTTSRouter,
    LanguageState,
    SpeechSanitizerProcessor,
    STTLanguageTracker,
    VoiceProfile,
    detect_text_language,
    sanitize_speech_text,
)
from app.main import create_app
from app.pipeline import SessionOverrides, build_sarvam_services


def test_settings_loads_env_example_and_defaults(monkeypatch: pytest.MonkeyPatch) -> None:
    for var in (
        "SARVAM_API_KEY",
        "STT_MODEL",
        "TTS_MODEL",
        "LLM_MODEL",
        "STT_LANGUAGE",
        "TTS_VOICE",
    ):
        monkeypatch.delenv(var, raising=False)

    settings = get_settings()
    assert settings.sarvam_api_key is not None and settings.sarvam_api_key.startswith("sk_")
    assert settings.stt_model == "saaras:v4"
    assert settings.stt_stream_type == "fast"
    assert settings.llm_model == "sarvam-105b-conversations"
    assert settings.tts_model == "bulbul:v4-flash"
    assert settings.tts_voice == "shubh_enhi_banking"
    assert settings.tts_voice_en == "shubh_enhi_banking"
    assert settings.tts_voice_hi == "shubh_enhi_banking"
    assert settings.tts_voice_hinglish == "shubh_enhi_banking"
    assert settings.tts_min_buffer_size == 30
    assert settings.audio_in_sample_rate == 16000
    assert settings.audio_out_sample_rate == 24000


def test_build_sarvam_services_defaults_and_overrides() -> None:
    base = get_settings()
    stt, llm, tts = build_sarvam_services(base)

    assert stt._settings.model == "saaras:v4"
    assert stt._settings.stream_type == "fast"
    assert stt._endpointing == "vad"
    assert llm._settings.model == "sarvam-105b-conversations"
    assert llm._settings.max_tokens == 220
    assert llm._uses_v1_api is True
    assert tts._settings.model == "bulbul:v4-flash"
    assert tts._settings.voice == "shubh_enhi_banking"
    assert tts._settings.min_buffer_size == 30

    overrides = SessionOverrides(
        language="hi-IN",
        voice="aparna_hi_customer",
        mode="translate",
    )
    stt2, _, tts2 = build_sarvam_services(base, overrides)
    assert stt2._settings.language == "hi-IN"
    assert stt2._settings.mode == "translate"
    assert tts2._settings.language == "hi-IN"
    assert tts2._settings.voice == "aparna_hi_customer"

    stt_auto, _, tts_auto = build_sarvam_services(
        base, SessionOverrides(language="auto")
    )
    assert stt_auto._settings.language is None
    assert tts_auto._settings.language == "en-IN"

    stt_hinglish, _, tts_hinglish = build_sarvam_services(
        base, SessionOverrides(language="hinglish")
    )
    assert stt_hinglish._settings.language is None
    assert tts_hinglish._settings.language == "hi-IN"
    assert tts_hinglish._settings.voice == "shubh_enhi_banking"


def test_build_sarvam_services_v2_disables_reasoning_by_default(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv("LLM_MODEL", "sarvam-105b")
    monkeypatch.delenv("LLM_REASONING_EFFORT", raising=False)
    settings = get_settings()
    _, llm, _ = build_sarvam_services(settings)
    assert llm._settings.model == "sarvam-105b"
    assert llm._settings.reasoning_effort == "none"


def test_health_endpoint() -> None:
    app = create_app()
    client = TestClient(app)
    resp = client.get("/health")
    assert resp.status_code == 200
    payload = resp.json()
    assert payload["status"] == "ok"
    assert payload["orchestrator"] == "pipecat"
    assert payload["provider"] == "sarvam"
    assert payload["api_key_configured"] is True
    assert payload["languages"] == ["en-IN", "hi-IN", "hinglish"]
    assert payload["auto_switch_language"] is True
    assert payload["models"] == {
        "stt": "saaras:v4",
        "llm": "sarvam-105b-conversations",
        "tts": "bulbul:v4-flash",
    }


def test_voice_rejects_when_api_key_missing() -> None:
    settings: Settings = replace(get_settings(), sarvam_api_key=None)
    app = create_app(settings)
    client = TestClient(app)

    with pytest.raises(WebSocketDisconnect) as exc_info:
        with client.websocket_connect("/voice"):
            pass
    assert exc_info.value.code == 1011


def test_voice_rejects_disallowed_origin() -> None:
    settings: Settings = replace(
        get_settings(), ws_allowed_origins=["https://allowed.example.com"]
    )
    app = create_app(settings)
    client = TestClient(app)

    with pytest.raises(WebSocketDisconnect) as exc_info:
        with client.websocket_connect(
            "/voice", headers={"origin": "https://evil.example.com"}
        ):
            pass
    assert exc_info.value.code == 1008


def test_voice_accepts_and_invokes_pipeline() -> None:
    app = create_app()
    client = TestClient(app)
    mock_run = AsyncMock(return_value=None)

    with patch("app.main.run_voice_session", mock_run):
        with client.websocket_connect(
            "/voice?language=hi-IN&voice=aparna_hi_customer&mode=translate&greet_on_connect=true"
        ):
            pass

    mock_run.assert_awaited_once()
    _, passed_settings, passed_overrides = mock_run.call_args.args
    assert passed_settings.sarvam_api_key
    assert passed_overrides == SessionOverrides(
        language="hi-IN",
        voice="aparna_hi_customer",
        mode="translate",
        greet_on_connect=True,
    )


def test_voice_pipeline_lifecycle_connect_and_disconnect() -> None:
    """Exercise full Pipecat PipelineWorker + FastAPIWebsocketTransport lifecycle."""
    app = create_app()
    client = TestClient(app)

    with (
        patch(
            "pipecat.services.sarvam.stt.SarvamRealtimeSTTService._connect",
            new=AsyncMock(return_value=None),
        ),
        patch(
            "pipecat.services.sarvam.stt.SarvamRealtimeSTTService._disconnect",
            new=AsyncMock(return_value=None),
        ),
        patch(
            "pipecat.services.sarvam.tts.SarvamTTSService._connect",
            new=AsyncMock(return_value=None),
        ),
        patch(
            "pipecat.services.sarvam.tts.SarvamTTSService._disconnect",
            new=AsyncMock(return_value=None),
        ),
    ):
        with client.websocket_connect("/voice"):
            pass


def test_detect_text_language_english_hindi_hinglish() -> None:
    assert detect_text_language("Hello, how can I help you today?") == "en"
    assert detect_text_language("नमस्ते, मैं आपकी क्या मदद कर सकती हूँ?") == "hi"
    assert detect_text_language("हाँ बिल्कुल, main aapka order check karti hoon.") == "hinglish"
    assert detect_text_language("Haan bilkul, main aapka order check karti hoon.") == "hinglish"
    assert detect_text_language("1234", stt_language=Language.HI_IN) == "hi"


@pytest.mark.anyio
async def test_auto_language_tts_router_switches_and_preserves_order() -> None:
    tts = SarvamTTSService(
        api_key="test-key",
        sample_rate=24000,
        settings=SarvamTTSService.Settings(
            model="bulbul:v4-flash",
            voice="shubh_enhi_banking",
            language="en-IN",
        ),
    )
    state = LanguageState()
    tracker = STTLanguageTracker(state)
    router = AutoLanguageTTSRouter(
        tts_service=tts,
        language_state=state,
        profiles={
            "en": VoiceProfile(language="en-IN", voice="shubh_enhi_banking"),
            "hi": VoiceProfile(language="hi-IN", voice="shubh_enhi_banking"),
            "hinglish": VoiceProfile(language="hi-IN", voice="shubh_enhi_banking"),
        },
        initial_mode="en",
    )

    tracker_out: list[object] = []
    router_out: list[object] = []

    async def capture_tracker(frame, direction=FrameDirection.DOWNSTREAM):
        tracker_out.append(frame)

    async def capture_router(frame, direction=FrameDirection.DOWNSTREAM):
        router_out.append(frame)

    tracker.push_frame = capture_tracker  # type: ignore[method-assign]
    router.push_frame = capture_router  # type: ignore[method-assign]

    # Turn 1: User speaks Hindi, LLM replies in Hindi (Devanagari) -> keeps Shubh voice.
    await tracker.process_frame(
        TranscriptionFrame("नमस्ते", "user", "2026-12-12T00:00:00Z", Language.HI_IN),
        FrameDirection.DOWNSTREAM,
    )
    assert state.last_stt_language == Language.HI_IN

    await router.process_frame(LLMFullResponseStartFrame(), FrameDirection.DOWNSTREAM)
    await router.process_frame(
        LLMTextFrame("नमस्ते, मैं आपकी मदद कर सकता हूँ।"),
        FrameDirection.DOWNSTREAM,
    )
    await router.process_frame(LLMFullResponseEndFrame(), FrameDirection.DOWNSTREAM)

    assert isinstance(router_out[0], TTSUpdateSettingsFrame)
    assert router_out[0].delta.language == "hi-IN"
    assert router_out[0].delta.voice == "shubh_enhi_banking"
    assert isinstance(router_out[1], LLMFullResponseStartFrame)
    assert isinstance(router_out[2], LLMTextFrame)
    assert isinstance(router_out[3], LLMFullResponseEndFrame)

    # Turn 2: LLM replies in Hinglish -> same language & same Shubh voice, no redundant switch.
    router_out.clear()
    await router.process_frame(LLMFullResponseStartFrame(), FrameDirection.DOWNSTREAM)
    await router.process_frame(
        LLMTextFrame("Haan bilkul, main aapka status check karta hoon."),
        FrameDirection.DOWNSTREAM,
    )
    await router.process_frame(LLMFullResponseEndFrame(), FrameDirection.DOWNSTREAM)

    assert isinstance(router_out[0], LLMFullResponseStartFrame)
    assert not any(isinstance(f, TTSUpdateSettingsFrame) for f in router_out)

    # Turn 3: Same Hinglish mode -> no redundant TTSUpdateSettingsFrame.
    router_out.clear()
    await router.process_frame(LLMFullResponseStartFrame(), FrameDirection.DOWNSTREAM)
    await router.process_frame(
        LLMTextFrame("Theek hai, aage bataiye."),
        FrameDirection.DOWNSTREAM,
    )
    await router.process_frame(LLMFullResponseEndFrame(), FrameDirection.DOWNSTREAM)

    assert isinstance(router_out[0], LLMFullResponseStartFrame)
    assert not any(isinstance(f, TTSUpdateSettingsFrame) for f in router_out)

    # Turn 4: User switches back to English -> switches language to en-IN, keeps Shubh voice.
    router_out.clear()
    await tracker.process_frame(
        TranscriptionFrame("Actually switch to English please.", "user", "2026-12-12T00:00:05Z", Language.EN_IN),
        FrameDirection.DOWNSTREAM,
    )
    await router.process_frame(LLMFullResponseStartFrame(), FrameDirection.DOWNSTREAM)
    await router.process_frame(
        LLMTextFrame("Sure, I can continue in English from here."),
        FrameDirection.DOWNSTREAM,
    )
    await router.process_frame(LLMFullResponseEndFrame(), FrameDirection.DOWNSTREAM)

    assert isinstance(router_out[0], TTSUpdateSettingsFrame)
    assert router_out[0].delta.language == "en-IN"
    assert router_out[0].delta.voice == "shubh_enhi_banking"


def test_sanitize_speech_text_fixes_pronunciation() -> None:
    assert (
        sanitize_speech_text("Please share your 10-digit mobile and **3-in-1** account.")
        == "Please share your ten digit mobile and three in one account."
    )


@pytest.mark.anyio
async def test_speech_sanitizer_strips_markdown_tables_and_normalizes_chunks() -> None:
    sanitizer = SpeechSanitizerProcessor()
    out: list[object] = []

    async def capture(frame, direction=FrameDirection.DOWNSTREAM):
        out.append(frame)

    sanitizer.push_frame = capture  # type: ignore[method-assign]

    chunks = [
        "Please share your 10-",
        "digit mobile number.\n",
        "| Date | Description | Type | Amount |\n",
        "|---|---|---|---|\n",
        "| 27 Dec | EMI Debit | DEBIT | 11902 |\n",
        "Here are your last 5 transactions.",
    ]

    await sanitizer.process_frame(LLMFullResponseStartFrame(), FrameDirection.DOWNSTREAM)
    for chunk in chunks:
        await sanitizer.process_frame(LLMTextFrame(chunk), FrameDirection.DOWNSTREAM)
    await sanitizer.process_frame(LLMFullResponseEndFrame(), FrameDirection.DOWNSTREAM)

    spoken = "".join(
        f.text for f in out if isinstance(f, LLMTextFrame) and not f.skip_tts
    )
    skipped = "".join(
        f.text for f in out if isinstance(f, LLMTextFrame) and f.skip_tts
    )
    assert "10-digit" not in spoken
    assert "ten digit mobile number." in spoken
    assert "| Date |" not in spoken
    assert "| Date | Description | Type | Amount |" in skipped
    assert "| 27 Dec | EMI Debit | DEBIT | 11902 |" in skipped
    assert "Here are your last 5 transactions." in spoken


@pytest.mark.anyio
async def test_tts_speak_frame_sanitizes_and_switches_language() -> None:
    sanitizer = SpeechSanitizerProcessor()
    tts = SarvamTTSService(
        api_key="test-key",
        sample_rate=24000,
        settings=SarvamTTSService.Settings(
            model="bulbul:v4-flash",
            voice="shubh_enhi_banking",
            language="en-IN",
        ),
    )
    state = LanguageState()
    router = AutoLanguageTTSRouter(
        tts_service=tts,
        language_state=state,
        profiles={
            "en": VoiceProfile(language="en-IN", voice="shubh_enhi_banking"),
            "hi": VoiceProfile(language="hi-IN", voice="shubh_enhi_banking"),
            "hinglish": VoiceProfile(language="hi-IN", voice="shubh_enhi_banking"),
        },
        initial_mode="en",
    )

    sanitized_out: list[object] = []
    router_out: list[object] = []

    async def capture_sanitizer(frame, direction=FrameDirection.DOWNSTREAM):
        sanitized_out.append(frame)

    async def capture_router(frame, direction=FrameDirection.DOWNSTREAM):
        router_out.append(frame)

    sanitizer.push_frame = capture_sanitizer  # type: ignore[method-assign]
    router.push_frame = capture_router  # type: ignore[method-assign]

    speak = TTSSpeakFrame("धन्यवाद, **AU Bank** में कॉल करने के लिए आपका दिन शुभ हो।")
    speak.interruptible = False
    await sanitizer.process_frame(speak, FrameDirection.DOWNSTREAM)

    assert len(sanitized_out) == 1
    assert isinstance(sanitized_out[0], TTSSpeakFrame)
    assert sanitized_out[0].interruptible is False
    assert "**" not in sanitized_out[0].text

    await router.process_frame(sanitized_out[0], FrameDirection.DOWNSTREAM)
    assert isinstance(router_out[0], TTSUpdateSettingsFrame)
    assert router_out[0].delta.language == "hi-IN"
    assert isinstance(router_out[1], TTSSpeakFrame)

