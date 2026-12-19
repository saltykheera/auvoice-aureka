"""FastAPI application exposing ``/health`` and ``/voice`` endpoints."""

from __future__ import annotations

from contextlib import asynccontextmanager
from typing import Literal

from aiortc import RTCIceServer
from fastapi import BackgroundTasks, FastAPI, HTTPException, Query, WebSocket, WebSocketDisconnect
from fastapi.middleware.cors import CORSMiddleware
from loguru import logger
from pipecat.transports.smallwebrtc.request_handler import (
    SmallWebRTCPatchRequest,
    SmallWebRTCRequest,
    SmallWebRTCRequestHandler,
)
from pipecat.utils.security.allowed_origins import is_origin_allowed

from app.audit_routes import audit_router
from app.config import Settings, get_settings
from app.pipeline import SessionOverrides, run_voice_session, run_webrtc_session
from app.telemetry import TelemetryStore


def create_app(settings: Settings | None = None) -> FastAPI:
    """Create and configure the FastAPI voice agent application."""
    resolved_settings = settings or get_settings()
    telemetry_store = TelemetryStore(resolved_settings.telemetry_db_path)

    @asynccontextmanager
    async def lifespan(application: FastAPI):
        await telemetry_store.start()
        try:
            yield
        finally:
            await telemetry_store.close()

    application = FastAPI(
        title="Sarvam Pipecat Voice Agent API",
        version="0.1.0",
        description="Low-latency real-time voice agent server powered by FastAPI, Pipecat, and Sarvam AI.",
        lifespan=lifespan,
    )
    application.state.settings = resolved_settings
    application.state.telemetry_store = telemetry_store
    webrtc_handler = SmallWebRTCRequestHandler(
        ice_servers=[RTCIceServer(urls="stun:stun.l.google.com:19302")]
    )
    application.state.webrtc_handler = webrtc_handler
    application.include_router(audit_router)

    application.add_middleware(
        CORSMiddleware,
        allow_origins=resolved_settings.allowed_origins,
        allow_credentials=True,
        allow_methods=["*"],
        allow_headers=["*"],
    )

    @application.get("/health")
    async def health() -> dict[str, object]:
        """Liveness and configuration readiness endpoint."""
        cfg: Settings = application.state.settings
        return {
            "status": "ok",
            "service": "voice-agent",
            "orchestrator": "pipecat",
            "provider": "sarvam",
            "api_key_configured": bool(cfg.sarvam_api_key),
            "languages": list(cfg.supported_languages),
            "auto_switch_language": cfg.auto_switch_language,
            "transports": ["websocket", "webrtc"],
            "models": {
                "stt": cfg.stt_model,
                "llm": cfg.llm_model,
                "tts": cfg.tts_model,
            },
            "audio": {
                "input_sample_rate": cfg.audio_in_sample_rate,
                "output_sample_rate": cfg.audio_out_sample_rate,
            },
        }

    @application.websocket("/voice")
    async def voice_endpoint(
        websocket: WebSocket,
        language: str | None = Query(default=None),
        voice: str | None = Query(default=None),
        mode: Literal["transcribe", "translate"] | None = Query(default=None),
        auto_switch_language: bool | None = Query(default=None),
        greet_on_connect: bool = Query(default=False),
    ) -> None:
        """Bi-directional real-time voice agent WebSocket endpoint (Protobuf + RTVI)."""
        cfg: Settings = application.state.settings

        if cfg.ws_allowed_origins:
            origin = websocket.headers.get("origin", "")
            if not is_origin_allowed(origin, cfg.ws_allowed_origins):
                logger.warning(f"Rejected WebSocket connection from origin '{origin}'")
                await websocket.close(code=1008, reason="Origin not allowed")
                return

        if not cfg.sarvam_api_key:
            logger.error("Rejected /voice connection: SARVAM_API_KEY is not configured")
            await websocket.close(code=1011, reason="SARVAM_API_KEY is not configured")
            return

        await websocket.accept()
        overrides = SessionOverrides(
            language=language,
            voice=voice,
            mode=mode,
            auto_switch_language=auto_switch_language,
            greet_on_connect=greet_on_connect,
        )

        try:
            await run_voice_session(
                websocket,
                cfg,
                overrides,
                telemetry_store=application.state.telemetry_store,
            )
        except WebSocketDisconnect:
            logger.info("Client closed /voice WebSocket")
        except Exception as exc:
            logger.exception(f"Unhandled error in /voice session: {exc}")
            try:
                await websocket.close(code=1011, reason="Internal voice pipeline error")
            except Exception:
                pass

    @application.post("/offer")
    async def webrtc_offer(
        request: SmallWebRTCRequest,
        background_tasks: BackgroundTasks,
        language: str | None = Query(default=None),
        voice: str | None = Query(default=None),
        mode: Literal["transcribe", "translate"] | None = Query(default=None),
        auto_switch_language: bool | None = Query(default=None),
        greet_on_connect: bool = Query(default=False),
    ):
        """WebRTC SDP offer endpoint for SmallWebRTCTransport."""
        cfg: Settings = application.state.settings
        if not cfg.sarvam_api_key:
            raise HTTPException(status_code=503, detail="SARVAM_API_KEY is not configured")

        overrides = SessionOverrides(
            language=language,
            voice=voice,
            mode=mode,
            auto_switch_language=auto_switch_language,
            greet_on_connect=greet_on_connect,
        )

        async def on_webrtc_connection(connection) -> None:
            background_tasks.add_task(
                run_webrtc_session,
                connection,
                cfg,
                overrides,
                telemetry_store=application.state.telemetry_store,
            )

        return await webrtc_handler.handle_web_request(
            request=request,
            webrtc_connection_callback=on_webrtc_connection,
        )

    @application.patch("/offer")
    async def webrtc_ice_patch(request: SmallWebRTCPatchRequest):
        """Trickle ICE candidate endpoint for SmallWebRTCTransport."""
        await webrtc_handler.handle_patch_request(request)
        return {"status": "ok"}

    return application


app = create_app()


if __name__ == "__main__":
    import uvicorn

    cfg = get_settings()
    uvicorn.run("app.main:app", host=cfg.host, port=cfg.port, reload=False)
