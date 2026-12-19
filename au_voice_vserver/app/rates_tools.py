"""Pipecat function-calling tool schemas and handlers for AU Bank Rates at a Quick Glance."""

from __future__ import annotations

from collections.abc import Callable
from typing import Any

from loguru import logger
from pipecat.adapters.llm.schemas.function_schema import FunctionSchema
from pipecat.services.llm_service import FunctionCallParams

from app.bank_client import BankSessionClient


def _client_from_params(params: FunctionCallParams) -> BankSessionClient:
    client = params.app_resources
    if not isinstance(client, BankSessionClient):
        raise RuntimeError("BankSessionClient not attached to PipelineWorker.app_resources")
    return client


def _make_rate_handler(
    tool_name: str,
    path: str,
    arg_mapper: Callable[[dict[str, Any]], dict[str, Any]] | None = None,
):
    """Create an async Pipecat handler forwarding filtered arguments to a public rate endpoint."""

    async def _handler(params: FunctionCallParams) -> None:
        client = _client_from_params(params)
        raw_args = dict(params.arguments)
        query = arg_mapper(raw_args) if arg_mapper else raw_args
        logger.info(f"Tool {tool_name} called (query={query})")
        result = await client.get_public_rate(path, **query)
        await params.result_callback(result)

    return _handler


def _int_or_none(value: Any) -> int | None:
    if value is None or value == "":
        return None
    return int(round(float(value)))


_CARD_NOISE_WORDS = frozenset(
    {"card", "cards", "credit", "debit", "cloud", "charge", "charges", "fee", "fees", "annual"}
)


def _card_query_candidates(raw_name: str) -> list[str]:
    """Generate normalized query variants (handles STT noise like 'Zenith Plus Cloud')."""
    base = " ".join(str(raw_name).strip().split())
    if not base:
        return []
    candidates: list[str] = [base]

    lowered = base.lower().replace("+", " plus ")
    tokens = [tok for tok in lowered.split() if tok not in _CARD_NOISE_WORDS]
    if tokens:
        cleaned = " ".join(tokens)
        if cleaned.lower() != base.lower():
            candidates.append(cleaned)
        if tokens[-1] == "plus" and len(tokens) >= 2:
            plus_form = " ".join(tokens[:-1]) + "+"
            candidates.append(plus_form)
    # Deduplicate preserving order
    seen: set[str] = set()
    unique: list[str] = []
    for item in candidates:
        key = item.lower()
        if key not in seen:
            seen.add(key)
            unique.append(item)
    return unique


async def _search_rates_handler(params: FunctionCallParams) -> None:
    """Fuzzy rate search with STT-noise cleanup and fallback without type filter."""
    client = _client_from_params(params)
    raw_args = dict(params.arguments)
    q = str(raw_args.get("q") or "").strip()
    rate_type = raw_args.get("type")
    limit = raw_args.get("limit")

    candidates = _card_query_candidates(q) if q else [""]
    result: dict[str, Any] = {"success": True, "data": []}

    # First try with caller-requested type filter, then retry without type filter if empty.
    type_attempts = [rate_type, None] if rate_type else [None]
    for attempt_type in type_attempts:
        for cand in candidates:
            query: dict[str, Any] = {"q": cand, "limit": limit}
            if attempt_type:
                query["type"] = attempt_type
            logger.info(f"Tool search_rates called (query={query})")
            result = await client.get_public_rate("/api/v1/rates/search", **query)
            if result.get("success") and result.get("data"):
                await params.result_callback(result)
                return

    await params.result_callback(result)


def _make_card_rate_handler(
    tool_name: str,
    primary_path: str,
    fallback_path: str,
    fallback_category: str,
):
    """Lookup card rates by normalized name, cross-checking credit/debit if empty."""

    async def _handler(params: FunctionCallParams) -> None:
        client = _client_from_params(params)
        raw_name = str(params.arguments.get("name") or "").strip()
        if not raw_name:
            logger.info(f"Tool {tool_name} called (query={{}})")
            result = await client.get_public_rate(primary_path)
            await params.result_callback(result)
            return

        candidates = _card_query_candidates(raw_name)
        last_result: dict[str, Any] = {"success": True, "data": []}
        for path, category_tag in ((primary_path, None), (fallback_path, fallback_category)):
            for cand in candidates:
                logger.info(f"Tool {tool_name} called (path={path}, name={cand!r})")
                res = await client.get_public_rate(path, name=cand)
                last_result = res
                if res.get("success") and res.get("data"):
                    if category_tag and isinstance(res["data"], list):
                        res = {
                            **res,
                            "resolved_category": category_tag,
                        }
                    await params.result_callback(res)
                    return

        await params.result_callback(last_result)

    return _handler


async def _credit_card_details_handler(params: FunctionCallParams) -> None:
    """Lookup credit card KB details by normalized card name/alias."""
    client = _client_from_params(params)
    raw_name = str(params.arguments.get("name") or "").strip()
    section = params.arguments.get("section")
    candidates = _card_query_candidates(raw_name) or ([raw_name] if raw_name else [])
    last_result: dict[str, Any] = {"success": False, "error": "Missing card name"}
    for cand in candidates:
        query: dict[str, Any] = {"name": cand}
        if section:
            query["section"] = section
        logger.info(f"Tool get_credit_card_details called (query={query})")
        res = await client.get_public("/api/v1/credit-cards/details", **query)
        last_result = res
        if res.get("success") and res.get("data"):
            await params.result_callback(res)
            return
    await params.result_callback(last_result)


def build_rate_schemas() -> list[FunctionSchema]:
    """Return ``FunctionSchema`` definitions for public AU Bank rate and card-KB endpoints."""
    return [
        FunctionSchema(
            name="get_rates_meta",
            description=(
                "Get active AU Bank Rates at a Quick Glance metadata "
                "(effective_from date, title, disclaimer). Public, no verification needed."
            ),
            properties={},
            required=[],
            handler=_make_rate_handler("get_rates_meta", "/api/v1/rates/meta"),
        ),
        FunctionSchema(
            name="search_rates",
            description=(
                "Fuzzy search across AU Bank credit cards, debit cards, savings variants, "
                "and loans when a caller gives a partial or informal product name. "
                "Omit 'type' when unsure whether a card is credit or debit."
            ),
            properties={
                "q": {
                    "type": "string",
                    "description": "Search text (e.g. 'zenith plus', 'royale', 'car')",
                },
                "type": {
                    "type": "string",
                    "enum": ["CREDIT_CARD", "DEBIT_CARD", "SAVINGS", "LOAN"],
                },
                "limit": {
                    "type": "integer",
                    "minimum": 1,
                    "maximum": 50,
                    "default": 5,
                },
            },
            required=["q"],
            handler=_search_rates_handler,
        ),
        FunctionSchema(
            name="get_savings_variants",
            description=(
                "Get minimum balance rules (AMB/AQB/NIL, urban vs core branch) for "
                "AU Bank savings or current account variants. Public, no verification needed."
            ),
            properties={
                "residency": {"type": "string", "enum": ["DOMESTIC", "NRE_NRO"]},
                "category": {"type": "string", "enum": ["SAVINGS", "CURRENT"]},
                "variant": {
                    "type": "string",
                    "description": "Account variant name (e.g. Value, Royale, BSBDA, Digital, Platinum, Vikaas)",
                },
            },
            required=[],
            handler=_make_rate_handler(
                "get_savings_variants", "/api/v1/rates/savings/variants"
            ),
        ),
        FunctionSchema(
            name="get_savings_interest",
            description=(
                "Get full incremental domestic/NRE-NRO savings interest rate slabs (all slabs, applies to Value, Royale, Digital, Platinum, etc.) when 'balance' is omitted, OR calculate exact annual interest and effective rate when a specific 'balance' in INR is provided. Omit 'balance' whenever the caller asks for general rates or interest slabs of a savings product. Public, no verification needed."
            ),
            properties={
                "residency": {
                    "type": "string",
                    "enum": ["DOMESTIC", "NRE_NRO"],
                    "default": "DOMESTIC",
                },
                "balance": {
                    "type": "integer",
                    "minimum": 0,
                    "description": "Optional balance in INR; omit when listing interest slabs.",
                },
            },
            required=[],
            handler=_make_rate_handler(
                "get_savings_interest",
                "/api/v1/rates/savings/interest",
                lambda args: {
                    "residency": args.get("residency") or "DOMESTIC",
                    "balance": _int_or_none(args.get("balance")),
                },
            ),
        ),
        FunctionSchema(
            name="get_fd_rates",
            description=(
                "Get retail Fixed Deposit (< 3 Cr) interest rates by residency, customer type, "
                "callable status, and tenure (days, months, or years). Public, no verification needed."
            ),
            properties={
                "residency": {"type": "string", "enum": ["DOMESTIC", "NRO", "NRE"]},
                "customer_type": {
                    "type": "string",
                    "enum": ["REGULAR", "SENIOR_CITIZEN"],
                },
                "callable": {
                    "type": "boolean",
                    "description": "True for premature-withdrawal allowed, False for non-callable",
                },
                "days": {"type": "integer", "minimum": 1},
                "months": {"type": "integer", "minimum": 1},
                "years": {"type": "integer", "minimum": 1},
            },
            required=[],
            handler=_make_rate_handler("get_fd_rates", "/api/v1/rates/fd"),
        ),
        FunctionSchema(
            name="get_fcnr_rates",
            description=(
                "Get FCNR (B) foreign currency term deposit rates by currency, years, and amount band. "
                "Public, no verification needed."
            ),
            properties={
                "currency": {"type": "string", "enum": ["USD", "GBP", "EUR", "CAD"]},
                "years": {"type": "integer", "minimum": 1, "maximum": 5},
                "amount_band": {
                    "type": "string",
                    "enum": ["< 500000", ">= 500000", "ALL"],
                },
            },
            required=[],
            handler=_make_rate_handler("get_fcnr_rates", "/api/v1/rates/fcnr"),
        ),
        FunctionSchema(
            name="get_loan_rates",
            description=(
                "Get AU Bank loan interest rates, rate type (FIXED/FLOATING), tenure slabs, "
                "and processing fees. Public, no verification needed."
            ),
            properties={
                "category": {
                    "type": "string",
                    "description": "e.g. Vehicle Loan, Housing Loan, Gold Loan, Personal Loan, Educational Loans",
                },
                "variant": {
                    "type": "string",
                    "description": "e.g. Car New, Car Used, Two Wheeler, Consumer Durable",
                },
                "rate_type": {"type": "string", "enum": ["FIXED", "FLOATING"]},
            },
            required=[],
            handler=_make_rate_handler("get_loan_rates", "/api/v1/rates/loans"),
        ),
        FunctionSchema(
            name="get_locker_rent",
            description=(
                "Get annual safe-deposit locker rent in INR by locker size and branch tier. "
                "Public, no verification needed."
            ),
            properties={
                "size": {
                    "type": "string",
                    "enum": ["SMALL", "MEDIUM", "FILE", "LARGE", "EXTRA_LARGE"],
                },
                "branch_category": {"type": "string", "enum": ["A", "B", "C", "D"]},
                "branch_tier": {
                    "type": "string",
                    "description": "Metro, Urban, Semi Urban, or Rural",
                },
            },
            required=[],
            handler=_make_rate_handler("get_locker_rent", "/api/v1/rates/lockers"),
        ),
        FunctionSchema(
            name="get_credit_card_rates",
            description=(
                "Get credit card annual/monthly fees, forex markup, and revolving interest rates "
                "(e.g. Zenith+ / Zenith Plus, Altura+, Vetta, Ixigo, LIT, Xcite, Nomad, SPONT). "
                "Public, no verification needed."
            ),
            properties={
                "name": {
                    "type": "string",
                    "description": "Card name or alias (e.g. zenith+, zenith plus, altura+, vetta, ixigo, lit, xcite)",
                },
            },
            required=[],
            handler=_make_card_rate_handler(
                "get_credit_card_rates",
                "/api/v1/rates/credit-cards",
                "/api/v1/rates/debit-cards",
                "DEBIT_CARD",
            ),
        ),
        FunctionSchema(
            name="get_credit_card_details",
            description=(
                "Get full or section-sliced AU Bank credit card knowledge base details "
                "(features, reward points, airport lounge access, welcome benefits, Xpress EMI, "
                "insurance, eligibility, joining/annual fee waiver, and FAQs). Omit 'section' "
                "(or use 'all') for broad 'features' or 'benefits' questions so rewards, lounge, "
                "welcome, EMI, and features are all returned. Public, no verification needed."
            ),
            properties={
                "name": {
                    "type": "string",
                    "description": "Credit card name or alias (e.g. 'laksya', 'lakshya', 'AU Laksya Credit Card')",
                },
                "section": {
                    "type": "string",
                    "enum": [
                        "all",
                        "eligibility",
                        "fees",
                        "features",
                        "rewards",
                        "lounge",
                        "emi",
                        "insurance",
                        "welcome",
                        "faq",
                        "faqs",
                    ],
                    "description": "Optional slice; omit when the caller asks generally about card features or benefits.",
                },
            },
            required=["name"],
            handler=_credit_card_details_handler,
        ),
        FunctionSchema(
            name="search_credit_card_kb",
            description=(
                "Full-text search across AU Bank credit card features, rewards, airport lounge, "
                "EMI, eligibility, fees, and FAQs (e.g. 'lounge 50000', 'xpress emi', 'grocery reward points'). "
                "Public, no verification needed."
            ),
            properties={
                "q": {
                    "type": "string",
                    "description": "Search query across credit card KB content",
                },
                "limit": {
                    "type": "integer",
                    "minimum": 1,
                    "maximum": 25,
                    "default": 5,
                },
            },
            required=["q"],
            handler=_make_rate_handler(
                "search_credit_card_kb",
                "/api/v1/credit-cards/search",
                lambda args: {
                    "q": args.get("q"),
                    "limit": _int_or_none(args.get("limit")),
                },
            ),
        ),
        FunctionSchema(
            name="get_debit_card_rates",
            description=(
                "Get debit card annual fees, account-based waivers, and cross-currency markup "
                "(e.g. Royale, Platinum, Gold, Ivy, Eternity, RuPay Classic, RuPay Platinum). "
                "Note: Zenith+, Altura+, Vetta, Ixigo, LIT, Xcite are CREDIT cards. Public, no verification needed."
            ),
            properties={
                "name": {
                    "type": "string",
                    "description": "Card name (e.g. royale, platinum, gold, ivy, eternity, rupay classic, rupay platinum)",
                },
            },
            required=[],
            handler=_make_card_rate_handler(
                "get_debit_card_rates",
                "/api/v1/rates/debit-cards",
                "/api/v1/rates/credit-cards",
                "CREDIT_CARD",
            ),
        ),
        FunctionSchema(
            name="get_transfer_charges",
            description=(
                "Get NEFT, IMPS, or RTGS transfer charges by direction and INR amount slab. "
                "Public, no verification needed."
            ),
            properties={
                "mode": {"type": "string", "enum": ["NEFT", "IMPS", "RTGS"]},
                "direction": {"type": "string", "enum": ["INWARD", "OUTWARD"]},
                "amount": {
                    "type": "integer",
                    "minimum": 0,
                    "description": "Transfer amount in INR (e.g. 50000)",
                },
            },
            required=[],
            handler=_make_rate_handler(
                "get_transfer_charges",
                "/api/v1/rates/transfers",
                lambda args: {
                    "mode": args.get("mode"),
                    "direction": args.get("direction"),
                    "amount": _int_or_none(args.get("amount")),
                },
            ),
        ),
        FunctionSchema(
            name="get_service_charges",
            description=(
                "Get general banking service charges (cheque book, cheque return, drafts, "
                "no-dues certificate, card replacement, late payment, overlimit). Public, no verification needed."
            ),
            properties={
                "category": {
                    "type": "string",
                    "enum": [
                        "CREDIT_CARD_OTHER",
                        "DEBIT_CARD_OTHER",
                        "CHEQUE_RETURN",
                        "CHEQUE_BOOK",
                        "DRAFTS_TT_MT",
                        "OUTSTATION_CHEQUE",
                        "NO_DUES_CERTIFICATE",
                        "NEFT",
                        "IMPS",
                        "RTGS",
                    ],
                },
                "scope": {
                    "type": "string",
                    "enum": [
                        "ALL",
                        "SAVINGS",
                        "CURRENT_OD_CC",
                        "DOMESTIC",
                        "NRE_NRO",
                        "INWARD",
                        "OUTWARD",
                    ],
                },
                "q": {
                    "type": "string",
                    "description": "Keyword (e.g. 'late payment', 'cash advance', 'replacement')",
                },
            },
            required=[],
            handler=_make_rate_handler(
                "get_service_charges", "/api/v1/rates/charges"
            ),
        ),
    ]
