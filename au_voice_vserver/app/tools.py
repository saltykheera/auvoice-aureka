"""Pipecat function-calling tool schemas and handlers for AU Bank Mock Bank API."""

from __future__ import annotations

import uuid
from typing import Any

from loguru import logger
from pipecat.adapters.llm.schemas.function_schema import FunctionSchema
from pipecat.adapters.llm.schemas.tools_schema import ToolsSchema
from pipecat.frames.frames import EndFrame, TTSSpeakFrame
from pipecat.services.llm_service import FunctionCallParams, FunctionCallResultProperties

from app.assets_tools import build_assets_tools
from app.bank_client import BankSessionClient
from app.kb_tools import build_kb_tools
from app.rates_tools import build_rate_schemas
from app.wealth_tools import build_wealth_tools


def _client_from_params(params: FunctionCallParams) -> BankSessionClient:
    client = params.app_resources
    if not isinstance(client, BankSessionClient):
        raise RuntimeError("BankSessionClient not attached to PipelineWorker.app_resources")
    return client


async def _handle_verify_customer(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    args = params.arguments
    customer_name = str(args.get("customer_name", ""))
    mobile_no = str(args.get("mobile_no", ""))
    logger.info(f"Tool verify_customer called for {customer_name!r}")
    result = await client.verify_customer(customer_name=customer_name, mobile_no=mobile_no)
    await params.result_callback(result)


async def _handle_get_accounts(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    logger.info("Tool get_accounts called")
    await params.result_callback(await client.get_accounts())


async def _handle_get_account_transactions(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    args = params.arguments
    account_last4 = str(args.get("account_last4", ""))
    limit = int(args.get("limit", 5))
    txn_type = args.get("type")
    logger.info(f"Tool get_account_transactions called (last4={account_last4}, limit={limit})")
    result = await client.get_account_transactions(
        account_last4=account_last4,
        limit=limit,
        txn_type=str(txn_type) if txn_type else None,
    )
    await params.result_callback(result)


async def _handle_get_transactions(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    args = params.arguments
    limit = int(args.get("limit", 5))
    txn_type = args.get("type")
    logger.info(f"Tool get_transactions called (limit={limit})")
    result = await client.get_transactions(
        limit=limit,
        txn_type=str(txn_type) if txn_type else None,
    )
    await params.result_callback(result)


async def _handle_get_cards(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    logger.info("Tool get_cards called")
    await params.result_callback(await client.get_cards())


async def _handle_get_fd(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    logger.info("Tool get_fd called")
    await params.result_callback(await client.get_fd())


async def _handle_get_loans(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    logger.info("Tool get_loans called")
    await params.result_callback(await client.get_loans())


async def _handle_update_debit_card_controls(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    args = params.arguments
    logger.info(f"Tool update_debit_card_controls called (confirmed={args.get('confirmed')})")
    result = await client.update_debit_card_controls(
        confirmed=bool(args.get("confirmed", False)),
        card_last4=str(args["card_last4"]) if args.get("card_last4") else None,
        ecom_enabled=args.get("ecom_enabled"),
        pos_enabled=args.get("pos_enabled"),
        atm_enabled=args.get("atm_enabled"),
    )
    await params.result_callback(result)


def _make_card_action_handler(card_kind: str, action: str):
    async def _handler(params: FunctionCallParams) -> None:
        client = _client_from_params(params)
        args: dict[str, Any] = dict(params.arguments)
        logger.info(
            f"Tool {action}_{card_kind} called "
            f"(block_type={args.get('block_type')}, confirmed={args.get('confirmed')})"
        )
        result = await client.card_action(
            card_kind=card_kind,
            action=action,
            confirmed=bool(args.get("confirmed", False)),
            block_type=str(args["block_type"]) if args.get("block_type") else None,
            card_last4=str(args["card_last4"]) if args.get("card_last4") else None,
        )
        await params.result_callback(result)

    return _handler


async def _handle_end_call(params: FunctionCallParams) -> None:
    """Speak a brief closing message and gracefully disconnect the call once confirmed."""
    client = _client_from_params(params)
    args = params.arguments
    confirmed = bool(args.get("confirmed", False))
    reason = str(args.get("reason") or "customer_satisfied").strip() or "customer_satisfied"

    if not confirmed:
        logger.info(f"Tool end_call blocked awaiting confirmation (reason={reason!r})")
        await params.result_callback(
            {
                "success": False,
                "status": "confirmation_required",
                "error": (
                    "Caller has not confirmed ending the call yet. Ask briefly if they "
                    "need help with anything else before disconnecting."
                ),
            }
        )
        return

    farewell = (
        str(args.get("farewell_message") or "").strip()
        or "Thank you for calling AU Bank. Have a great day!"
    )
    logger.info(f"Tool end_call confirmed (reason={reason!r})")

    async def _after_context_updated() -> None:
        if client.on_end_call is not None:
            client.on_end_call(reason)
        speak_frame = TTSSpeakFrame(text=farewell)
        speak_frame.interruptible = False
        if params.pipeline_worker is not None:
            await params.pipeline_worker.queue_frames(
                [speak_frame, EndFrame(reason=reason)]
            )

    await params.result_callback(
        {
            "success": True,
            "status": "disconnecting",
            "reason": reason,
            "farewell_message": farewell,
        },
        properties=FunctionCallResultProperties(
            run_llm=False,
            on_context_updated=_after_context_updated,
        ),
    )


async def _handle_escalate_to_human(params: FunctionCallParams) -> None:
    """Log an unresolved query and human-team escalation with context summary."""
    client = _client_from_params(params)
    args = params.arguments
    department = str(args.get("department") or "CUSTOMER_SUPPORT").strip().upper()
    reason_category = str(args.get("reason_category") or "UNSUPPORTED_REQUEST").strip().upper()
    urgency = str(args.get("urgency") or "NORMAL").strip().upper()
    recognized_intent = (
        str(args["recognized_intent"]).strip() if args.get("recognized_intent") else None
    )
    unresolved_query = str(args.get("unresolved_query") or "").strip()
    context_summary = str(args.get("context_summary") or "").strip()
    caller_confirmed = bool(args.get("caller_confirmed", False))
    disconnect_after = bool(args.get("disconnect_after", False)) and caller_confirmed

    if not unresolved_query or not context_summary:
        await params.result_callback(
            {
                "success": False,
                "error": "Both unresolved_query and context_summary are required to log escalation.",
            }
        )
        return

    logger.info(
        f"Tool escalate_to_human called (dept={department}, reason={reason_category}, "
        f"confirmed={caller_confirmed}, disconnect_after={disconnect_after})"
    )

    if client.on_escalate is not None:
        record = client.on_escalate(
            department=department,
            reason_category=reason_category,
            urgency=urgency,
            recognized_intent=recognized_intent,
            unresolved_query=unresolved_query,
            context_summary=context_summary,
            caller_confirmed=caller_confirmed,
        )
    else:
        record = {
            "escalation_id": f"esc_{uuid.uuid4().hex[:12]}",
            "department": department,
            "reason_category": reason_category,
            "urgency": urgency,
            "resolution_status": "UNRESOLVED",
        }

    payload = {
        "success": True,
        "status": "ESCALATED_UNRESOLVED",
        "data": record,
    }

    if disconnect_after:
        farewell = (
            str(args.get("farewell_message") or "").strip()
            or f"I have logged your request and summary for our {department.replace('_', ' ').title()} team. Have a good day."
        )

        async def _after_context_updated() -> None:
            if client.on_end_call is not None:
                client.on_end_call("human_transfer_agreed")
            speak_frame = TTSSpeakFrame(text=farewell)
            speak_frame.interruptible = False
            if params.pipeline_worker is not None:
                await params.pipeline_worker.queue_frames(
                    [speak_frame, EndFrame(reason="human_transfer_agreed")]
                )

        await params.result_callback(
            payload,
            properties=FunctionCallResultProperties(
                run_llm=False,
                on_context_updated=_after_context_updated,
            ),
        )
        return

    await params.result_callback(payload)


def build_bank_tools() -> ToolsSchema:
    """Build the Pipecat ``ToolsSchema`` with all AU Bank tools and handlers."""
    schemas = [
        FunctionSchema(
            name="verify_customer",
            description=(
                "Verify the caller using their full name and registered 10-digit mobile "
                "number. Must succeed before accessing or speaking any account details."
            ),
            properties={
                "customer_name": {
                    "type": "string",
                    "description": "Caller's full name (e.g. Anjali Sharma)",
                },
                "mobile_no": {
                    "type": "string",
                    "description": "Caller's 10-digit registered mobile number",
                },
            },
            required=["customer_name", "mobile_no"],
            handler=_handle_verify_customer,
        ),
        FunctionSchema(
            name="get_accounts",
            description="Fetch fresh savings account balances for the verified caller.",
            properties={},
            required=[],
            handler=_handle_get_accounts,
        ),
        FunctionSchema(
            name="get_account_transactions",
            description="Fetch recent transactions for a specific savings account using its last 4 digits.",
            properties={
                "account_last4": {
                    "type": "string",
                    "description": "Last 4 digits of the savings account (e.g. 0008)",
                },
                "limit": {
                    "type": "integer",
                    "minimum": 1,
                    "maximum": 50,
                    "default": 5,
                },
                "type": {
                    "type": "string",
                    "enum": ["CREDIT", "DEBIT"],
                },
            },
            required=["account_last4"],
            handler=_handle_get_account_transactions,
        ),
        FunctionSchema(
            name="get_transactions",
            description="Fetch recent transactions across all savings accounts for the verified caller.",
            properties={
                "limit": {
                    "type": "integer",
                    "minimum": 1,
                    "maximum": 50,
                    "default": 5,
                },
                "type": {
                    "type": "string",
                    "enum": ["CREDIT", "DEBIT"],
                },
            },
            required=[],
            handler=_handle_get_transactions,
        ),
        FunctionSchema(
            name="get_cards",
            description="Fetch fresh debit and credit card statuses and ECOM/POS/ATM channel controls.",
            properties={},
            required=[],
            handler=_handle_get_cards,
        ),
        FunctionSchema(
            name="get_fd",
            description="Fetch Fixed Deposit details for the verified caller.",
            properties={},
            required=[],
            handler=_handle_get_fd,
        ),
        FunctionSchema(
            name="get_loans",
            description="Fetch Loan and EMI details for the verified caller.",
            properties={},
            required=[],
            handler=_handle_get_loans,
        ),
        FunctionSchema(
            name="update_debit_card_controls",
            description=(
                "Enable or disable debit card ECOM, POS, or ATM channels. "
                "Only call with confirmed=true after explicit caller confirmation."
            ),
            properties={
                "card_last4": {"type": "string"},
                "ecom_enabled": {"type": "boolean"},
                "pos_enabled": {"type": "boolean"},
                "atm_enabled": {"type": "boolean"},
                "confirmed": {"type": "boolean"},
            },
            required=["confirmed"],
            handler=_handle_update_debit_card_controls,
        ),
        FunctionSchema(
            name="block_debit_card",
            description=(
                "Block the customer's debit card temporarily or permanently. "
                "Warn if PERMANENT. Only call with confirmed=true after explicit confirmation."
            ),
            properties={
                "card_last4": {"type": "string"},
                "block_type": {"type": "string", "enum": ["TEMPORARY", "PERMANENT"]},
                "confirmed": {"type": "boolean"},
            },
            required=["block_type", "confirmed"],
            handler=_make_card_action_handler("debit-cards", "block"),
        ),
        FunctionSchema(
            name="unblock_debit_card",
            description=(
                "Unblock a temporarily blocked debit card. Fails with 409 if permanently blocked. "
                "Only call with confirmed=true after explicit confirmation."
            ),
            properties={
                "card_last4": {"type": "string"},
                "confirmed": {"type": "boolean"},
            },
            required=["confirmed"],
            handler=_make_card_action_handler("debit-cards", "unblock"),
        ),
        FunctionSchema(
            name="block_credit_card",
            description=(
                "Block the customer's credit card temporarily or permanently. "
                "Warn if PERMANENT. Only call with confirmed=true after explicit confirmation."
            ),
            properties={
                "card_last4": {"type": "string"},
                "block_type": {"type": "string", "enum": ["TEMPORARY", "PERMANENT"]},
                "confirmed": {"type": "boolean"},
            },
            required=["block_type", "confirmed"],
            handler=_make_card_action_handler("credit-cards", "block"),
        ),
        FunctionSchema(
            name="unblock_credit_card",
            description=(
                "Unblock a temporarily blocked credit card. Fails with 409 if permanently blocked. "
                "Only call with confirmed=true after explicit confirmation."
            ),
            properties={
                "card_last4": {"type": "string"},
                "confirmed": {"type": "boolean"},
            },
            required=["confirmed"],
            handler=_make_card_action_handler("credit-cards", "unblock"),
        ),
        FunctionSchema(
            name="end_call",
            description=(
                "Speak a brief closing goodbye and gracefully disconnect the call once the "
                "caller is satisfied and confirms they have nothing else to ask (or explicitly "
                "says goodbye / asks to hang up). Never call mid-conversation. Set confirmed=true "
                "only after caller confirmation, and put the 1-sentence goodbye in farewell_message."
            ),
            properties={
                "confirmed": {
                    "type": "boolean",
                    "description": "Must be true only after caller confirms they are done or says goodbye.",
                },
                "farewell_message": {
                    "type": "string",
                    "description": "Warm 1-sentence closing message in the caller's language (EN/HI/Hinglish).",
                },
                "reason": {
                    "type": "string",
                    "enum": [
                        "customer_satisfied",
                        "caller_goodbye",
                        "human_transfer_agreed",
                        "caller_declined",
                    ],
                },
            },
            required=["confirmed", "farewell_message"],
            handler=_handle_end_call,
        ),
        FunctionSchema(
            name="escalate_to_human",
            description=(
                "Log an unresolved customer request for human department follow-up with full context "
                "whenever a request is unsupported, sensitive/blocked, complex, missing from KB "
                "(low confidence), or the caller is frustrated or asks for a human agent. "
                "Saves the entry as UNRESOLVED in telemetry for dashboard reporting."
            ),
            properties={
                "department": {
                    "type": "string",
                    "enum": [
                        "CUSTOMER_SUPPORT",
                        "CARDS_TEAM",
                        "LOANS_CREDIT",
                        "ACCOUNTS_KYC",
                        "PAYMENTS_DISPUTES",
                        "WEALTH_INSURANCE",
                        "GRIEVANCE_REDRESSAL",
                    ],
                    "description": "Target AU Bank department for this escalation.",
                },
                "reason_category": {
                    "type": "string",
                    "enum": [
                        "UNSUPPORTED_REQUEST",
                        "SENSITIVE_ACTION",
                        "COMPLEX_CASE",
                        "LOW_CONFIDENCE",
                        "CUSTOMER_FRUSTRATION",
                    ],
                },
                "unresolved_query": {
                    "type": "string",
                    "description": "Clear summary of the caller's exact unresolved query or issue.",
                },
                "context_summary": {
                    "type": "string",
                    "description": "2-3 sentence handoff summary: caller verification status, tools/facts already checked, and needed human action.",
                },
                "recognized_intent": {
                    "type": "string",
                    "description": "Normalized intent label (e.g. 'credit_card_features', 'money_transfer', 'card_reissuance').",
                },
                "urgency": {
                    "type": "string",
                    "enum": ["LOW", "NORMAL", "HIGH", "CRITICAL"],
                    "default": "NORMAL",
                },
                "caller_confirmed": {
                    "type": "boolean",
                    "description": "True if the caller explicitly confirmed escalating/logging this request.",
                    "default": False,
                },
                "disconnect_after": {
                    "type": "boolean",
                    "description": "Set true ONLY when caller_confirmed=true and the caller wants to end the call right after escalation.",
                    "default": False,
                },
                "farewell_message": {
                    "type": "string",
                    "description": "Required when disconnect_after=true: 1-sentence handoff goodbye in caller's language.",
                },
            },
            required=["department", "reason_category", "unresolved_query", "context_summary"],
            handler=_handle_escalate_to_human,
        ),
    ]
    return ToolsSchema(
        standard_tools=[
            *schemas,
            *build_rate_schemas(),
            *build_kb_tools(),
            *build_assets_tools(),
            *build_wealth_tools(),
        ]
    )
