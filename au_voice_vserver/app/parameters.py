"""Centralized voice agent tuning parameters.

Edit the values below (or override via environment variables in `.env`) to tune
latency, turn-taking, barge-in, voice style, and quiet-caller nudges.
"""

from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class VoiceParameters:
    """All tunable latency, speech, and conversation parameters."""

    # --- STT & End-of-Turn Latency (SarvamRealtimeSTTService) ---
    # Server-side end-of-speech silence window in ms (Sarvam default: 1000).
    # Lower (e.g. 400-600) = faster replies; higher = tolerates mid-sentence pauses.
    stt_silence_duration_ms: int | None = 500
    # VAD sensitivity (0.0 - 1.0). Raise to reject background fan/traffic noise.
    stt_threshold: float | None = None
    # Minimum speech duration in ms to count as a turn (rejects clicks/coughs).
    stt_min_speech_duration_ms: int | None = None

    # --- Turn-Taking & Barge-In ---
    # Coalescing delay (seconds) after Sarvam declares speech end (0.1 - 0.5).
    turn_stop_timeout: float = 0.15
    # Safety timeout (seconds) if no stop strategy fires.
    user_turn_stop_timeout: float = 3.0
    # Allow caller to interrupt the agent while it is speaking.
    allow_barge_in: bool = True
    # Minimum words required to interrupt while bot is speaking (0 = instant on speech start).
    barge_in_min_words: int = 0

    # --- TTS Voice & Speed (bulbul:v4-flash) ---
    # Speaking rate: 0.5 - 2.0 (1.15 - 1.25 feels crisp and responsive).
    tts_pace: float = 1.15
    # Voice pitch: -0.5 to 0.5.
    tts_pitch: float = 0.0
    # Voice volume/loudness: 0.1 to 2.5.
    tts_loudness: float = 1.0
    # Minimum characters buffered server-side before first audio byte (min: 30).
    tts_min_buffer_size: int = 30

    # --- LLM ---
    # Lower (0.2 - 0.5) = consistent banking answers; higher = more varied.
    llm_temperature: float | None = 0.3
    # Hard token ceiling per reply (allows concise answers + 5-row tables without monologues).
    llm_max_tokens: int | None = 220

    # --- Quiet-Caller Nudges (seconds of silence after bot finishes speaking) ---
    user_idle_timeout: float = 8.0
    idle_nudge_1_message: str = "Hello? Are you still there?"
    idle_nudge_2_message: str = "I am here whenever you are ready. Just tell me how I can help."
    idle_nudge_3_message: str = (
        "I did not hear anything, so I will end the call now. "
        "Please call AU Bank again any time. Thank you."
    )
    hangup_after_unanswered_nudges: bool = True


DEFAULT_PARAMETERS = VoiceParameters()
