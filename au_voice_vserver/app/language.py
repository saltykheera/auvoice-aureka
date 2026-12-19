"""Language detection and automatic TTS language/voice routing for English, Hindi, and Hinglish."""

from __future__ import annotations

import re
from collections.abc import Callable
from dataclasses import dataclass
from typing import Literal

from loguru import logger
from pipecat.frames.frames import (
    CancelFrame,
    EndFrame,
    Frame,
    InterimTranscriptionFrame,
    InterruptionFrame,
    LLMFullResponseEndFrame,
    LLMFullResponseStartFrame,
    LLMTextFrame,
    TextFrame,
    TranscriptionFrame,
    TTSSpeakFrame,
    TTSUpdateSettingsFrame,
)
from pipecat.processors.frame_processor import FrameDirection, FrameProcessor
from pipecat.services.sarvam.tts import SarvamTTSService
from pipecat.transcriptions.language import Language

DetectedLanguage = Literal["en", "hi", "hinglish"]

_DEVANAGARI_RE = re.compile(r"[\u0900-\u097F]")
_LATIN_RE = re.compile(r"[A-Za-z]")
_TEN_DIGIT_RE = re.compile(r"\b10[-\s]?digit\b", re.IGNORECASE)
_THREE_IN_ONE_RE = re.compile(r"\b3[-\s]?in[-\s]?1\b", re.IGNORECASE)
_MD_SYMBOLS_RE = re.compile(r"[*#`]+")


def sanitize_speech_text(text: str) -> str:
    """Normalize pronunciation traps (like '10-digit') and strip markdown symbols for TTS."""
    cleaned = _TEN_DIGIT_RE.sub("ten digit", text)
    cleaned = _THREE_IN_ONE_RE.sub("three in one", cleaned)
    cleaned = _MD_SYMBOLS_RE.sub("", cleaned)
    return cleaned


class SpeechSanitizerProcessor(FrameProcessor):
    """Strips Markdown tables and fixes TTS spelling traps before synthesis.

    Because ``RTVIObserver`` observes ``LLMTextFrame`` directly from ``llm``, the
    Next.js UI still receives the full Markdown table while TTS speaks only the
    simplified summary.
    """

    def __init__(self, **kwargs):
        super().__init__(**kwargs)
        self._line_buf = ""
        self._skipping_table_line = False

    def _reset(self) -> None:
        self._line_buf = ""
        self._skipping_table_line = False

    async def _emit_text(self, text: str, *, skip_tts: bool = False) -> None:
        if skip_tts:
            frame = LLMTextFrame(text=text)
            frame.skip_tts = True
            await self.push_frame(frame)
            return
        sanitized = sanitize_speech_text(text)
        if sanitized:
            await self.push_frame(LLMTextFrame(text=sanitized))

    async def _consume_chunk(self, chunk: str) -> None:
        for part in chunk.splitlines(keepends=True):
            if self._skipping_table_line:
                await self._emit_text(part, skip_tts=True)
                if part.endswith("\n"):
                    self._skipping_table_line = False
                continue

            self._line_buf += part
            stripped = self._line_buf.lstrip()
            if not stripped:
                continue

            if stripped.startswith("|"):
                buf = self._line_buf
                self._line_buf = ""
                await self._emit_text(buf, skip_tts=True)
                if not part.endswith("\n"):
                    self._skipping_table_line = True
                continue

            # Hold briefly only if line end might still complete a hyphenated pattern like "10-" / "3-in-".
            if part.endswith("\n"):
                to_emit = self._line_buf
                self._line_buf = ""
                await self._emit_text(to_emit)
            elif len(self._line_buf) >= 16 and not self._line_buf.endswith(("-", "10", "3", "3-in")):
                last_space = self._line_buf.rfind(" ")
                if last_space > 0:
                    to_emit = self._line_buf[: last_space + 1]
                    self._line_buf = self._line_buf[last_space + 1 :]
                    await self._emit_text(to_emit)

    async def process_frame(self, frame: Frame, direction: FrameDirection):
        await super().process_frame(frame, direction)

        if direction != FrameDirection.DOWNSTREAM:
            await self.push_frame(frame, direction)
            return

        if isinstance(frame, (InterruptionFrame, CancelFrame, EndFrame)):
            self._reset()
            await self.push_frame(frame, direction)
            return

        if isinstance(frame, LLMFullResponseStartFrame):
            self._reset()
            await self.push_frame(frame, direction)
            return

        if isinstance(frame, LLMFullResponseEndFrame):
            if self._line_buf:
                leftover = self._line_buf
                is_table = self._skipping_table_line or leftover.lstrip().startswith("|")
                self._reset()
                await self._emit_text(leftover, skip_tts=is_table)
            else:
                self._reset()
            await self.push_frame(frame, direction)
            return

        if isinstance(frame, TTSSpeakFrame):
            if getattr(frame, "skip_tts", False):
                await self.push_frame(frame, direction)
                return
            sanitized = sanitize_speech_text(frame.text)
            if sanitized:
                out = TTSSpeakFrame(
                    text=sanitized,
                    append_to_context=frame.append_to_context,
                    text_type=frame.text_type,
                )
                out.interruptible = frame.interruptible
                await self.push_frame(out, direction)
            return

        if (
            isinstance(frame, TextFrame)
            and not isinstance(frame, (InterimTranscriptionFrame, TranscriptionFrame))
            and not frame.skip_tts
        ):
            await self._consume_chunk(frame.text)
            return

        await self.push_frame(frame, direction)
_HINGLISH_MARKERS_RE = re.compile(
    r"\b("
    r"haan|nahi|nahin|kya|hai|hain|hoon|hu|mujhe|aap|aapka|aapko|aapse|"
    r"kaise|kaisa|kaisi|karna|karo|karte|karti|theek|thik|acha|accha|achha|"
    r"yaar|bhaiya|dost|main|hum|tum|kal|aaj|abhi|kyun|kyunki|lekin|aur|bhi|"
    r"toh|mein|namaste|shukriya|dhanyavaad|kripya|batao|bataiye|chahiye|"
    r"samjha|samjhe|bilkul|zaroor|kuch|sab|koi|iska|uska|mera|tera|hamara|"
    r"tumhara|raha|rahi|rahe|gaya|gayi|dena|lena|bolna|bolo|sakta|sakti"
    r")\b",
    re.IGNORECASE,
)


def detect_text_language(
    text: str, stt_language: Language | None = None
) -> DetectedLanguage:
    """Classify response text as English (``en``), Hindi (``hi``), or Hinglish (``hinglish``)."""
    has_devanagari = bool(_DEVANAGARI_RE.search(text))
    has_latin = bool(_LATIN_RE.search(text))

    if has_devanagari and has_latin:
        return "hinglish"
    if has_devanagari:
        return "hi"
    if has_latin:
        if _HINGLISH_MARKERS_RE.search(text):
            return "hinglish"
        return "en"

    if stt_language in (Language.HI, Language.HI_IN):
        return "hi"
    return "en"


@dataclass
class LanguageState:
    """Shared per-session state updated by STT and read by the TTS language router."""

    last_stt_language: Language | None = None
    last_user_text: str = ""


@dataclass(frozen=True)
class VoiceProfile:
    """Target Sarvam TTS language code and speaker persona ID."""

    language: str
    voice: str


class STTLanguageTracker(FrameProcessor):
    """Records the most recent user transcription language without delaying frames."""

    def __init__(self, state: LanguageState, **kwargs):
        super().__init__(**kwargs)
        self._state = state

    async def process_frame(self, frame: Frame, direction: FrameDirection):
        await super().process_frame(frame, direction)
        if isinstance(frame, TranscriptionFrame):
            if frame.language is not None:
                self._state.last_stt_language = frame.language
            if frame.text:
                self._state.last_user_text = frame.text
        await self.push_frame(frame, direction)


class AutoLanguageTTSRouter(FrameProcessor):
    """Dynamically switches Sarvam TTS language and voice across English, Hindi, and Hinglish.

    Buffers only the initial ``decision_chars`` of an LLM turn (below Sarvam TTS's
    30-character ``min_buffer_size``, adding no extra TTFA latency) to detect the
    reply language and emit a ``TTSUpdateSettingsFrame`` before synthesis begins.
    """

    def __init__(
        self,
        *,
        tts_service: SarvamTTSService,
        language_state: LanguageState,
        profiles: dict[DetectedLanguage, VoiceProfile],
        initial_mode: DetectedLanguage = "en",
        decision_chars: int = 24,
        on_language_switched: Callable[[str, str], None] | None = None,
        **kwargs,
    ):
        super().__init__(**kwargs)
        self._tts = tts_service
        self._state = language_state
        self._profiles = profiles
        self._current_mode: DetectedLanguage = initial_mode
        self._decision_chars = decision_chars
        self._on_language_switched = on_language_switched

        self._in_turn = False
        self._turn_decided = False
        self._pending_start: LLMFullResponseStartFrame | None = None
        self._buffered_frames: list[TextFrame] = []
        self._buffered_text: list[str] = []

    def _reset_turn(self) -> None:
        self._in_turn = False
        self._turn_decided = False
        self._pending_start = None
        self._buffered_frames.clear()
        self._buffered_text.clear()

    async def _switch_tts_if_needed(self, sample_text: str) -> None:
        if not sample_text.strip():
            return
        target_mode = detect_text_language(
            sample_text, stt_language=self._state.last_stt_language
        )

        # If STT detected Hindi and the LLM replied in Latin without clear Hinglish markers yet,
        # keep Hinglish if the user's own utterance had Hinglish markers or Hindi STT.
        if (
            target_mode == "en"
            and self._state.last_stt_language in (Language.HI, Language.HI_IN)
            and _HINGLISH_MARKERS_RE.search(self._state.last_user_text)
        ):
            target_mode = "hinglish"

        if target_mode != self._current_mode:
            prev_profile = self._profiles[self._current_mode]
            next_profile = self._profiles[target_mode]
            self._current_mode = target_mode
            if next_profile != prev_profile:
                if self._on_language_switched is not None:
                    self._on_language_switched(target_mode, next_profile.voice)
                logger.info(
                    f"Auto-switching TTS language: mode={target_mode} "
                    f"language={next_profile.language} voice={next_profile.voice}"
                )
                await self.push_frame(
                    TTSUpdateSettingsFrame(
                        delta=SarvamTTSService.Settings(
                            language=next_profile.language,
                            voice=next_profile.voice,
                        ),
                        service=self._tts,
                    )
                )

    async def _flush_turn_decision(self) -> None:
        if self._turn_decided:
            return
        self._turn_decided = True

        await self._switch_tts_if_needed("".join(self._buffered_text))

        if self._pending_start is not None:
            await self.push_frame(self._pending_start)
            self._pending_start = None

        for buffered in self._buffered_frames:
            await self.push_frame(buffered)
        self._buffered_frames.clear()
        self._buffered_text.clear()

    async def process_frame(self, frame: Frame, direction: FrameDirection):
        await super().process_frame(frame, direction)

        if direction != FrameDirection.DOWNSTREAM:
            await self.push_frame(frame, direction)
            return

        if isinstance(frame, (InterruptionFrame, CancelFrame, EndFrame)):
            self._reset_turn()
            await self.push_frame(frame, direction)
            return

        if isinstance(frame, LLMFullResponseStartFrame):
            if frame.skip_tts:
                await self.push_frame(frame, direction)
                return
            self._reset_turn()
            self._in_turn = True
            self._pending_start = frame
            return

        if isinstance(frame, LLMFullResponseEndFrame):
            if self._in_turn and not self._turn_decided:
                await self._flush_turn_decision()
            self._reset_turn()
            await self.push_frame(frame, direction)
            return

        if (
            not self._in_turn
            and isinstance(frame, TTSSpeakFrame)
            and not getattr(frame, "skip_tts", False)
        ):
            await self._switch_tts_if_needed(frame.text)
            await self.push_frame(frame, direction)
            return

        if (
            self._in_turn
            and not self._turn_decided
            and isinstance(frame, TextFrame)
            and not isinstance(
                frame, (InterimTranscriptionFrame, TranscriptionFrame)
            )
            and not frame.skip_tts
        ):
            self._buffered_frames.append(frame)
            self._buffered_text.append(frame.text)
            joined = "".join(self._buffered_text)
            # Decide immediately once Devanagari appears or enough chars are buffered.
            if _DEVANAGARI_RE.search(joined) or len(joined) >= self._decision_chars:
                await self._flush_turn_decision()
            return

        await self.push_frame(frame, direction)
