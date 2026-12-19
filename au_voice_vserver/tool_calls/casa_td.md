# CASA & Term Deposit Knowledge Base (`casa_td_kb.db`) — Voice Agent API Guide

Reference for all **public, read-only** product-knowledge endpoints covering **Savings Accounts (17)**, **Current Accounts (10)**, and **Term Deposits (6)** backed by hybrid SQLite + FTS5 (`casa_td_kb.db`, schema `2.0.0`, verified `2026-12-14`).

---

## 1. Quick Overview

- **Base URLs:**
  - EC2 internal (`auvoice` on same VM): `http://localhost:8080`
  - Public HTTPS (via Caddy): `https://13.201.186.110.sslip.io/bank`
  - Local dev: `http://localhost:3020`
- **Auth:** **None required.** All `/api/v1/kb/*` endpoints are public product-knowledge APIs and work both before and after customer verification.
- **Interactive Swagger UI:** `https://13.201.186.110.sslip.io/bank/docs` (section **CASA & TD Knowledge Base**)

---

## 2. How the Voice Agent Should Use These Endpoints

### A. Caller Intent → Endpoint Routing Table

| What the Caller Asks | Endpoint to Call | Why / Key Tip |
| :--- | :--- | :--- |
| *"Which savings accounts have zero balance?"* | `GET /api/v1/kb/products?category=savings_account&zero_balance=true&summary=true` | Always pass `summary=true` when listing multiple accounts so payload stays small |
| *"Which accounts give airport lounge access / cashback / RM?"* | `GET /api/v1/kb/products?lounge=true&summary=true` *(or `cashback=true`, `rm=true`, `locker_discount=true`, `max_amb=10000`)* | Uses indexed SQL filters |
| *"What benefits do I get on AU Royale / Value / Swadesh / Fixed Deposit?"* | `GET /api/v1/kb/products/au_royale_savings?section=benefits` | Use `section=` so you fetch only the relevant slice instead of 30+ fields |
| *"What documents / eligibility are needed for Royale Savings?"* | `GET /api/v1/kb/products/au_royale_savings?section=documents` *(or `section=eligibility`)* | Also returns `flags` (e.g., discontinued notices) |
| *"How much minimum balance & NMC penalty does Value Savings have?"* | `GET /api/v1/kb/products/au_value_savings?section=balance` & `?section=fees` | Pair with `/api/v1/rates/savings/variants` for live tariff confirmation |
| *"Compare AU Value vs AU Royale Savings"* | `GET /api/v1/kb/compare?ids=au_value_savings,au_royale_savings` | Side-by-side comparison of balance, interest, card, lounge, locker, RM, fees, key benefits |
| *"What current accounts / term deposits do you offer? What documents for business current account?"* | `GET /api/v1/kb/category/current_account` *(or `term_deposit`, `savings_account`)* | Returns category overview, shared features, eligibility, documents required, and all product summaries |
| *"Does Senior Citizen Savings still include MediBuddy?"* / *"Any account with zero forex markup?"* | `GET /api/v1/kb/search?q=medibuddy` *(or `q=zero+forex+markup`)* | FTS5 full-text search across names, benefits, eligibility, conditions, and FAQs |
| *"Is AU Women Savings or Swadesh Savings still open?"* | `GET /api/v1/kb/products/au_women_savings?section=status` *(or `/api/v1/kb/flags?status=active_notice`)* | Explicitly flags `onboarding_status: "discontinued"` + `status_note` |

---

### B. Combining All 3 Backend Databases in One Voice Call

1. **Customer Account State (`bank.db`):** `POST /api/v1/auth/verify` gives the caller's live `savings_accounts[].account_type` (e.g. `"Value"`, `"Royale"`, `"BSBDA"`), `balance`, and recent transactions.
2. **Product Features & Rules (`casa_td_kb.db`):** Map `account_type` → `GET /api/v1/kb/products/au_<variant>_savings` (or search `/api/v1/kb/search?q=<account_type>`) to answer **Q8** (*"What benefits do I get with this account?"*), eligibility, documents, lounge rules, locker discounts, and non-maintenance fee rules.
3. **Exact Rate Tables (`rate_at_glance.db`):** Use `/api/v1/rates/*` for exact FD/FCNR/loan interest tables, incremental savings interest calculation (`?balance=`), locker rents, and NEFT/IMPS/RTGS transfer fees.

---

### C. Recommended Tool Definitions for the LLM

| Tool Name | HTTP Method & Path | Arguments from LLM |
| :--- | :--- | :--- |
| `kb_filter_products` | `GET /api/v1/kb/products` | `category` (`savings_account` \| `current_account` \| `term_deposit`), `zero_balance`, `lounge`, `cashback`, `rm`, `locker_discount`, `max_amb`, `status`, `segment`, `summary=true` |
| `kb_get_product` | `GET /api/v1/kb/products/{id}` | `id` (e.g. `au_royale_savings`, `au_royale_business`, `au_fixed_deposit`), `section` *(optional)* |
| `kb_search` | `GET /api/v1/kb/search` | `q` (keywords from caller), `category` *(optional)*, `limit` *(optional, default 10)* |
| `kb_compare_products` | `GET /api/v1/kb/compare` | `ids` (2–5 comma-separated product IDs) |
| `kb_category_overview` | `GET /api/v1/kb/category/{category}` | `category` (`savings_account` \| `current_account` \| `term_deposit`) |
| `kb_data_notices` | `GET /api/v1/kb/flags` | `product_id` *(optional)*, `status` *(optional)* |

---

## 3. Endpoint Reference

### 3.1 `GET /api/v1/kb/products`
Filter across all 33 products (`17` savings, `10` current, `6` term deposits).

- **Query Params:**
  - `category`: `savings_account` | `current_account` | `term_deposit` *(aliases `savings`, `current`, `td` also accepted)*
  - `zero_balance`: `true` | `false`
  - `lounge`: `true` | `false`
  - `cashback`: `true` | `false`
  - `rm`: `true` | `false`
  - `locker_discount`: `true`
  - `max_amb`: integer INR (returns zero-balance products OR products with `min_balance_inr <= max_amb`)
  - `status`: `active` | `discontinued` | `select_branches_only` | `discretionary`
  - `segment`: substring match on `target_segment` (e.g. `NRI`, `Senior`, `Doctor`)
  - `summary`: `true` *(recommended! returns compact `KBProductSummary` objects instead of full nested JSON)*

### 3.2 `GET /api/v1/kb/products/{id}`
Fetches a single product (by exact `id` or case-insensitive `name`) plus any matching `flags` from `kb_data_quality_flags`.

- **Query Param `section` (optional, keeps voice responses fast & concise):**
  - `balance`, `interest`, `debit_card`, `lounge`, `locker`, `cashback`, `fees`, `limits`, `insurance`, `family`, `eligibility`, `documents`, `benefits`, `exclusions`, `conditions`, `ideal`, `faqs`, `status`, `tax`, `nri`

Example (`GET /api/v1/kb/products/au_senior_citizen_savings?section=status`):
```json
{
  "success": true,
  "data": {
    "id": "au_senior_citizen_savings",
    "name": "AU Senior Citizen Savings Account",
    "category": "savings_account",
    "section": "status",
    "data": {
      "onboarding_status": "active",
      "status_note": "Complimentary MediBuddy membership benefit discontinued effective 1 July 2026."
    },
    "flags": [
      {
        "id": "dq_005",
        "severity": "warning",
        "status": "active_notice",
        "product_id": "au_senior_citizen_savings",
        "issue": "Complimentary MediBuddy membership benefit discontinued effective 1 July 2026.",
        "resolution_applied": "Documented cutoff date in status_note and notable_conditions."
      }
    ]
  }
}
```

### 3.3 `GET /api/v1/kb/search`
Full-text FTS5 prefix search across `name`, `target_segment`, `summary_text`, `benefits`, `eligibility`, `documents`, `notable_conditions`, and `faqs`.

- **Query Params:** `q` *(required)*, `category` *(optional)*, `limit` *(1–35, default 10)*.

### 3.4 `GET /api/v1/kb/compare`
Compares 2 to 5 products side-by-side (`?ids=au_value_savings,au_royale_savings`).

### 3.5 `GET /api/v1/kb/category/{category}`
Returns category-level shared guidance + compact product summaries:
- `current_account`: `overview`, `focus_areas`, `shared_features` (`business_banking`, `digital_banking`, `debit_card`, `relationship_banking`), `eligibility`, `documents_required`, `important_note`, `ideal_customers`, plus all 10 current account summaries.
- `term_deposit`: `overview`, `senior_citizen_benefits`, `important_considerations`, plus all 6 TD product summaries.
- `savings_account`: catalog `metadata` + all 17 savings account summaries.

### 3.6 `GET /api/v1/kb/flags`
Returns catalog metadata and active/resolved data-quality notices (`?product_id=...&status=active_notice`).

---

## 4. Product ID Cheat Sheet (All 33 Products)

- **Savings Accounts (17):** `au_royale_savings`, `au_value_savings`, `au_digital_savings`, `au_kisan_savings`, `au_vikaas_savings`, `au_swadesh_savings` *(discontinued)*, `au_kids_savings`, `au_bsbda_savings`, `au_women_savings` *(discontinued)*, `au_platinum_world_nri`, `au_senior_citizen_savings`, `au_institution_savings`, `au_nri_savings`, `au_aarambh_savings`, `au_royale_cs_savings`, `au_platinum_savings`, `au_royale_world_nri`
- **Current Accounts (10):** `au_royale_business`, `au_royale_business_ca`, `au_royale_business_cs`, `au_royale_business_doctors`, `au_royale_business_agri`, `au_royale_business_pharma`, `au_institution_current`, `au_current_basic`, `au_platinum_business`, `au_power_account`
- **Term Deposits (6):** `au_fixed_deposit`, `au_recurring_deposit`, `au_fcnr_b_deposit`, `au_fd_overdraft`, `au_planet_first_green_fd`, `au_covid_shield_deposit`

---

## 5. Voice-Agent Prompt Guardrails for This KB

1. **Always pass `summary=true` on `/api/v1/kb/products`** and **`section=` on `/api/v1/kb/products/{id}`** so you don't bloat the LLM context with 10 full FAQs when answering a single question.
2. **Check `onboarding_status` & `flags` before recommending a product:**
   - Never pitch `au_women_savings` or `au_swadesh_savings` for *new* account opening (`onboarding_status: "discontinued"`).
   - For `au_senior_citizen_savings`, state clearly that MediBuddy membership was discontinued effective `1 July 2026`.
   - For `au_kisan_savings`, mention it is available at select branches only (`select_branches_only`).
3. **Never fabricate missing attributes:** If a field is `null` (e.g., `daily_withdrawal_limit_inr: null` or `interest_rate_general_max_pct_pa: null` on RD), point the caller to `/api/v1/rates/*` or advise checking with the branch/app rather than guessing.
