"""Pipecat function-calling tool schemas and handlers for AU Bank Assets (Loans) KB."""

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


async def _handle_get_loan_product(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    raw_id = str(params.arguments.get("product_id", "")).strip()
    product_id = quote(raw_id, safe="")
    if not product_id:
        await params.result_callback(
            {"success": False, "status_code": 400, "error": "product_id is required."}
        )
        return
    logger.info(f"Tool get_loan_product called (product_id={product_id})")
    await params.result_callback(
        await client.get_public(f"/api/v1/assets/products/{product_id}")
    )


async def _handle_filter_loan_products(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    query = dict(params.arguments)
    logger.info(f"Tool filter_loan_products called (query={query})")
    await params.result_callback(
        await client.get_public("/api/v1/assets/products", **query)
    )


async def _handle_search_loan_kb(params: FunctionCallParams) -> None:
    client = _client_from_params(params)
    args = params.arguments
    query = str(args.get("query", "")).strip()
    limit = max(1, min(9, int(args.get("limit", 3))))
    logger.info(f"Tool search_loan_kb called (query={query!r}, limit={limit})")
    await params.result_callback(
        await client.get_public("/api/v1/assets/search", q=query, limit=limit)
    )


def build_assets_tools() -> list[FunctionSchema]:
    """Return ``FunctionSchema`` definitions for all 3 Assets (Loans) KB endpoints."""
    return [
        FunctionSchema(
            name="get_loan_product",
            description=(
                "Fetch full details of an AU Bank loan portfolio or sub-product "
                "(eligibility, collateral, tenure, processing fees, foreclosure rules, "
                "documents, FAQs). Accepts parent IDs (e.g. au_personal_loan, au_gold_loan) "
                "or sub-product IDs (e.g. lease_rental_discounting, overdraft_facility, tractor_loan). "
                "Public, no verification needed."
            ),
            properties={
                "product_id": {
                    "type": "string",
                    "description": "Parent loan ID or sub-product ID",
                },
            },
            required=["product_id"],
            handler=_handle_get_loan_product,
        ),
        FunctionSchema(
            name="filter_loan_products",
            description=(
                "Filter AU Bank loan portfolios by category, collateral requirement, "
                "no-credit-history eligibility, no-income-proof eligibility, minimum amount, "
                "or borrower age. Public, no verification needed."
            ),
            properties={
                "category": {
                    "type": "string",
                    "enum": [
                        "personal_loan",
                        "home_loan",
                        "vehicle_loan",
                        "loan_against_vehicle",
                        "micro_business_loan",
                        "working_capital_loan",
                        "business_term_loan",
                        "business_vehicle_loan",
                        "gold_loan",
                    ],
                },
                "collateral_required": {
                    "type": "string",
                    "enum": ["yes", "no", "conditional"],
                    "description": (
                        "Pass 'no' to include unsecured ('no') and conditional "
                        "collateral-free facilities like Working Capital Overdraft up to Rs 2 Cr"
                    ),
                },
                "no_credit_history_ok": {
                    "type": "boolean",
                    "description": "True to find loans available without prior credit history",
                },
                "no_income_proof_only": {
                    "type": "boolean",
                    "description": "True to find loans available without income proof (e.g. Gold Loan up to Rs 10 lakh)",
                },
                "min_amount_lte": {
                    "type": "number",
                    "description": "Maximum allowed minimum-loan threshold in INR",
                },
                "age": {
                    "type": "integer",
                    "description": "Borrower age in years",
                },
            },
            required=[],
            handler=_handle_filter_loan_products,
        ),
        FunctionSchema(
            name="search_loan_kb",
            description=(
                "Full-text search across all AU Bank loan portfolios, FAQs, closure "
                "documents, collateral rules, and sub-products. Public, no verification needed."
            ),
            properties={
                "query": {
                    "type": "string",
                    "description": "Keywords from the caller's question (e.g. 'RTO NOC', '22 carat LTV', 'Kirana unregistered')",
                },
                "limit": {
                    "type": "integer",
                    "minimum": 1,
                    "maximum": 9,
                    "default": 3,
                },
            },
            required=["query"],
            handler=_handle_search_loan_kb,
        ),
    ]
