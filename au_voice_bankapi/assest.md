# Assets (Loans) Knowledge Base (`assets_kb.db`) — Voice Agent Tool Guide

Reference for wiring the AI voice agent (`auvoice`) to the **AU Small Finance Bank Assets (Loans) Knowledge Base**, covering **9 loan portfolios** and **24 nested sub-products** stored in hybrid SQLite (`loan_products` JSON + indexed virtual generated columns + `loan_sub_products` + `loan_products_fts` FTS5 `porter unicode61`).

---

## 1. Endpoints & Connection

- **Base URLs:**
  - EC2 internal (`auvoice` on same VM): `http://localhost:8080`
  - Public HTTPS (via Caddy): `https://13.201.186.110.sslip.io/bank`
  - Local dev: `http://localhost:3020`
- **Auth:** **None required** (public read-only product knowledge base).
- **Interactive Swagger UI:** `https://13.201.186.110.sslip.io/bank/docs` (section **Assets (Loans) Knowledge Base**)

| Tool Function | HTTP Endpoint | Purpose |
| :--- | :--- | :--- |
| `get_loan_product(product_id)` | `GET /api/v1/assets/products/{id}` | Lookup by parent portfolio ID (`au_personal_loan`) **or** child sub-product ID (`lease_rental_discounting`, `tractor_loan`) |
| `filter_loan_products(...)` | `GET /api/v1/assets/products` | Structured SQL filter over indexed virtual columns (`category`, `collateral_required`, `no_credit_history_ok`, `no_income_proof_only`, `min_amount_lte`, `age`) |
| `search_loan_kb(query, limit=3)` | `GET /api/v1/assets/search?q=...&limit=3` | FTS5 `porter unicode61` + `bm25` full-text search across benefits, eligibility, FAQs, closure docs, and sub-products |

---

## 2. How the Voice Agent Should Choose the Right Tool

### Step 1: Did the caller name a specific loan or sub-product? → `get_loan_product`
Use `GET /api/v1/assets/products/{id}` when the product/sub-product is known:
- *"Tell me about Personal Loan / foreclosure charges / processing fee"* → `au_personal_loan`
- *"How does Lease Rental Discounting (LRD) work?"* → `lease_rental_discounting` *(resolves automatically to parent `au_term_loan` and highlights `matched_sub_product` with `escrow_repayment: true`)*
- *"What is a Home Top-Up Loan / Overdraft Facility / Cash Credit / Tractor Loan?"* → `home_top_up_loan`, `overdraft_facility`, `cash_credit`, `tractor_loan`

### Step 2: Did the caller ask by eligibility, collateral, age, or amount? → `filter_loan_products`
Use `GET /api/v1/assets/products` with query params:
- *"Which loans don't need collateral / security?"* → `?collateral_required=no` *(automatically includes both `'no'` and `'conditional'`, returning `au_personal_loan`, `au_working_capital_loans` Overdraft up to ₹2 Cr, and `au_term_loan`)*
- *"Can I get a loan with no credit history / first-time borrower?"* → `?no_credit_history_ok=true` *(returns `au_vehicle_loan`, `au_loan_against_vehicle`, `au_business_vehicle_loan`)*
- *"Which loan can I get without income proof?"* → `?no_income_proof_only=true` *(returns `au_gold_loan` up to ₹10 lakh)*
- *"Am I eligible at age 65?"* → `?age=65`
- *"Loan starting at ₹25,000 or less?"* → `?min_amount_lte=25000`

**Token-efficiency rule (built into the API):**
- If **> 2** products match, `data.mode` is `"compact"` (`id`, `name`, `category`, `overview`, `collateral`, `loan_terms`, `sub_products[].name`) so the LLM context stays small. Follow up with `get_loan_product(id)` once the caller picks one.
- If **≤ 2** products match, `data.mode` is `"full"` and returns complete payloads immediately.

### Step 3: Did the caller ask a free-text / keyword question? → `search_loan_kb`
Use `GET /api/v1/assets/search?q=...&limit=3` for open questions:
- *"What documents do I get when closing my vehicle loan?"* → `?q=RTO+NOC`
- *"What is the LTV and gold purity for Gold Loan?"* → `?q=22+carat+LTV`
- *"Can an unregistered Kirana shop get a business loan?"* → `?q=Kirana+unregistered`
- *"What about student two-wheeler offers or pre-approved car loan?"* → `?q=student+two+wheeler`

> **Deduplication note:** `au_vehicle_loan` and `au_business_vehicle_loan` share ~90% content. `search_loan_kb` automatically deduplicates `au_business_vehicle_loan` unless the query explicitly contains `student`, `pre-approved`, or `business`.

### Combining with Rates at a Glance (`/api/v1/rates/loans`)
- **`/api/v1/assets/*`** holds qualitative & eligibility rules: collateral, LTV, gold purity, tenure limits, foreclosure rules, processing fees, documents required, closure NOC docs, sub-products, and FAQs.
- **`GET /api/v1/rates/loans`** (from `rate_at_glance.db`) holds the official **Rates at a Quick Glance** interest rate schedule (`max_rate_pct`, `rate_display`, `processing_charges`) by loan variant. Call both when a caller asks for exact interest rates alongside eligibility!

---

## 3. OpenAI / Pipecat Tool Definitions

```json
[
  {
    "type": "function",
    "function": {
      "name": "get_loan_product",
      "description": "Fetch full details of an AU Bank loan portfolio or sub-product (eligibility, collateral, tenure, processing fees, foreclosure rules, documents, FAQs). Accepts parent IDs (e.g. au_personal_loan, au_gold_loan) or sub-product IDs (e.g. lease_rental_discounting, overdraft_facility, tractor_loan).",
      "parameters": {
        "type": "object",
        "properties": {
          "product_id": {
            "type": "string",
            "description": "Parent loan ID or sub-product ID"
          }
        },
        "required": ["product_id"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "filter_loan_products",
      "description": "Filter AU Bank loan portfolios by category, collateral requirement, no-credit-history eligibility, no-income-proof eligibility, minimum amount, or borrower age.",
      "parameters": {
        "type": "object",
        "properties": {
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
              "gold_loan"
            ]
          },
          "collateral_required": {
            "type": "string",
            "enum": ["yes", "no", "conditional"],
            "description": "Pass 'no' to include both unsecured ('no') and conditional collateral-free facilities like Working Capital Overdraft up to Rs 2 Cr"
          },
          "no_credit_history_ok": {
            "type": "boolean",
            "description": "True to find loans available without prior credit history"
          },
          "no_income_proof_only": {
            "type": "boolean",
            "description": "True to find loans available without income proof (e.g. Gold Loan up to Rs 10 lakh)"
          },
          "min_amount_lte": {
            "type": "number",
            "description": "Maximum allowed minimum-loan threshold in INR"
          },
          "age": {
            "type": "integer",
            "description": "Borrower age in years"
          }
        }
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "search_loan_kb",
      "description": "Full-text search across all AU Bank loan portfolios, FAQs, closure documents, collateral rules, and sub-products.",
      "parameters": {
        "type": "object",
        "properties": {
          "query": {
            "type": "string",
            "description": "Keywords from the caller's question (e.g. 'RTO NOC', '22 carat LTV', 'Kirana unregistered')"
          },
          "limit": {
            "type": "integer",
            "minimum": 1,
            "maximum": 9,
            "default": 3
          }
        },
        "required": ["query"]
      }
    }
  }
]
```

---

## 4. Python Client Snippet

```python
import httpx

class AssetsKBClient:
    def __init__(self, base_url: str = "http://localhost:8080"):
        self.base_url = base_url.rstrip("/")
        self.http = httpx.AsyncClient(timeout=5.0)

    async def get_loan_product(self, product_id: str) -> dict:
        res = await self.http.get(f"{self.base_url}/api/v1/assets/products/{product_id}")
        return res.json()

    async def filter_loan_products(self, **params) -> dict:
        clean = {
            k: str(v).lower() if isinstance(v, bool) else v
            for k, v in params.items()
            if v is not None
        }
        res = await self.http.get(f"{self.base_url}/api/v1/assets/products", params=clean)
        return res.json()

    async def search_loan_kb(self, query: str, limit: int = 3) -> dict:
        res = await self.http.get(
            f"{self.base_url}/api/v1/assets/search",
            params={"q": query, "limit": limit},
        )
        return res.json()
```

---

## 5. Product & Sub-Product ID Cheat Sheet (9 Portfolios, 24 Sub-Products)

| Parent ID (`category`) | Child Sub-Product IDs |
| :--- | :--- |
| `au_personal_loan` (`personal_loan`) | *(none)* |
| `au_home_loan` (`home_loan`) | `home_purchase_loan`, `home_construction_loan`, `home_improvement_loan`, `home_loan_balance_transfer`, `home_top_up_loan`, `land_purchase_construction_loan` |
| `au_vehicle_loan` (`vehicle_loan`) | `car_loan`, `two_wheeler_loan`, `commercial_vehicle_loan`, `tractor_loan`, `construction_equipment_loan` |
| `au_loan_against_vehicle` (`loan_against_vehicle`) | `loan_against_car`, `loan_against_commercial_vehicle`, `loan_against_tractor`, `loan_against_construction_equipment` |
| `au_micro_business_loan` (`micro_business_loan`) | *(none)* |
| `au_working_capital_loans` (`working_capital_loan`) | `cash_credit`, `overdraft_facility` |
| `au_term_loan` (`business_term_loan`) | `business_term_loan`, `lease_rental_discounting` |
| `au_business_vehicle_loan` (`business_vehicle_loan`) | `business_car_loan`, `business_two_wheeler_loan`, `business_commercial_vehicle_loan`, `business_tractor_loan`, `business_construction_equipment_loan` |
| `au_gold_loan` (`gold_loan`) | *(none)* |

---

## 6. Voice-Agent Guardrails

1. **Speak numbers naturally:** Convert `1500000` → *"₹15 lakh"*, `20000000` → *"₹2 crore"*, `1000000` → *"₹10 lakh"*.
2. **State conditions accurately:**
   - For Personal Loan foreclosure, mention all 3 windows (`not allowed before 6 months`, `5% for 6–12 months`, `3% after 12 months`).
   - For Working Capital Overdraft, clarify that collateral-free OD up to ₹2 crore is conditional/subject to eligibility.
   - For Gold Loan, mention `18–22 carats` purity, up to `84%` LTV, and no income proof up to `₹10 lakh`.
3. **Never hallucinate missing interest rates:** If `interest_rate_min_pct_pa` is `null` in `assets_kb.db`, call `GET /api/v1/rates/loans` or explain that final rates depend on profile/assessment.
