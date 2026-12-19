"""Per-call HTTP session client for the AU Bank Mock Bank API."""

from __future__ import annotations

import re
from collections.abc import Callable
from typing import Any

import httpx
from loguru import logger


def normalize_mobile(raw: str) -> str:
    """Normalize a spoken or formatted Indian mobile number to 10 digits when possible."""
    digits = re.sub(r"\D", "", raw or "")
    if len(digits) == 12 and digits.startswith("91"):
        return digits[2:]
    if len(digits) == 11 and digits.startswith("0"):
        return digits[1:]
    return digits


class BankSessionClient:
    """Manages per-call customer authentication and authenticated Mock Bank API calls.

    Keeps the Bearer token and ``cif_id`` strictly inside Python session state so
    they are never exposed to or passed by the LLM.
    """

    def __init__(
        self,
        base_url: str = "http://localhost:8080",
        *,
        timeout: float = 5.0,
        http_client: httpx.AsyncClient | None = None,
        on_end_call: Callable[[str], None] | None = None,
        on_escalate: Callable[..., dict[str, Any]] | None = None,
    ) -> None:
        self.base_url = base_url.rstrip("/")
        self.token: str | None = None
        self.cif_id: str | None = None
        self.customer_name: str | None = None
        self._owns_client = http_client is None
        self.http = http_client or httpx.AsyncClient(timeout=timeout)
        self.on_end_call = on_end_call
        self.on_escalate = on_escalate

    @property
    def is_verified(self) -> bool:
        """Return whether the caller has been verified in this session."""
        return bool(self.token and self.cif_id)

    async def aclose(self) -> None:
        """Close the underlying HTTP client if owned by this session."""
        if self._owns_client:
            await self.http.aclose()

    async def _request(
        self,
        method: str,
        path: str,
        *,
        auth_required: bool = True,
        json_body: dict[str, Any] | None = None,
        params: dict[str, Any] | None = None,
    ) -> dict[str, Any]:
        """Execute a bank API request with uniform auth, error, and JSON handling."""
        headers: dict[str, str] = {}
        if auth_required:
            if not self.is_verified:
                return {
                    "success": False,
                    "status_code": 401,
                    "error": (
                        "Caller is not verified yet. Ask for their full name and "
                        "10-digit registered mobile number and call verify_customer first."
                    ),
                }
            headers["Authorization"] = f"Bearer {self.token}"

        url = f"{self.base_url}{path}"
        try:
            response = await self.http.request(
                method,
                url,
                headers=headers,
                json=json_body,
                params=params,
            )
        except httpx.HTTPError as exc:
            logger.warning(f"Bank API request failed ({method} {path}): {exc}")
            return {
                "success": False,
                "status_code": 503,
                "error": "Bank service is temporarily unreachable. Offer to transfer to a human agent.",
            }

        try:
            payload = response.json()
        except ValueError:
            payload = {"success": False, "error": response.text or "Invalid JSON response"}

        if isinstance(payload, dict):
            payload.setdefault("status_code", response.status_code)
            if response.status_code >= 400 and "success" not in payload:
                payload["success"] = False
            return payload

        return {
            "success": response.status_code < 400,
            "status_code": response.status_code,
            "data": payload,
        }

    async def verify_customer(self, customer_name: str, mobile_no: str) -> dict[str, Any]:
        """Verify caller identity and store session credentials while redacting the token."""
        normalized_mobile = normalize_mobile(mobile_no)
        result = await self._request(
            "POST",
            "/api/v1/auth/verify",
            auth_required=False,
            json_body={
                "customer_name": customer_name.strip(),
                "mobile_no": normalized_mobile,
            },
        )
        data = result.get("data")
        if result.get("success") and isinstance(data, dict):
            self.token = data.pop("token", None)
            self.cif_id = data.get("cif_id")
            self.customer_name = data.get("customer_name")
        return result

    async def get_accounts(self) -> dict[str, Any]:
        """Fetch fresh savings account balances for the verified customer."""
        return await self._request("GET", f"/api/v1/customers/{self.cif_id}/accounts")

    async def get_account_transactions(
        self,
        account_last4: str,
        *,
        limit: int = 5,
        txn_type: str | None = None,
    ) -> dict[str, Any]:
        """Fetch recent transactions for a specific savings account by last 4 digits."""
        clamped_limit = max(1, min(50, int(limit)))
        params: dict[str, Any] = {"limit": clamped_limit}
        if txn_type in ("CREDIT", "DEBIT"):
            params["type"] = txn_type
        last4 = re.sub(r"\D", "", account_last4 or "")[-4:]
        return await self._request(
            "GET",
            f"/api/v1/customers/{self.cif_id}/accounts/{last4}/transactions",
            params=params,
        )

    async def get_transactions(
        self,
        *,
        limit: int = 5,
        txn_type: str | None = None,
    ) -> dict[str, Any]:
        """Fetch recent transactions across all accounts for the verified customer."""
        clamped_limit = max(1, min(50, int(limit)))
        params: dict[str, Any] = {"limit": clamped_limit}
        if txn_type in ("CREDIT", "DEBIT"):
            params["type"] = txn_type
        return await self._request(
            "GET",
            f"/api/v1/customers/{self.cif_id}/transactions",
            params=params,
        )

    async def get_cards(self) -> dict[str, Any]:
        """Fetch fresh debit and credit card statuses and channel controls."""
        return await self._request("GET", f"/api/v1/customers/{self.cif_id}/cards")

    async def get_fd(self) -> dict[str, Any]:
        """Fetch Fixed Deposit details for the verified customer."""
        return await self._request("GET", f"/api/v1/customers/{self.cif_id}/fd")

    async def get_loans(self) -> dict[str, Any]:
        """Fetch Loan / EMI details for the verified customer."""
        return await self._request("GET", f"/api/v1/customers/{self.cif_id}/loans")

    @staticmethod
    def _confirmation_required() -> dict[str, Any]:
        return {
            "success": False,
            "status_code": 428,
            "error": (
                "Explicit caller confirmation is required before changing or blocking a card. "
                "State the action, card last 4 digits, and block type clearly, and ask for an explicit yes."
            ),
        }

    async def update_debit_card_controls(
        self,
        *,
        confirmed: bool,
        card_last4: str | None = None,
        ecom_enabled: bool | None = None,
        pos_enabled: bool | None = None,
        atm_enabled: bool | None = None,
    ) -> dict[str, Any]:
        """Update debit card ECOM, POS, or ATM channel controls."""
        if not confirmed:
            return self._confirmation_required()
        body: dict[str, Any] = {"confirmed": True}
        if card_last4:
            body["card_last4"] = card_last4.strip()
        if ecom_enabled is not None:
            body["ecom_enabled"] = ecom_enabled
        if pos_enabled is not None:
            body["pos_enabled"] = pos_enabled
        if atm_enabled is not None:
            body["atm_enabled"] = atm_enabled
        return await self._request(
            "PATCH",
            f"/api/v1/customers/{self.cif_id}/debit-cards/controls",
            json_body=body,
        )

    async def card_action(
        self,
        *,
        card_kind: str,
        action: str,
        confirmed: bool,
        block_type: str | None = None,
        card_last4: str | None = None,
    ) -> dict[str, Any]:
        """Block or unblock a debit or credit card after explicit caller confirmation."""
        if not confirmed:
            return self._confirmation_required()
        body: dict[str, Any] = {"confirmed": True}
        if block_type:
            body["block_type"] = block_type
        if card_last4:
            body["card_last4"] = card_last4.strip()
        return await self._request(
            "POST",
            f"/api/v1/customers/{self.cif_id}/{card_kind}/{action}",
            json_body=body,
        )

    @staticmethod
    def _compact_params(**kwargs: Any) -> dict[str, Any] | None:
        cleaned: dict[str, Any] = {}
        for key, value in kwargs.items():
            if value is None or value == "":
                continue
            if isinstance(value, bool):
                cleaned[key] = "true" if value else "false"
            else:
                cleaned[key] = value
        return cleaned or None

    async def get_public(
        self, path: str, **query_params: Any
    ) -> dict[str, Any]:
        """Query a public, unauthenticated bank API endpoint."""
        return await self._request(
            "GET",
            path,
            auth_required=False,
            params=self._compact_params(**query_params),
        )

    async def get_public_rate(
        self, path: str, **query_params: Any
    ) -> dict[str, Any]:
        """Query a public, unauthenticated ``/api/v1/rates/*`` endpoint."""
        return await self.get_public(path, **query_params)
