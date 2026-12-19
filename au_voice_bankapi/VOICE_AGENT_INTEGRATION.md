# Voice Agent (`auvoice`) Integration Guide

Reference for wiring the AI voice agent to the **AU Voice Mock Bank API** (`mock-bank`).

---

## 1. Connection & OpenAPI Reference

- **Internal URL (EC2 same-host, recommended):** `http://localhost:8080`
- **Public HTTPS URL (via Caddy):** `https://13.201.186.110.sslip.io/bank`
- **Local Dev URL:** `http://localhost:3020`
- **Interactive Docs (Swagger UI):** `https://13.201.186.110.sslip.io/bank/docs` (or `http://localhost:8080/docs`)
- **OpenAPI 3.0 Spec:** `https://13.201.186.110.sslip.io/bank/openapi.yaml` (repo: `openapi.yaml`)

---

## 2. Session & Auth Architecture

Do **not** let the LLM pass raw base URLs, `Authorization` Bearer tokens, or `cif_id`s. Keep them in `auvoice`'s per-call Python session state:

1. Ask caller for **full name** and **10-digit mobile number**.
2. Call `POST /api/v1/auth/verify` with `{ "customer_name": "...", "mobile_no": "..." }`.
3. Store `data.token` and `data.cif_id` in call-session state.
4. Inject `data.context` directly into the LLM's system/conversation context so most read questions (balances, multi-account breakdown, last 5 txns per account, salary account check, linked debit card, FD, loan, card flags) require **0 extra API calls**.
5. For any mid-call refresh or card-control mutation, `auvoice`'s HTTP wrapper injects `Authorization: Bearer <token>` and `{cif_id}` automatically.

---

## 3. Tool Definitions for the LLM

| Tool Name | HTTP Method & Path | Arguments from LLM | When to Use |
| :--- | :--- | :--- | :--- |
| `verify_customer` | `POST /api/v1/auth/verify` | `customer_name`, `mobile_no` | First step before sharing any account data |
| `get_accounts` | `GET /api/v1/customers/{cif_id}/accounts` | *(none)* | Fresh savings balance check mid-call |
| `get_account_transactions` | `GET /api/v1/customers/{cif_id}/accounts/{account_ref}/transactions` | `account_last4`, `limit` *(1–50, default 5)*, `type` *(`CREDIT` \| `DEBIT`, optional)* | Filtered or >5 transactions for one account |
| `get_transactions` | `GET /api/v1/customers/{cif_id}/transactions` | `limit` *(1–50, default 5)*, `type` *(`CREDIT` \| `DEBIT`, optional)* | Recent transactions across all accounts |
| `get_cards` | `GET /api/v1/customers/{cif_id}/cards` | *(none)* | Fresh check of card status or `ecom`/`pos`/`atm` flags |
| `get_fd` | `GET /api/v1/customers/{cif_id}/fd` | *(none)* | Fresh Fixed Deposit details |
| `get_loans` | `GET /api/v1/customers/{cif_id}/loans` | *(none)* | Fresh Loan / EMI details |
| `update_debit_card_controls` | `PATCH /api/v1/customers/{cif_id}/debit-cards/controls` | `ecom_enabled`, `pos_enabled`, `atm_enabled`, `card_last4` *(optional)*, `confirmed` | Enable/disable channels **after caller confirmation** |
| `block_debit_card` | `POST /api/v1/customers/{cif_id}/debit-cards/block` | `block_type` *(`TEMPORARY` \| `PERMANENT`)*, `card_last4` *(optional)*, `confirmed` | Block debit card **after caller confirmation** |
| `unblock_debit_card` | `POST /api/v1/customers/{cif_id}/debit-cards/unblock` | `card_last4` *(optional)*, `confirmed` | Unblock `TEMPORARY` debit block **after confirmation** |
| `block_credit_card` | `POST /api/v1/customers/{cif_id}/credit-cards/block` | `block_type` *(`TEMPORARY` \| `PERMANENT`)*, `card_last4` *(optional)*, `confirmed` | Block credit card **after caller confirmation** |
| `unblock_credit_card` | `POST /api/v1/customers/{cif_id}/credit-cards/unblock` | `card_last4` *(optional)*, `confirmed` | Unblock `TEMPORARY` credit block **after confirmation** |

> **Note on Audit Logs:** `POST /api/v1/auth/verify` and all card-control/block/unblock endpoints write to `audit_logs` automatically on the Go backend. Only call `POST /api/v1/audit/logs` directly if you want to log escalations or non-API events.

---

## 4. OpenAI / Pipecat Function Schema Snippet

```json
[
  {
    "type": "function",
    "function": {
      "name": "verify_customer",
      "description": "Verify the caller using their full name and registered 10-digit mobile number. Must succeed before accessing or speaking any account details.",
      "parameters": {
        "type": "object",
        "properties": {
          "customer_name": { "type": "string", "description": "Caller's full name (e.g. Anjali Sharma)" },
          "mobile_no": { "type": "string", "description": "Caller's 10-digit registered mobile number" }
        },
        "required": ["customer_name", "mobile_no"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "get_account_transactions",
      "description": "Fetch recent transactions for a specific savings account using its last 4 digits.",
      "parameters": {
        "type": "object",
        "properties": {
          "account_last4": { "type": "string", "description": "Last 4 digits of the savings account (e.g. 0008)" },
          "limit": { "type": "integer", "minimum": 1, "maximum": 50, "default": 5 },
          "type": { "type": "string", "enum": ["CREDIT", "DEBIT"] }
        },
        "required": ["account_last4"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "get_cards",
      "description": "Fetch fresh debit and credit card statuses and ECOM/POS/ATM channel controls.",
      "parameters": { "type": "object", "properties": {} }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "update_debit_card_controls",
      "description": "Enable or disable debit card ECOM, POS, or ATM channels. Only call with confirmed=true after explicit caller confirmation.",
      "parameters": {
        "type": "object",
        "properties": {
          "card_last4": { "type": "string" },
          "ecom_enabled": { "type": "boolean" },
          "pos_enabled": { "type": "boolean" },
          "atm_enabled": { "type": "boolean" },
          "confirmed": { "type": "boolean" }
        },
        "required": ["confirmed"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "block_debit_card",
      "description": "Block the customer's debit card temporarily or permanently. Only call with confirmed=true after explicit caller confirmation.",
      "parameters": {
        "type": "object",
        "properties": {
          "card_last4": { "type": "string" },
          "block_type": { "type": "string", "enum": ["TEMPORARY", "PERMANENT"] },
          "confirmed": { "type": "boolean" }
        },
        "required": ["block_type", "confirmed"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "unblock_debit_card",
      "description": "Unblock a temporarily blocked debit card. Fails with 409 if permanently blocked. Only call with confirmed=true after explicit confirmation.",
      "parameters": {
        "type": "object",
        "properties": {
          "card_last4": { "type": "string" },
          "confirmed": { "type": "boolean" }
        },
        "required": ["confirmed"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "block_credit_card",
      "description": "Block the customer's credit card temporarily or permanently. Only call with confirmed=true after explicit caller confirmation.",
      "parameters": {
        "type": "object",
        "properties": {
          "card_last4": { "type": "string" },
          "block_type": { "type": "string", "enum": ["TEMPORARY", "PERMANENT"] },
          "confirmed": { "type": "boolean" }
        },
        "required": ["block_type", "confirmed"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "unblock_credit_card",
      "description": "Unblock a temporarily blocked credit card. Fails with 409 if permanently blocked. Only call with confirmed=true after explicit confirmation.",
      "parameters": {
        "type": "object",
        "properties": {
          "card_last4": { "type": "string" },
          "confirmed": { "type": "boolean" }
        },
        "required": ["confirmed"]
      }
    }
  }
]
```

---

## 5. Minimal Python Session Wrapper Pattern

```python
import httpx

class BankSessionClient:
    def __init__(self, base_url: str = "http://localhost:8080"):
        self.base_url = base_url.rstrip("/")
        self.token: str | None = None
        self.cif_id: str | None = None
        self.http = httpx.AsyncClient(timeout=5.0)

    def _headers(self) -> dict[str, str]:
        if not self.token:
            raise RuntimeError("Customer not verified yet")
        return {"Authorization": f"Bearer {self.token}"}

    async def verify_customer(self, customer_name: str, mobile_no: str) -> dict:
        res = await self.http.post(
            f"{self.base_url}/api/v1/auth/verify",
            json={"customer_name": customer_name, "mobile_no": mobile_no},
        )
        body = res.json()
        if res.status_code == 200 and body.get("success"):
            self.token = body["data"]["token"]
            self.cif_id = body["data"]["cif_id"]
        return body

    async def get_account_transactions(self, account_last4: str, limit: int = 5, type: str | None = None) -> dict:
        params = {"limit": limit}
        if type:
            params["type"] = type
        res = await self.http.get(
            f"{self.base_url}/api/v1/customers/{self.cif_id}/accounts/{account_last4}/transactions",
            headers=self._headers(),
            params=params,
        )
        return res.json()

    async def update_debit_card_controls(self, **payload) -> dict:
        res = await self.http.patch(
            f"{self.base_url}/api/v1/customers/{self.cif_id}/debit-cards/controls",
            headers=self._headers(),
            json=payload,
        )
        return res.json()

    async def card_action(self, card_kind: str, action: str, payload: dict) -> dict:
        # card_kind: "debit-cards" | "credit-cards", action: "block" | "unblock"
        res = await self.http.post(
            f"{self.base_url}/api/v1/customers/{self.cif_id}/{card_kind}/{action}",
            headers=self._headers(),
            json=payload,
        )
        return res.json()
```

---

## 6. System Prompt Rules for the Voice Agent

Include these instructions in `auvoice`'s system prompt:

1. **Identity Gate:**
   - Never share balances, transactions, FD, loan, or card information until `verify_customer(customer_name, mobile_no)` succeeds.
   - Ask for both **full name** and **10-digit registered mobile number**.
2. **Explicit Confirmation Before Any Write (`confirmed: true`):**
   - Before calling `update_debit_card_controls`, `block_debit_card`, `unblock_debit_card`, `block_credit_card`, or `unblock_credit_card`, clearly repeat the action, card last 4 digits, and block type (`TEMPORARY` vs `PERMANENT`) and wait for explicit confirmation from the caller.
   - Warn the caller that a `PERMANENT` block cannot be undone.
3. **Multi-Account & Salary Account Handling:**
   - Customers can have 1–3 savings accounts. Always distinguish accounts by `last4` and `account_type` (`BSBDA`, `Digital`, `Vikaas`, `Value`, `Platinum`, `Royale`).
   - To identify a salary account, check `recent_transactions` on each account for `"Salary Credit"`.
   - Each account's linked debit card product (`Visa Gold`, `RuPay Platinum`, etc.) is in `savings_accounts[].linked_debit_card`.
4. **Vector DB vs. API Split:**
   - Use **Mock Bank tools** for customer numbers: balances, recent transactions, EMIs, FD details, and card statuses/controls.
   - Use the **Vector DB KB** (querying with the customer's `account_type`) for minimum balance rules, variant benefits, and general hold/charge policies.
5. **Strict Scope Boundaries (No Hallucinations):**
   - You **cannot** transfer money, process payments, or update a customer's mobile number. Politely decline and offer escalation to a human agent.
   - If the customer asks about hold amounts or minimum-balance penalty deductions not present in recent transactions, report honestly what is visible in the account and recent transactions instead of guessing.
6. **Voice-Friendly Formatting:**
   - Refer to accounts and cards by their **last 4 digits** only.
   - Convert ISO dates (`2026-12-27`) into natural spoken dates (`27 December 2026`).
   - Read amounts naturally in Indian rupees.
7. **Error Handling:**
   - `401` on `verify_customer` → politely re-ask full name and mobile number.
   - `409` on `unblock_*` → inform the caller the card is permanently blocked and requires re-issuance via human support.
   - `428` → ask the caller to confirm explicitly before retrying with `confirmed: true`.

---

## 7. Quick Test Customers (from `data/customerData.csv`)

- **Anjali Sharma** | Mobile: `7107420369` | CIF: `CIF100001`
  - 2 Savings Accounts (`0001` Digital, `0002` Digital), FD, Loan, Debit Card `3257` (`RuPay Platinum`), Credit Card `0106` (`Zenith+`).
- **Rahul Pillai** | Mobile: `8558990517` | CIF: `CIF100007`
  - 3 Savings Accounts (`0008` Value, `0009` Royale, `0010` BSBDA), FD, Debit Card `7787` (`Visa Gold`), no loan/credit card.

---

## 8. Public Rates & Charges Endpoints (No Auth Required)

Use these read-only endpoints (backed by `rate_at_glance.db`, effective `2026-04-23`) for bank-wide rate, fee, minimum-balance, and product questions — even **before** customer verification:

| Voice Query Example | Endpoint & Query Params |
| :--- | :--- |
| *"Rates effective date / disclaimer?"* | `GET /api/v1/rates/meta` |
| *"Tell me about Zenith+ / Royale / Car loan"* (fuzzy speech match) | `GET /api/v1/rates/search?q=zenith+plus&type=CREDIT_CARD` |
| *"Minimum balance for my Value / Royale / BSBDA account?"* | `GET /api/v1/rates/savings/variants?residency=DOMESTIC&variant=Value` |
| *"Savings interest on ₹4 lakh?"* | `GET /api/v1/rates/savings/interest?residency=DOMESTIC&balance=400000` |
| *"Senior citizen FD rate for 1 year?"* | `GET /api/v1/rates/fd?residency=DOMESTIC&customer_type=SENIOR_CITIZEN&callable=true&months=12` |
| *"USD FCNR rate for 2 years?"* | `GET /api/v1/rates/fcnr?currency=USD&years=2` |
| *"New car loan / gold loan / personal loan interest rate?"* | `GET /api/v1/rates/loans?variant=Car+New` |
| *"Medium locker rent at an urban branch?"* | `GET /api/v1/rates/lockers?size=MEDIUM&branch_tier=Urban` |
| *"Zenith+ credit card annual fee & forex markup?"* | `GET /api/v1/rates/credit-cards?name=zenith+` |
| *"Royale debit card fee & waiver conditions?"* | `GET /api/v1/rates/debit-cards?name=royale` |
| *"IMPS outward fee for ₹50,000?"* | `GET /api/v1/rates/transfers?mode=IMPS&direction=OUTWARD&amount=50000` |
| *"Cheque return / late payment / card replacement fee?"* | `GET /api/v1/rates/charges?q=late+payment` *(or `?category=CHEQUE_RETURN&scope=SAVINGS`)* |
