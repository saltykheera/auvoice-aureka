"""Read-only REST APIs exposing SQLite telemetry & audit data for the Next.js dashboard."""

from __future__ import annotations

import secrets

from fastapi import APIRouter, Depends, Header, HTTPException, Query, Request
from pydantic import BaseModel

from app.config import Settings
from app.telemetry import ESCALATION_STATUSES, TelemetryStore


def _require_audit_auth(
    request: Request,
    x_audit_key: str | None = Header(default=None),
    authorization: str | None = Header(default=None),
) -> None:
    """Enforce optional ``AUDIT_API_KEY`` via ``X-Audit-Key`` or Bearer token."""
    settings: Settings = request.app.state.settings
    expected = settings.audit_api_key
    if not expected:
        return

    provided = x_audit_key
    if not provided and authorization and authorization.lower().startswith("bearer "):
        provided = authorization[7:].strip()

    if not provided or not secrets.compare_digest(provided, expected):
        raise HTTPException(status_code=401, detail="Invalid or missing audit API key")


def _get_store(request: Request) -> TelemetryStore:
    return request.app.state.telemetry_store


audit_router = APIRouter(
    prefix="/api/audit",
    tags=["Audit & Telemetry"],
    dependencies=[Depends(_require_audit_auth)],
)


@audit_router.get("/summary")
async def audit_summary(
    request: Request,
    hours: int | None = Query(default=None, ge=1, le=720),
):
    """Aggregate KPIs: active/total calls, p50/p95 latency, language split, tool stats."""
    store = _get_store(request)
    return {"success": True, "data": store.query_summary(hours=hours)}


@audit_router.get("/calls")
async def audit_calls(
    request: Request,
    limit: int = Query(default=50, ge=1, le=200),
    offset: int = Query(default=0, ge=0),
    status: str | None = Query(default=None),
    cif_id: str | None = Query(default=None),
    escalated: bool | None = Query(default=None),
    outcome: str | None = Query(default=None),
):
    """List live (``active``) and completed (``ended``) calls, newest first."""
    store = _get_store(request)
    return {
        "success": True,
        "data": store.query_calls(
            limit=limit,
            offset=offset,
            status=status,
            cif_id=cif_id,
            escalated=escalated,
            outcome=outcome,
        ),
    }


@audit_router.get("/calls/{call_id}")
async def audit_call_detail(request: Request, call_id: str):
    """Fetch full timeline for a single call: metadata, turns, tool calls, events, escalations."""
    store = _get_store(request)
    detail = store.query_call_detail(call_id)
    if detail is None:
        raise HTTPException(status_code=404, detail="Call not found")
    return {"success": True, "data": detail}


@audit_router.get("/tool-calls")
async def audit_tool_calls(
    request: Request,
    limit: int = Query(default=50, ge=1, le=200),
    tool_name: str | None = Query(default=None),
    success: bool | None = Query(default=None),
):
    """Recent tool invocations across all calls for live dashboard monitoring."""
    store = _get_store(request)
    return {
        "success": True,
        "data": store.query_tool_calls(limit=limit, tool_name=tool_name, success=success),
    }


@audit_router.get("/escalations")
async def audit_escalations(
    request: Request,
    limit: int = Query(default=50, ge=1, le=200),
    offset: int = Query(default=0, ge=0),
    status: str | None = Query(default=None),
    department: str | None = Query(default=None),
    reason_category: str | None = Query(default=None),
    urgency: str | None = Query(default=None),
    hours: int | None = Query(default=None, ge=1, le=720),
):
    """List human escalation / unresolved query records, prioritized by status & urgency."""
    if status and status.strip().upper() not in ESCALATION_STATUSES:
        raise HTTPException(
            status_code=400,
            detail="status must be one of UNRESOLVED, IN_PROGRESS, RESOLVED",
        )
    store = _get_store(request)
    await store.flush()
    return {
        "success": True,
        "data": store.query_escalations(
            limit=limit,
            offset=offset,
            resolution_status=status,
            department=department,
            reason_category=reason_category,
            urgency=urgency,
            hours=hours,
        ),
    }


class EscalationUpdateRequest(BaseModel):
    """Payload to update resolution status on an escalation record."""

    resolution_status: str
    resolution_notes: str | None = None
    resolved_by: str | None = None


@audit_router.patch("/escalations/{escalation_id}")
async def audit_update_escalation(
    request: Request,
    escalation_id: str,
    payload: EscalationUpdateRequest,
):
    """Mark an unresolved escalation as IN_PROGRESS or RESOLVED from the dashboard."""
    store = _get_store(request)
    await store.flush()
    try:
        updated = store.update_escalation_status(
            escalation_id,
            resolution_status=payload.resolution_status,
            resolution_notes=payload.resolution_notes,
            resolved_by=payload.resolved_by,
        )
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc

    if updated is None:
        raise HTTPException(status_code=404, detail="Escalation not found")
    return {"success": True, "data": updated}


@audit_router.get("/analytics")
async def audit_analytics(
    request: Request,
    hours: int | None = Query(default=None, ge=1, le=720),
    limit: int = Query(default=20, ge=1, le=100),
):
    """Reporting analytics: unresolved needs breakdown, high-friction journeys, and tool hotspots."""
    store = _get_store(request)
    await store.flush()
    return {
        "success": True,
        "data": store.query_analytics(hours=hours, limit=limit),
    }
