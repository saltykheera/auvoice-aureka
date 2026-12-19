"""Tests for AU Bank Mock Bank session client and Pipecat tool handlers."""

from __future__ import annotations

import json
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import httpx
import pytest
from pipecat.frames.frames import EndFrame, TTSSpeakFrame
from pipecat.services.llm_service import FunctionCallParams, FunctionCallResultProperties

from app.bank_client import BankSessionClient, normalize_mobile
from app.tools import build_bank_tools


def _mock_transport(calls: list[tuple[str, str, dict[str, Any] | None]]):
    async def handler(request: httpx.Request) -> httpx.Response:
        body = json.loads(request.content.decode()) if request.content else None
        calls.append((request.method, str(request.url), body))

        if request.url.path == "/api/v1/auth/verify":
            return httpx.Response(
                200,
                json={
                    "success": True,
                    "data": {
                        "verified": True,
                        "token": "secret-jwt-token",
                        "cif_id": "CIF100001",
                        "customer_name": "Anjali Sharma",
                        "context": {"savings_accounts": [{"last4": "0001", "balance": 1000}]},
                    },
                },
            )
        if request.url.path == "/api/v1/customers/CIF100001/accounts":
            assert request.headers.get("authorization") == "Bearer secret-jwt-token"
            return httpx.Response(200, json={"success": True, "data": {"accounts": []}})
        if request.url.path == "/api/v1/customers/CIF100001/accounts/0001/transactions":
            assert request.url.params["limit"] == "10"
            assert request.url.params["type"] == "DEBIT"
            return httpx.Response(200, json={"success": True, "data": {"transactions": []}})
        if request.url.path == "/api/v1/customers/CIF100001/debit-cards/controls":
            return httpx.Response(200, json={"success": True, "data": {"ecom_enabled": False}})
        if request.url.path == "/api/v1/customers/CIF100001/debit-cards/block":
            return httpx.Response(200, json={"success": True, "data": {"status": "BLOCKED"}})
        if request.url.path == "/api/v1/customers/CIF100001/credit-cards/unblock":
            return httpx.Response(409, json={"success": False, "error": "Permanently blocked"})
        if request.url.path == "/api/v1/rates/fd":
            assert request.url.params["residency"] == "DOMESTIC"
            assert request.url.params["customer_type"] == "SENIOR_CITIZEN"
            assert request.url.params["callable"] == "true"
            assert request.url.params["months"] == "12"
            return httpx.Response(200, json={"success": True, "data": [{"rate_pct": 6.85}]})
        if request.url.path == "/api/v1/rates/savings/interest":
            assert request.url.params["residency"] == "DOMESTIC"
            if "balance" in request.url.params:
                assert request.url.params["balance"] == "400000"
                return httpx.Response(
                    200,
                    json={"success": True, "data": {"total_annual_interest": 10250}},
                )
            return httpx.Response(
                200,
                json={
                    "success": True,
                    "data": [
                        {"slab_code": "(a)", "rate_pct": 2.5},
                        {"slab_code": "(c)", "rate_pct": 2.75},
                    ],
                },
            )
        if request.url.path == "/api/v1/rates/debit-cards":
            return httpx.Response(200, json={"success": True, "data": []})
        if request.url.path == "/api/v1/rates/credit-cards":
            if request.url.params.get("name") in {"zenith plus", "zenith+"}:
                return httpx.Response(
                    200,
                    json={
                        "success": True,
                        "data": [{"card_name": "Zenith+ Card", "base_fee_inr": 4999}],
                    },
                )
            return httpx.Response(200, json={"success": True, "data": []})
        if request.url.path == "/api/v1/rates/search":
            if request.url.params.get("type") is None and request.url.params.get("q") in {
                "zenith plus",
                "zenith+",
            }:
                return httpx.Response(
                    200,
                    json={
                        "success": True,
                        "data": [
                            {"entity_type": "CREDIT_CARD", "canonical_name": "Zenith+ Card"}
                        ],
                    },
                )
            return httpx.Response(200, json={"success": True, "data": []})
        if request.url.path == "/api/v1/credit-cards/details":
            if request.url.params.get("name") in {"laksya", "lakshya"}:
                return httpx.Response(
                    200,
                    json={
                        "success": True,
                        "data": {
                            "card_id": 25,
                            "card_name": "AU Laksya Credit Card",
                            "card_name_norm": "laksya",
                            "details": {
                                "lounge": {"domestic_visits_per_year": 8},
                                "welcome": {"bonus_reward_points": 4000},
                            },
                        },
                    },
                )
            return httpx.Response(404, json={"success": False, "error": "Credit card KB not found"})
        if request.url.path == "/api/v1/credit-cards/search":
            assert request.url.params.get("q") == "lounge 50000"
            return httpx.Response(
                200,
                json={
                    "success": True,
                    "data": [
                        {
                            "card_id": 25,
                            "card_name": "AU Laksya Credit Card",
                            "card_name_norm": "laksya",
                        }
                    ],
                },
            )
        if request.url.path == "/api/v1/rates/transfers":
            assert request.url.params["mode"] == "IMPS"
            assert request.url.params["amount"] == "50000"
            return httpx.Response(200, json={"success": True, "data": [{"fee_amount_inr": 5}]})
        if request.url.path == "/api/v1/kb/products":
            assert request.url.params["summary"] == "true"
            assert request.url.params["zero_balance"] == "true"
            return httpx.Response(200, json={"success": True, "data": [{"id": "au_digital_savings"}]})
        if request.url.path == "/api/v1/kb/products/au_royale_savings":
            assert request.url.params["section"] == "benefits"
            return httpx.Response(200, json={"success": True, "data": {"id": "au_royale_savings"}})
        if request.url.path == "/api/v1/kb/compare":
            assert request.url.params["ids"] == "au_value_savings,au_royale_savings"
            return httpx.Response(200, json={"success": True, "data": {"products": []}})
        if request.url.path == "/api/v1/assets/products/lease_rental_discounting":
            return httpx.Response(200, json={"success": True, "data": {"id": "au_term_loan"}})
        if request.url.path == "/api/v1/assets/products":
            assert request.url.params["collateral_required"] == "no"
            assert request.url.params["no_income_proof_only"] == "true"
            return httpx.Response(200, json={"success": True, "data": {"mode": "full", "products": []}})
        if request.url.path == "/api/v1/assets/search":
            assert request.url.params["q"] == "22 carat LTV"
            assert request.url.params["limit"] == "3"
            return httpx.Response(200, json={"success": True, "data": [{"id": "au_gold_loan"}]})
        if request.url.path == "/api/v1/wealth/products/health_top_up_plan":
            return httpx.Response(200, json={"success": True, "data": {"id": "au_health_insurance"}})
        if request.url.path == "/api/v1/wealth/search":
            assert request.url.params["q"] == "ARN-124591"
            assert request.url.params["limit"] == "2"
            return httpx.Response(200, json={"success": True, "data": [{"id": "au_mutual_funds"}]})
        return httpx.Response(404, json={"success": False, "error": "Not found"})

    return httpx.MockTransport(handler)


def test_normalize_mobile() -> None:
    assert normalize_mobile("+91 71074-20369") == "7107420369"
    assert normalize_mobile("08558990517") == "8558990517"
    assert normalize_mobile("7107420369") == "7107420369"


@pytest.mark.anyio
async def test_bank_client_auth_gate_and_confirmation_guard() -> None:
    calls: list[tuple[str, str, dict[str, Any] | None]] = []
    async with httpx.AsyncClient(transport=_mock_transport(calls)) as http_client:
        client = BankSessionClient(base_url="http://mock.local", http_client=http_client)

        # Unauthenticated read is blocked locally before HTTP.
        unauth = await client.get_accounts()
        assert unauth["success"] is False
        assert unauth["status_code"] == 401
        assert calls == []

        # Verify stores token + cif_id internally and strips token from returned payload.
        verified = await client.verify_customer("Anjali Sharma", "+91 71074 20369")
        assert verified["success"] is True
        assert "token" not in verified["data"]
        assert client.token == "secret-jwt-token"
        assert client.cif_id == "CIF100001"
        assert calls[0][2] == {"customer_name": "Anjali Sharma", "mobile_no": "7107420369"}

        # Authenticated read injects Bearer token and cif_id automatically.
        accts = await client.get_accounts()
        assert accts["success"] is True

        txns = await client.get_account_transactions("XXXX0001", limit=10, txn_type="DEBIT")
        assert txns["success"] is True

        # Unconfirmed write is blocked locally with 428 before hitting API.
        pre_calls = len(calls)
        unconfirmed = await client.update_debit_card_controls(confirmed=False, ecom_enabled=False)
        assert unconfirmed["status_code"] == 428
        assert len(calls) == pre_calls

        # Confirmed write executes PATCH.
        updated = await client.update_debit_card_controls(
            confirmed=True, card_last4="3257", ecom_enabled=False
        )
        assert updated["success"] is True


@pytest.mark.anyio
async def test_pipecat_tools_schema_and_handlers() -> None:
    tools_schema = build_bank_tools()
    by_name = {tool.name: tool for tool in tools_schema.standard_tools}
    assert set(by_name.keys()) == {
        "verify_customer",
        "get_accounts",
        "get_account_transactions",
        "get_transactions",
        "get_cards",
        "get_fd",
        "get_loans",
        "update_debit_card_controls",
        "block_debit_card",
        "unblock_debit_card",
        "block_credit_card",
        "unblock_credit_card",
        "get_rates_meta",
        "search_rates",
        "get_savings_variants",
        "get_savings_interest",
        "get_fd_rates",
        "get_fcnr_rates",
        "get_loan_rates",
        "get_locker_rent",
        "get_credit_card_rates",
        "get_credit_card_details",
        "search_credit_card_kb",
        "get_debit_card_rates",
        "get_transfer_charges",
        "get_service_charges",
        "kb_filter_products",
        "kb_get_product",
        "kb_search",
        "kb_compare_products",
        "kb_category_overview",
        "kb_data_notices",
        "get_loan_product",
        "filter_loan_products",
        "search_loan_kb",
        "get_wealth_or_insurance_product",
        "search_wealth_and_insurance_kb",
        "end_call",
        "escalate_to_human",
    }

    calls: list[tuple[str, str, dict[str, Any] | None]] = []
    async with httpx.AsyncClient(transport=_mock_transport(calls)) as http_client:
        client = BankSessionClient(base_url="http://mock.local", http_client=http_client)

        async def invoke(name: str, arguments: dict[str, Any]) -> dict[str, Any]:
            callback = AsyncMock()
            params = FunctionCallParams(
                function_name=name,
                tool_call_id=f"call_{name}",
                arguments=arguments,
                llm=MagicMock(),
                pipeline_worker=MagicMock(),
                context=MagicMock(),
                result_callback=callback,
                app_resources=client,
            )
            handler = by_name[name].handler
            assert handler is not None
            await handler(params)
            callback.assert_awaited_once()
            return callback.call_args.args[0]

        res_verify = await invoke(
            "verify_customer",
            {"customer_name": "Anjali Sharma", "mobile_no": "7107420369"},
        )
        assert res_verify["success"] is True
        assert "token" not in res_verify["data"]

        res_block = await invoke(
            "block_debit_card",
            {"card_last4": "3257", "block_type": "TEMPORARY", "confirmed": True},
        )
        assert res_block["success"] is True

        res_unblock = await invoke(
            "unblock_credit_card",
            {"card_last4": "0106", "confirmed": True},
        )
        assert res_unblock["status_code"] == 409


@pytest.mark.anyio
async def test_public_rate_tools_work_without_verification() -> None:
    tools_schema = build_bank_tools()
    by_name = {tool.name: tool for tool in tools_schema.standard_tools}
    calls: list[tuple[str, str, dict[str, Any] | None]] = []

    async with httpx.AsyncClient(transport=_mock_transport(calls)) as http_client:
        client = BankSessionClient(base_url="http://mock.local", http_client=http_client)
        assert not client.is_verified

        async def invoke(name: str, arguments: dict[str, Any]) -> dict[str, Any]:
            callback = AsyncMock()
            params = FunctionCallParams(
                function_name=name,
                tool_call_id=f"call_{name}",
                arguments=arguments,
                llm=MagicMock(),
                pipeline_worker=MagicMock(),
                context=MagicMock(),
                result_callback=callback,
                app_resources=client,
            )
            handler = by_name[name].handler
            assert handler is not None
            await handler(params)
            return callback.call_args.args[0]

        fd = await invoke(
            "get_fd_rates",
            {
                "residency": "DOMESTIC",
                "customer_type": "SENIOR_CITIZEN",
                "callable": True,
                "months": 12,
                "days": None,
            },
        )
        assert fd["success"] is True
        assert fd["data"][0]["rate_pct"] == 6.85

        savings = await invoke("get_savings_interest", {"balance": 400000.0})
        assert savings["data"]["total_annual_interest"] == 10250

        transfer = await invoke(
            "get_transfer_charges",
            {"mode": "IMPS", "direction": "OUTWARD", "amount": 50000},
        )
        assert transfer["data"][0]["fee_amount_inr"] == 5

        kb_list = await invoke(
            "kb_filter_products",
            {"category": "savings_account", "zero_balance": True},
        )
        assert kb_list["data"][0]["id"] == "au_digital_savings"

        kb_item = await invoke(
            "kb_get_product",
            {"id": "au_royale_savings", "section": "benefits"},
        )
        assert kb_item["data"]["id"] == "au_royale_savings"

        kb_cmp = await invoke(
            "kb_compare_products",
            {"ids": "au_value_savings,au_royale_savings"},
        )
        assert kb_cmp["success"] is True

        loan_item = await invoke(
            "get_loan_product",
            {"product_id": "lease_rental_discounting"},
        )
        assert loan_item["data"]["id"] == "au_term_loan"

        loan_filtered = await invoke(
            "filter_loan_products",
            {"collateral_required": "no", "no_income_proof_only": True},
        )
        assert loan_filtered["data"]["mode"] == "full"

        loan_search = await invoke(
            "search_loan_kb",
            {"query": "22 carat LTV", "limit": 3},
        )
        assert loan_search["data"][0]["id"] == "au_gold_loan"

        wealth_item = await invoke(
            "get_wealth_or_insurance_product",
            {"product_id": "health_top_up_plan"},
        )
        assert wealth_item["data"]["id"] == "au_health_insurance"

        wealth_search = await invoke(
            "search_wealth_and_insurance_kb",
            {"query": "ARN-124591", "limit": 2},
        )
        assert wealth_search["data"][0]["id"] == "au_mutual_funds"

        # Slabs mode when balance is omitted
        slabs = await invoke("get_savings_interest", {"residency": "DOMESTIC"})
        assert isinstance(slabs["data"], list)
        assert slabs["data"][0]["rate_pct"] == 2.5

        # Zenith Plus Cloud via debit-card tool -> cleans noise + falls back to credit cards
        zenith_from_debit = await invoke("get_debit_card_rates", {"name": "Zenith Plus Cloud"})
        assert zenith_from_debit["data"][0]["card_name"] == "Zenith+ Card"
        assert zenith_from_debit["data"][0]["base_fee_inr"] == 4999
        assert zenith_from_debit["resolved_category"] == "CREDIT_CARD"

        # search_rates with wrong type filter -> strips 'cloud' and drops type filter on fallback
        zenith_search = await invoke(
            "search_rates",
            {"q": "zenith plus cloud", "type": "DEBIT_CARD", "limit": 5},
        )
        assert zenith_search["data"][0]["canonical_name"] == "Zenith+ Card"

        # Credit card KB details & FTS search
        laksya_details = await invoke(
            "get_credit_card_details",
            {"name": "Lakshya Credit Card"},
        )
        assert laksya_details["data"]["card_name"] == "AU Laksya Credit Card"
        assert laksya_details["data"]["details"]["lounge"]["domestic_visits_per_year"] == 8

        laksya_search = await invoke(
            "search_credit_card_kb",
            {"q": "lounge 50000", "limit": 5},
        )
        assert laksya_search["data"][0]["card_name_norm"] == "laksya"


@pytest.mark.anyio
async def test_end_call_requires_confirmation_and_queues_graceful_disconnect() -> None:
    tools_schema = build_bank_tools()
    by_name = {tool.name: tool for tool in tools_schema.standard_tools}
    end_reasons: list[str] = []

    async with httpx.AsyncClient(transport=_mock_transport([])) as http_client:
        client = BankSessionClient(
            base_url="http://mock.local",
            http_client=http_client,
            on_end_call=end_reasons.append,
        )
        mock_worker = MagicMock()
        mock_worker.queue_frames = AsyncMock(return_value=None)

        async def invoke_end_call(arguments: dict[str, Any]):
            callback = AsyncMock()
            params = FunctionCallParams(
                function_name="end_call",
                tool_call_id="call_end_1",
                arguments=arguments,
                llm=MagicMock(),
                pipeline_worker=mock_worker,
                context=MagicMock(),
                result_callback=callback,
                app_resources=client,
            )
            await by_name["end_call"].handler(params)
            return callback.call_args

        # Unconfirmed call must not queue EndFrame or trigger callback
        unconfirmed = await invoke_end_call(
            {"confirmed": False, "farewell_message": "Bye", "reason": "customer_satisfied"}
        )
        assert unconfirmed.args[0]["success"] is False
        assert unconfirmed.args[0]["status"] == "confirmation_required"
        assert end_reasons == []
        mock_worker.queue_frames.assert_not_called()

        # Confirmed call returns run_llm=False and queues TTSSpeakFrame + EndFrame on context update
        confirmed = await invoke_end_call(
            {
                "confirmed": True,
                "farewell_message": "AU Bank में कॉल करने के लिए धन्यवाद, आपका दिन शुभ हो।",
                "reason": "customer_satisfied",
            }
        )
        assert confirmed.args[0]["success"] is True
        assert confirmed.args[0]["status"] == "disconnecting"
        props: FunctionCallResultProperties = confirmed.kwargs["properties"]
        assert props.run_llm is False
        assert props.on_context_updated is not None

        await props.on_context_updated()

        assert end_reasons == ["customer_satisfied"]
        mock_worker.queue_frames.assert_awaited_once()
        queued = mock_worker.queue_frames.call_args.args[0]
        assert isinstance(queued[0], TTSSpeakFrame)
        assert queued[0].interruptible is False
        assert "AU Bank" in queued[0].text
        assert isinstance(queued[1], EndFrame)
        assert queued[1].reason == "customer_satisfied"


@pytest.mark.anyio
async def test_escalate_to_human_logs_unresolved_and_optional_disconnect() -> None:
    tools_schema = build_bank_tools()
    by_name = {tool.name: tool for tool in tools_schema.standard_tools}
    recorded_escalations: list[dict[str, Any]] = []
    end_reasons: list[str] = []

    def fake_on_escalate(**kwargs) -> dict[str, Any]:
        entry = {
            "escalation_id": f"esc_test_{len(recorded_escalations) + 1}",
            "escalated_at": "2026-12-18T12:00:00+00:00",
            "turn_index": 4,
            "resolution_status": "UNRESOLVED",
            **kwargs,
        }
        recorded_escalations.append(entry)
        return entry

    async with httpx.AsyncClient(transport=_mock_transport([])) as http_client:
        client = BankSessionClient(
            base_url="http://mock.local",
            http_client=http_client,
            on_end_call=end_reasons.append,
            on_escalate=fake_on_escalate,
        )
        mock_worker = MagicMock()
        mock_worker.queue_frames = AsyncMock(return_value=None)

        async def invoke_escalate(arguments: dict[str, Any]):
            callback = AsyncMock()
            params = FunctionCallParams(
                function_name="escalate_to_human",
                tool_call_id="call_esc_1",
                arguments=arguments,
                llm=MagicMock(),
                pipeline_worker=mock_worker,
                context=MagicMock(),
                result_callback=callback,
                app_resources=client,
            )
            await by_name["escalate_to_human"].handler(params)
            return callback.call_args

        # Escalate without disconnecting keeps session open
        stay_open = await invoke_escalate(
            {
                "department": "CARDS_TEAM",
                "reason_category": "LOW_CONFIDENCE",
                "unresolved_query": "Zenith+ Credit Card reward & lounge benefits",
                "context_summary": "Caller asked about Zenith+ Credit Card features. Rates returned ₹4,999 annual fee, but credit_card_kb had no entry for Zenith+.",
                "recognized_intent": "credit_card_features",
                "urgency": "NORMAL",
                "caller_confirmed": False,
                "disconnect_after": False,
            }
        )
        assert stay_open.args[0]["success"] is True
        assert stay_open.args[0]["status"] == "ESCALATED_UNRESOLVED"
        assert stay_open.args[0]["data"]["escalation_id"] == "esc_test_1"
        assert len(recorded_escalations) == 1
        assert end_reasons == []
        mock_worker.queue_frames.assert_not_called()

        # Escalate with caller_confirmed=True and disconnect_after=True speaks handoff & ends call
        handoff = await invoke_escalate(
            {
                "department": "GRIEVANCE_REDRESSAL",
                "reason_category": "CUSTOMER_FRUSTRATION",
                "unresolved_query": "Repeated failed NEFT transfer complaint",
                "context_summary": "Verified caller is frustrated with failed NEFT transfer and requested human callback.",
                "urgency": "HIGH",
                "caller_confirmed": True,
                "disconnect_after": True,
                "farewell_message": "I have logged this urgently for our grievance team. Have a good day.",
            }
        )
        assert handoff.args[0]["data"]["escalation_id"] == "esc_test_2"
        props: FunctionCallResultProperties = handoff.kwargs["properties"]
        assert props.run_llm is False
        assert props.on_context_updated is not None
        await props.on_context_updated()

        assert end_reasons == ["human_transfer_agreed"]
        mock_worker.queue_frames.assert_awaited_once()
        queued = mock_worker.queue_frames.call_args.args[0]
        assert isinstance(queued[0], TTSSpeakFrame)
        assert isinstance(queued[1], EndFrame)
        assert queued[1].reason == "human_transfer_agreed"
