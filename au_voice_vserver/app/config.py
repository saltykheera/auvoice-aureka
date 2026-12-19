"""Application configuration loaded from environment variables."""

from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path
from typing import Literal

from dotenv import load_dotenv

from app.parameters import DEFAULT_PARAMETERS, VoiceParameters
from app.prompts import DEFAULT_GREETING, DEFAULT_SYSTEM_PROMPT

BASE_DIR = Path(__file__).resolve().parent.parent


def load_environment() -> None:
    """Load environment variables from ``.env`` with fallback to ``.env.example``.

    Existing process environment variables always take precedence, followed by
    ``.env``, then ``.env.example`` (where ``SARVAM_API_KEY`` may be set).
    """
    env_file = BASE_DIR / ".env"
    example_file = BASE_DIR / ".env.example"
    if env_file.exists():
        load_dotenv(env_file, override=False)
    if example_file.exists():
        load_dotenv(example_file, override=False)


def _env_or_default(name: str, default: str) -> str:
    value = os.getenv(name)
    if value is None:
        return default
    stripped = value.strip()
    return stripped if stripped else default


def _optional_env(name: str) -> str | None:
    value = os.getenv(name)
    if value is None:
        return None
    stripped = value.strip()
    return stripped if stripped else None


def _load_system_prompt() -> str:
    override = _optional_env("SYSTEM_PROMPT")
    if override is not None:
        return override
    instruction_file = BASE_DIR / "Instruction.md"
    if instruction_file.exists():
        content = instruction_file.read_text(encoding="utf-8").strip()
        if content:
            return content
    return (
        "You are a helpful, friendly multilingual voice assistant fluent in English, "
        "Hindi, and Hinglish (mixed Hindi and English). "
        "Always mirror the user's language and code-switching style automatically: "
        "if the user speaks English, reply in English; if they speak Hindi, reply in Hindi; "
        "if they speak Hinglish, reply naturally in Hinglish. "
        "Keep your responses concise, natural, and conversational for spoken audio. "
        "Avoid markdown, bullet lists, or special formatting."
    )
def _bool_env(name: str, default: bool) -> bool:
    raw = _optional_env(name)
    if raw is None:
        return default
    return raw.lower() in ("1", "true", "yes", "on")


def _parse_origins(raw: str) -> list[str]:
    if not raw or raw.strip() == "*":
        return ["*"]
    return [origin.strip() for origin in raw.split(",") if origin.strip()]


@dataclass(frozen=True)
class Settings:
    """Runtime settings for the FastAPI voice agent server."""

    sarvam_api_key: str | None
    supported_languages: tuple[str, ...]
    auto_switch_language: bool
    stt_model: str
    stt_language: str | None
    stt_mode: Literal["transcribe", "translate"]
    stt_stream_type: Literal["fast", "balanced", "simulated"]
    llm_model: str
    llm_reasoning_effort: Literal["none", "low", "medium", "high", "max"] | None
    tts_model: str
    tts_voice: str
    tts_language: str
    tts_voice_en: str
    tts_language_en: str
    tts_voice_hi: str
    tts_language_hi: str
    tts_voice_hinglish: str
    tts_language_hinglish: str
    tts_pace: float
    tts_min_buffer_size: int
    system_prompt: str
    greeting_instruction: str
    allowed_origins: list[str]
    ws_allowed_origins: list[str]
    audio_in_sample_rate: int
    audio_out_sample_rate: int
    vad_stop_secs: float
    bank_api_url: str
    bank_api_timeout: float
    telemetry_db_path: str
    audit_api_key: str | None
    parameters: VoiceParameters
    host: str
    port: int


def get_settings() -> Settings:
    """Build ``Settings`` from the current environment."""
    load_environment()

    stt_mode = _env_or_default("STT_MODE", "transcribe")
    if stt_mode not in ("transcribe", "translate"):
        stt_mode = "transcribe"

    stt_stream_type = _env_or_default("STT_STREAM_TYPE", "fast")
    if stt_stream_type not in ("fast", "balanced", "simulated"):
        stt_stream_type = "fast"

    llm_model = _env_or_default("LLM_MODEL", "sarvam-105b-conversations")
    raw_reasoning = _optional_env("LLM_REASONING_EFFORT")
    reasoning_effort: Literal["none", "low", "medium", "high", "max"] | None = None
    if raw_reasoning in ("none", "low", "medium", "high", "max"):
        reasoning_effort = raw_reasoning  # type: ignore[assignment]
    elif llm_model in ("sarvam-105b", "deepseekv4.1-flash", "gemma4"):
        # Disable internal reasoning on /v2 models by default for lowest turn latency.
        reasoning_effort = "none"

    ws_origins_raw = _optional_env("PIPECAT_ALLOWED_ORIGINS")
    ws_allowed_origins = (
        [o.strip() for o in ws_origins_raw.split(",") if o.strip()]
        if ws_origins_raw
        else []
    )

    tts_voice_en = _env_or_default(
        "TTS_VOICE_EN", _env_or_default("TTS_VOICE", "shubh_enhi_banking")
    )
    tts_language_en = _env_or_default("TTS_LANGUAGE_EN", _env_or_default("TTS_LANGUAGE", "en-IN"))

    return Settings(
        sarvam_api_key=_optional_env("SARVAM_API_KEY"),
        supported_languages=("en-IN", "hi-IN", "hinglish"),
        auto_switch_language=_bool_env("AUTO_SWITCH_LANGUAGE", True),
        stt_model=_env_or_default("STT_MODEL", "saaras:v4"),
        stt_language=_optional_env("STT_LANGUAGE"),
        stt_mode=stt_mode,  # type: ignore[arg-type]
        stt_stream_type=stt_stream_type,  # type: ignore[arg-type]
        llm_model=llm_model,
        llm_reasoning_effort=reasoning_effort,
        tts_model=_env_or_default("TTS_MODEL", "bulbul:v4-flash"),
        tts_voice=tts_voice_en,
        tts_language=tts_language_en,
        tts_voice_en=tts_voice_en,
        tts_language_en=tts_language_en,
        tts_voice_hi=_env_or_default("TTS_VOICE_HI", "shubh_enhi_banking"),
        tts_language_hi=_env_or_default("TTS_LANGUAGE_HI", "hi-IN"),
        tts_voice_hinglish=_env_or_default("TTS_VOICE_HINGLISH", "shubh_enhi_banking"),
        tts_language_hinglish=_env_or_default("TTS_LANGUAGE_HINGLISH", "hi-IN"),
        tts_pace=float(_env_or_default("TTS_PACE", str(DEFAULT_PARAMETERS.tts_pace))),
        tts_min_buffer_size=int(
            _env_or_default("TTS_MIN_BUFFER_SIZE", str(DEFAULT_PARAMETERS.tts_min_buffer_size))
        ),
        system_prompt=_env_or_default("SYSTEM_PROMPT", DEFAULT_SYSTEM_PROMPT),
        greeting_instruction=_env_or_default(
            "GREETING_INSTRUCTION",
            DEFAULT_GREETING,
        ),
        allowed_origins=_parse_origins(_env_or_default("ALLOWED_ORIGINS", "*")),
        ws_allowed_origins=ws_allowed_origins,
        audio_in_sample_rate=int(_env_or_default("AUDIO_IN_SAMPLE_RATE", "16000")),
        audio_out_sample_rate=int(_env_or_default("AUDIO_OUT_SAMPLE_RATE", "24000")),
        vad_stop_secs=float(_env_or_default("VAD_STOP_SECS", "0.2")),
        bank_api_url=_env_or_default("BANK_API_URL", "http://localhost:8080"),
        bank_api_timeout=float(_env_or_default("BANK_API_TIMEOUT", "5.0")),
        telemetry_db_path=_env_or_default(
            "TELEMETRY_DB_PATH", str(BASE_DIR / "data" / "telemetry.db")
        ),
        audit_api_key=_optional_env("AUDIT_API_KEY"),
        parameters=DEFAULT_PARAMETERS,
        host=_env_or_default("HOST", "0.0.0.0"),
        port=int(_env_or_default("PORT", "8000")),
    )
