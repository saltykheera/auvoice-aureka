"""Pipecat function-calling tool schemas and handlers for AU Bank Wealth & Insurance KB."""

from __future__ import annotations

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


async def _handle_get_wealth_product(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    raw_id = str(params.arguments.get("product_id", "")).strip()
    product_id = quote(raw_id, safe="")
    if not product_id:
        await params.result_callback(
            {"success": False, "status_code": 400, "error": "product_id is required."}
        )
        return
    logger.info(f"Tool get_wealth_or_insurance_product called (product_id={product_id})")
    await params.result_callback(
        await client.get_public(f"/api/v1/wealth/products/{product_id}")
    )


async def _handle_search_wealth_kb(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    args = params.arguments
    query = str(args.get("query", "")).strip()
    limit = max(1, min(4, int(args.get("limit", 2))))
    logger.info(f"Tool search_wealth_and_insurance_kb called (query={query!r}, limit={limit})")
    await params.result_callback(
        await client.get_public("/api/v1/wealth/search", q=query, limit=limit)
    )


def build_wealth_tools() -> list[FunctionSchema]:
    """Return ``FunctionSchema`` definitions for the 2 Wealth & Insurance KB endpoints."""
    return [
        FunctionSchema(
            name="get_wealth_or_insurance_product",
            description=(
                "Fetch full details of an AU Bank wealth, investment, or insurance product "
                "or sub-plan. Accepts parent IDs (au_mutual_funds, au_3_in_1_account, "
                "au_life_insurance, au_health_insurance) or sub-plan IDs (life_term_plan, "
                "life_savings_plan, life_investment_plan, life_health_plan, "
                "health_hospitalization_plan, health_critical_illness_plan, "
                "health_personal_accident_plan, health_top_up_plan). Public, no verification needed."
            ),
            properties={
                "product_id": {
                    "type": "string",
                    "description": "Parent product ID or sub-plan ID",
                },
            },
            required=["product_id"],
            handler=_handle_get_wealth_product,
        ),
        FunctionSchema(
            name="search_wealth_and_insurance_kb",
            description=(
                "Full-text search across AU Mutual Funds, AU 3-in-1 Account, AU Life Insurance, "
                "and AU Health Insurance (AMCs, ARN details, KRA agencies, IRDAI disclosures, "
                "and plan comparisons). Public, no verification needed."
            ),
            properties={
                "query": {
                    "type": "string",
                    "description": "Keywords (e.g. 'ARN-124591', 'Parag Parikh PPFAS', 'CAMS KRA', 'IRDAI suspicious calls')",
                },
                "limit": {
                    "type": "integer",
                    "minimum": 1,
                    "maximum": 4,
                    "default": 2,
                },
            },
            required=["query"],
            handler=_handle_search_wealth_kb,
        ),
    ]
