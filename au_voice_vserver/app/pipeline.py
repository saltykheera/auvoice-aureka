"""Pipecat + Sarvam AI voice pipeline orchestration for FastAPI WebSocket sessions."""

from __future__ import annotations

import time
import uuid
from dataclasses import dataclass
from typing import Literal

from fastapi import WebSocket
from loguru import logger
from pipecat.frames.frames import LLMRunFrame, TTSSpeakFrame
from pipecat.observers.loggers.metrics_log_observer import MetricsLogObserver
from pipecat.pipeline.pipeline import Pipeline
from pipecat.pipeline.worker import (
    PipelineParams,
    PipelineWorker,
    ProcessorUnusablePolicy,
)
from pipecat.processors.aggregators.llm_context import LLMContext
from pipecat.processors.aggregators.llm_response_universal import (
    AssistantTurnStoppedMessage,
    LLMContextAggregatorPair,
    LLMUserAggregatorParams,
    UserTurnStoppedMessage,
)
from pipecat.serializers.protobuf import ProtobufFrameSerializer
from pipecat.services.sarvam.llm import SarvamLLMService
from pipecat.services.sarvam.stt import SarvamRealtimeSTTService
from pipecat.services.sarvam.tts import SarvamTTSService
from pipecat.transports.base_transport import BaseTransport, TransportParams
from pipecat.transports.smallwebrtc.connection import SmallWebRTCConnection
from pipecat.transports.smallwebrtc.transport import SmallWebRTCTransport
from pipecat.transports.websocket.fastapi import (
    FastAPIWebsocketParams,
    FastAPIWebsocketTransport,
)
from pipecat.turns.user_start import (
    ExternalUserTurnStartStrategy,
    MinWordsUserTurnStartStrategy,
)
from pipecat.turns.user_stop import ExternalUserTurnStopStrategy
from pipecat.turns.user_turn_strategies import UserTurnStrategies
from pipecat.workers.runner import WorkerRunner

from app.bank_client import BankSessionClient
from app.config import Settings
from app.language import (
    AutoLanguageTTSRouter,
    DetectedLanguage,
    LanguageState,
    SpeechSanitizerProcessor,
    STTLanguageTracker,
    VoiceProfile,
)
from app.telemetry import TelemetryObserver, TelemetryStore
from app.tools import build_bank_tools


@dataclass(frozen=True)
class SessionOverrides:
    """Optional per-connection overrides parsed from WebSocket query parameters."""

    language: str | None = None
    voice: str | None = None
    mode: Literal["transcribe", "translate"] | None = None
    auto_switch_language: bool | None = None
    greet_on_connect: bool = False


def _initial_tts_settings(
    settings: Settings, overrides: SessionOverrides
) -> tuple[str, str, DetectedLanguage]:
    """Resolve initial TTS (language, voice, mode) from settings and overrides."""
    if overrides.language and overrides.language.lower() != "auto":
        lang = overrides.language
        if lang.lower() == "hinglish":
            return (
                settings.tts_language_hinglish,
                overrides.voice or settings.tts_voice_hinglish,
                "hinglish",
            )
        if lang.lower().startswith("hi"):
            return (
                lang,
                overrides.voice or settings.tts_voice_hi,
                "hi",
            )
        return (
            lang,
            overrides.voice or settings.tts_voice_en,
            "en",
        )

    return (
        settings.tts_language_en,
        overrides.voice or settings.tts_voice_en,
        "en",
    )


def _should_auto_switch(
    settings: Settings, overrides: SessionOverrides
) -> bool:
    if overrides.auto_switch_language is not None:
        return overrides.auto_switch_language
    if overrides.language and overrides.language.lower() != "auto":
        return False
    return settings.auto_switch_language


def build_sarvam_services(
    settings: Settings,
    overrides: SessionOverrides | None = None,
) -> tuple[SarvamRealtimeSTTService, SarvamLLMService, SarvamTTSService]:
    """Instantiate Sarvam STT, LLM, and TTS services configured for low latency."""
    if not settings.sarvam_api_key:
        raise ValueError("SARVAM_API_KEY must be configured before starting a voice session.")

    overrides = overrides or SessionOverrides()

    # Determine STT language: None enables per-utterance auto-detection (English/Hindi/Hinglish).
    stt_language = settings.stt_language
    if overrides.language:
        if overrides.language.lower() in ("auto", "hinglish"):
            stt_language = None
        else:
            stt_language = overrides.language

    stt_mode = overrides.mode or settings.stt_mode
    tts_language, tts_voice, _ = _initial_tts_settings(settings, overrides)

    p = settings.parameters

    stt = SarvamRealtimeSTTService(
        api_key=settings.sarvam_api_key,
        endpointing="vad",
        sample_rate=settings.audio_in_sample_rate,
        should_interrupt=p.allow_barge_in,
        settings=SarvamRealtimeSTTService.Settings(
            model=settings.stt_model,
            language=stt_language,
            mode=stt_mode,
            stream_type=settings.stt_stream_type,
            silence_duration_ms=p.stt_silence_duration_ms,
            threshold=p.stt_threshold,
            min_speech_duration_ms=p.stt_min_speech_duration_ms,
        ),
    )

    llm_settings_kwargs: dict[str, object] = {"model": settings.llm_model}
    if p.llm_temperature is not None:
        llm_settings_kwargs["temperature"] = p.llm_temperature
    if p.llm_max_tokens is not None:
        llm_settings_kwargs["max_tokens"] = p.llm_max_tokens
    if (
        settings.llm_reasoning_effort is not None
        and settings.llm_model != "sarvam-105b-conversations"
    ):
        llm_settings_kwargs["reasoning_effort"] = settings.llm_reasoning_effort

    llm = SarvamLLMService(
        api_key=settings.sarvam_api_key,
        settings=SarvamLLMService.Settings(**llm_settings_kwargs),
    )

    tts = SarvamTTSService(
        api_key=settings.sarvam_api_key,
        sample_rate=settings.audio_out_sample_rate,
        settings=SarvamTTSService.Settings(
            model=settings.tts_model,
            voice=tts_voice,
            language=tts_language,
            pace=settings.tts_pace,
            pitch=p.tts_pitch,
            loudness=p.tts_loudness,
            min_buffer_size=settings.tts_min_buffer_size,
        ),
    )

    return stt, llm, tts


async def run_voice_session(
    websocket: WebSocket,
    settings: Settings,
    overrides: SessionOverrides | None = None,
    telemetry_store: TelemetryStore | None = None,
) -> None:
    """Run a single Pipecat voice agent session over a FastAPI WebSocket."""
    overrides = overrides or SessionOverrides()

    transport = FastAPIWebsocketTransport(
        websocket=websocket,
        params=FastAPIWebsocketParams(
            audio_in_enabled=True,
            audio_in_sample_rate=settings.audio_in_sample_rate,
            audio_out_enabled=True,
            audio_out_sample_rate=settings.audio_out_sample_rate,
            add_wav_header=False,
            serializer=ProtobufFrameSerializer(),
            allowed_origins=settings.ws_allowed_origins,
        ),
    )

    await _run_transport_session(
        transport,
        settings,
        overrides,
        transport_name="websocket",
        telemetry_store=telemetry_store,
    )


async def run_webrtc_session(
    webrtc_connection: SmallWebRTCConnection,
    settings: Settings,
    overrides: SessionOverrides | None = None,
    telemetry_store: TelemetryStore | None = None,
) -> None:
    """Run a single Pipecat voice agent session over SmallWebRTC."""
    overrides = overrides or SessionOverrides()

    transport = SmallWebRTCTransport(
        webrtc_connection=webrtc_connection,
        params=TransportParams(
            audio_in_enabled=True,
            audio_in_sample_rate=settings.audio_in_sample_rate,
            audio_out_enabled=True,
            audio_out_sample_rate=settings.audio_out_sample_rate,
        ),
    )

    await _run_transport_session(
        transport,
        settings,
        overrides,
        transport_name="webrtc",
        telemetry_store=telemetry_store,
    )


async def _run_transport_session(
    transport: BaseTransport,
    settings: Settings,
    overrides: SessionOverrides,
    *,
    transport_name: str = "websocket",
    telemetry_store: TelemetryStore | None = None,
) -> None:
    """Shared Pipecat + Sarvam pipeline runner for WebSocket and WebRTC transports."""
    call_id = f"call_{uuid.uuid4().hex[:12]}"
    call_started_mono = time.monotonic()
    end_reason = "completed"

    stt, llm, tts = build_sarvam_services(settings, overrides)

    def _on_agent_end_call(reason: str) -> None:
        nonlocal end_reason
        end_reason = reason
        if telemetry_store is not None:
            telemetry_store.record_event(
                call_id=call_id,
                event_type="call_ended_by_agent",
                message=f"Agent disconnected call ({reason})",
                metadata={"reason": reason},
            )

    def _on_agent_escalate(**kwargs) -> dict[str, object]:
        if telemetry_store is None:
            return {
                "escalation_id": f"esc_{uuid.uuid4().hex[:12]}",
                "department": kwargs.get("department", "CUSTOMER_SUPPORT"),
                "resolution_status": "UNRESOLVED",
            }
        if telemetry_observer is not None:
            return telemetry_observer.record_or_upgrade_escalation(
                verified_cif_id=bank_client.cif_id,
                verified_customer_name=bank_client.customer_name,
                **kwargs,
            )
        return telemetry_store.record_escalation(
            call_id=call_id,
            turn_index=None,
            verified_cif_id=bank_client.cif_id,
            verified_customer_name=bank_client.customer_name,
            **kwargs,
        )

    bank_client = BankSessionClient(
        base_url=settings.bank_api_url,
        timeout=settings.bank_api_timeout,
        on_end_call=_on_agent_end_call,
        on_escalate=_on_agent_escalate,
    )
    bank_tools = build_bank_tools()

    _, initial_voice, initial_mode = _initial_tts_settings(settings, overrides)
    telemetry_observer: TelemetryObserver | None = None
    if telemetry_store is not None:
        telemetry_store.record_call_started(
            call_id=call_id,
            transport=transport_name,
            requested_language=overrides.language,
            requested_voice=overrides.voice,
            stt_model=settings.stt_model,
            llm_model=settings.llm_model,
            tts_model=settings.tts_model,
        )
        telemetry_observer = TelemetryObserver(
            store=telemetry_store,
            call_id=call_id,
            initial_tts_mode=initial_mode,
            initial_tts_voice=initial_voice,
        )

    messages: list[dict[str, str]] = [
        {"role": "system", "content": settings.system_prompt},
    ]
    context = LLMContext(messages, tools=bank_tools)
    p = settings.parameters
    start_strategy = (
        MinWordsUserTurnStartStrategy(min_words=p.barge_in_min_words, use_interim=True)
        if p.allow_barge_in and p.barge_in_min_words > 0
        else ExternalUserTurnStartStrategy(enable_interruptions=p.allow_barge_in)
    )

    user_aggregator, assistant_aggregator = LLMContextAggregatorPair(
        context,
        user_params=LLMUserAggregatorParams(
            user_turn_strategies=UserTurnStrategies(
                start=[start_strategy],
                stop=[
                    ExternalUserTurnStopStrategy(
                        timeout=p.turn_stop_timeout,
                        wait_for_transcript=True,
                    )
                ],
            ),
            user_idle_timeout=p.user_idle_timeout,
            user_turn_stop_timeout=p.user_turn_stop_timeout,
        ),
    )

    language_state = LanguageState()
    stages = [transport.input(), stt]
    if _should_auto_switch(settings, overrides):
        _, _, initial_mode = _initial_tts_settings(settings, overrides)
        profiles: dict[DetectedLanguage, VoiceProfile] = {
            "en": VoiceProfile(
                language=settings.tts_language_en,
                voice=overrides.voice or settings.tts_voice_en,
            ),
            "hi": VoiceProfile(
                language=settings.tts_language_hi,
                voice=overrides.voice or settings.tts_voice_hi,
            ),
            "hinglish": VoiceProfile(
                language=settings.tts_language_hinglish,
                voice=overrides.voice or settings.tts_voice_hinglish,
            ),
        }
        stages.extend(
            [
                STTLanguageTracker(language_state),
                user_aggregator,
                llm,
                SpeechSanitizerProcessor(),
                AutoLanguageTTSRouter(
                    tts_service=tts,
                    language_state=language_state,
                    profiles=profiles,
                    initial_mode=initial_mode,
                    on_language_switched=(
                        telemetry_observer.set_language_profile
                        if telemetry_observer is not None
                        else None
                    ),
                ),
            ]
        )
    else:
        stages.extend([STTLanguageTracker(language_state), user_aggregator, llm, SpeechSanitizerProcessor()])

    stages.extend([tts, transport.output(), assistant_aggregator])
    pipeline = Pipeline(stages)

    observers = [MetricsLogObserver()]
    if telemetry_observer is not None:
        observers.append(telemetry_observer)

    worker = PipelineWorker(
        pipeline,
        params=PipelineParams(
            audio_in_sample_rate=settings.audio_in_sample_rate,
            audio_out_sample_rate=settings.audio_out_sample_rate,
            enable_metrics=True,
            enable_usage_metrics=True,
            report_only_initial_ttfb=True,
        ),
        app_resources=bank_client,
        observers=observers,
        processor_unusable_policy=ProcessorUnusablePolicy.END,
    )

    runner = WorkerRunner(handle_sigint=False)
    await runner.add_workers(worker)

    greeted = False

    async def trigger_greeting() -> None:
        nonlocal greeted
        if greeted:
            return
        greeted = True
        await worker.queue_frames([TTSSpeakFrame(text=settings.greeting_instruction)])

    if worker.rtvi is not None:

        @worker.rtvi.event_handler("on_client_ready")
        async def on_client_ready(rtvi):
            logger.info("Voice client ready (RTVI handshake complete)")
            if telemetry_store is not None:
                telemetry_store.record_event(
                    call_id=call_id,
                    event_type="client_ready",
                    message="RTVI handshake complete",
                )
            await trigger_greeting()

    @transport.event_handler("on_client_connected")
    async def on_client_connected(transport, client):
        logger.info("Voice client connected")
        if overrides.greet_on_connect:
            await trigger_greeting()

    @stt.event_handler("on_connection_error")
    async def on_stt_connection_error(service, error):
        logger.warning(f"Sarvam realtime STT connection error: {error}")
        if telemetry_store is not None:
            telemetry_store.record_event(
                call_id=call_id,
                event_type="stt_error",
                severity="warning",
                message=str(error),
            )

    @stt.event_handler("on_usable_changed")
    async def on_stt_usable_changed(service, usable):
        nonlocal end_reason
        if not usable:
            logger.error("Sarvam realtime STT gave up reconnecting; ending call")
            end_reason = "stt_unusable"
            if telemetry_store is not None:
                telemetry_store.record_event(
                    call_id=call_id,
                    event_type="stt_unusable",
                    severity="error",
                    message="Sarvam realtime STT gave up reconnecting",
                )

    idle_nudges = 0
    nudge_messages = (
        p.idle_nudge_1_message,
        p.idle_nudge_2_message,
        p.idle_nudge_3_message,
    )

    @user_aggregator.event_handler("on_user_turn_stopped")
    async def on_user_turn_stopped(aggregator, strategy, message: UserTurnStoppedMessage):
        if telemetry_observer is not None:
            lang_val = (
                language_state.last_stt_language.value
                if language_state.last_stt_language is not None
                else None
            )
            telemetry_observer.record_user_turn(message.content, lang_val)

    @assistant_aggregator.event_handler("on_assistant_turn_stopped")
    async def on_assistant_turn_stopped(aggregator, message: AssistantTurnStoppedMessage):
        if telemetry_observer is not None:
            telemetry_observer.flush_assistant_turn(
                message.content, interrupted=message.interrupted
            )

    @user_aggregator.event_handler("on_user_turn_idle")
    async def on_user_turn_idle(aggregator):
        nonlocal idle_nudges, end_reason
        if idle_nudges < len(nudge_messages):
            msg = nudge_messages[idle_nudges]
            idle_nudges += 1
            logger.info(f"Caller idle; sending nudge {idle_nudges}/{len(nudge_messages)}")
            if telemetry_store is not None:
                telemetry_store.record_event(
                    call_id=call_id,
                    event_type="idle_nudge",
                    message=f"Idle nudge {idle_nudges}/{len(nudge_messages)}",
                    metadata={"nudge": idle_nudges},
                )
            await worker.queue_frames([TTSSpeakFrame(text=msg)])
            if idle_nudges == len(nudge_messages) and p.hangup_after_unanswered_nudges:
                end_reason = "idle_hangup"
                await runner.cancel()

    @transport.event_handler("on_client_disconnected")
    async def on_client_disconnected(transport, client):
        nonlocal end_reason
        logger.info("Voice client disconnected")
        if end_reason == "completed":
            end_reason = "client_disconnected"
        await runner.cancel()

    @transport.event_handler("on_session_timeout")
    async def on_session_timeout(transport, client):
        nonlocal end_reason
        logger.warning("Voice session timed out")
        end_reason = "session_timeout"
        await runner.cancel()

    try:
        await runner.run()
    except Exception:
        end_reason = "error"
        raise
    finally:
        if telemetry_observer is not None:
            telemetry_observer.flush_pending_if_any()
        if telemetry_store is not None:
            telemetry_store.record_call_ended(
                call_id=call_id,
                duration_s=time.monotonic() - call_started_mono,
                end_reason=end_reason,
                barge_in_count=(
                    telemetry_observer.barge_in_count
                    if telemetry_observer is not None
                    else 0
                ),
            )
        await bank_client.aclose()
