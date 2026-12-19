"""Pipecat function-calling tool schemas and handlers for AU Bank CASA & TD Knowledge Base."""

from __future__ import annotations

from typing import Any
from urllib.parse import quote

from loguru import logger
from pipecat.adapters.llm.schemas.function_schema import FunctionSchema
from pipecat.services.llm_service import FunctionCallParams

from app.bank_client import BankSessionClient


def _client_from_params(params: FunctionCallParams) -> BankSessionClient:
    client = params.app_resources
    if not isinstance(client, BankSessionClient):
        raise RuntimeError("BankSessionClient not attached to PipelineWorker.app_resources")
    return client


async def _handle_kb_filter_products(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    query = dict(params.arguments)
    # Always request compact summaries so multi-product payloads stay small for voice.
    query["summary"] = True
    logger.info(f"Tool kb_filter_products called (query={query})")
    await params.result_callback(await client.get_public("/api/v1/kb/products", **query))


async def _handle_kb_get_product(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    args = dict(params.arguments)
    product_id = quote(str(args.pop("id", "")).strip(), safe="")
    if not product_id:
        await params.result_callback(
            {"success": False, "status_code": 400, "error": "Product id is required."}
        )
        return
    logger.info(f"Tool kb_get_product called (id={product_id}, section={args.get('section')})")
    await params.result_callback(
        await client.get_public(f"/api/v1/kb/products/{product_id}", **args)
    )


async def _handle_kb_search(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    query = dict(params.arguments)
    logger.info(f"Tool kb_search called (query={query})")
    await params.result_callback(await client.get_public("/api/v1/kb/search", **query))


async def _handle_kb_compare_products(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    ids = str(params.arguments.get("ids", "")).strip()
    logger.info(f"Tool kb_compare_products called (ids={ids})")
    await params.result_callback(await client.get_public("/api/v1/kb/compare", ids=ids))


async def _handle_kb_category_overview(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    category = quote(str(params.arguments.get("category", "")).strip(), safe="")
    logger.info(f"Tool kb_category_overview called (category={category})")
    await params.result_callback(await client.get_public(f"/api/v1/kb/category/{category}"))


async def _handle_kb_data_notices(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    query = dict(params.arguments)
    logger.info(f"Tool kb_data_notices called (query={query})")
    await params.result_callback(await client.get_public("/api/v1/kb/flags", **query))


def build_kb_tools() -> list[FunctionSchema]:
    """Return ``FunctionSchema`` definitions for all 6 CASA & Term Deposit KB endpoints."""
    return [
        FunctionSchema(
            name="kb_filter_products",
            description=(
                "Filter AU Bank Savings Accounts, Current Accounts, and Term Deposits by "
                "feature (zero_balance, lounge, cashback, rm, locker_discount, max_amb, status, segment). "
                "Public, no verification needed."
            ),
            properties={
                "category": {
                    "type": "string",
                    "enum": ["savings_account", "current_account", "term_deposit"],
                },
                "zero_balance": {"type": "boolean"},
                "lounge": {"type": "boolean"},
                "cashback": {"type": "boolean"},
                "rm": {"type": "boolean"},
                "locker_discount": {"type": "boolean"},
                "max_amb": {
                    "type": "integer",
                    "minimum": 0,
                    "description": "Max minimum-balance in INR (returns zero-balance or <= max_amb)",
                },
                "status": {
                    "type": "string",
                    "enum": ["active", "discontinued", "select_branches_only", "discretionary"],
                },
                "segment": {
                    "type": "string",
                    "description": "Target segment substring (e.g. NRI, Senior, Doctor)",
                },
            },
            required=[],
            handler=_handle_kb_filter_products,
        ),
        FunctionSchema(
            name="kb_get_product",
            description=(
                "Get details for a specific Savings Account, Current Account, or Term Deposit "
                "(e.g. au_royale_savings, au_value_savings, au_fixed_deposit). Always pass section "
                "to fetch only the needed slice. Public, no verification needed."
            ),
            properties={
                "id": {
                    "type": "string",
                    "description": "Product ID or name (e.g. au_royale_savings, au_value_savings, au_fixed_deposit)",
                },
                "section": {
                    "type": "string",
                    "enum": [
                        "balance",
                        "interest",
                        "debit_card",
                        "lounge",
                        "locker",
                        "cashback",
                        "fees",
                        "limits",
                        "insurance",
                        "family",
                        "eligibility",
                        "documents",
                        "benefits",
                        "exclusions",
                        "conditions",
                        "ideal",
                        "faqs",
                        "status",
                        "tax",
                        "nri",
                    ],
                },
            },
            required=["id"],
            handler=_handle_kb_get_product,
        ),
        FunctionSchema(
            name="kb_search",
            description=(
                "Full-text search across Savings, Current, and Term Deposit names, benefits, "
                "eligibility, documents, conditions, and FAQs. Public, no verification needed."
            ),
            properties={
                "q": {"type": "string", "description": "Search keywords (e.g. medibuddy, zero forex markup)"},
                "category": {
                    "type": "string",
                    "enum": ["savings_account", "current_account", "term_deposit"],
                },
                "limit": {"type": "integer", "minimum": 1, "maximum": 35, "default": 5},
            },
            required=["q"],
            handler=_handle_kb_search,
        ),
        FunctionSchema(
            name="kb_compare_products",
            description=(
                "Compare 2 to 5 AU Bank Savings, Current, or Term Deposit products side-by-side. "
                "Public, no verification needed."
            ),
            properties={
                "ids": {
                    "type": "string",
                    "description": "Comma-separated product IDs (e.g. au_value_savings,au_royale_savings)",
                },
            },
            required=["ids"],
            handler=_handle_kb_compare_products,
        ),
        FunctionSchema(
            name="kb_category_overview",
            description=(
                "Get category overview, shared eligibility/documents, and product summaries for "
                "savings_account, current_account, or term_deposit. Public, no verification needed."
            ),
            properties={
                "category": {
                    "type": "string",
                    "enum": ["savings_account", "current_account", "term_deposit"],
                },
            },
            required=["category"],
            handler=_handle_kb_category_overview,
        ),
        FunctionSchema(
            name="kb_data_notices",
            description=(
                "Check active data-quality notices or discontinued product flags in the CASA & TD KB. "
                "Public, no verification needed."
            ),
            properties={
                "product_id": {"type": "string"},
                "status": {"type": "string"},
            },
            required=[],
            handler=_handle_kb_data_notices,
        ),
    ]
