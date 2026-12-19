# Rates at a Quick Glance — Voice Agent API Guide

Reference for all **public, read-only** bank rate, minimum-balance, fee, and charge endpoints backed by `rate_at_glance.db` (local path: `data/rate_at_glance.db`; source: *AU Small Finance Bank — Rates at a Quick Glance*, effective `2026-04-23`).

---

## 1. Quick Overview

- **Base URLs:**
  - EC2 internal (`auvoice` on same VM): `http://localhost:8080`
  - Public HTTPS (via Caddy): `https://13.201.186.110.sslip.io/bank`
  - Local dev: `http://localhost:3020`
- **Auth:** **None required.** All `/api/v1/rates/*` endpoints are public bank reference APIs, so the voice agent can answer rate/fee questions **even before verifying the caller**.
- **Interactive Swagger UI:** `https://13.201.186.110.sslip.io/bank/docs` (section **Rates & Charges**)

---

## 2. How the Voice Agent Should Use These Endpoints

### A. Caller Intent → Endpoint Routing Table

| What the Caller Asks (EN / HI) | Endpoint to Call | Key Fields to Read Back |
| :--- | :--- | :--- |
| *"How much minimum balance do I need for Value / Royale / BSBDA?"* | `GET /api/v1/rates/savings/variants?residency=DOMESTIC&variant=Value` | `variant_name`, `urban_min_balance`, `core_min_balance`, `balance_metric` (`AMB`/`AQB`/`NIL`) |
| *"What savings interest rate do I get on ₹4 lakh?"* | `GET /api/v1/rates/savings/interest?residency=DOMESTIC&balance=400000` | `matched_slab.rate_pct`, `total_annual_interest`, `effective_rate_pct`, `breakdown` |
| *"What is the 1-year / 18-month senior citizen FD rate?"* | `GET /api/v1/rates/fd?residency=DOMESTIC&customer_type=SENIOR_CITIZEN&callable=true&months=12` | `tenure_label`, `rate_pct`, `deposit_type` (`CALLABLE`/`NON_CALLABLE`) |
| *"What is the USD / GBP FCNR rate for 2 years?"* | `GET /api/v1/rates/fcnr?currency=USD&years=2` | `currency`, `amount_band`, `tenure_label`, `rate_pct` |
| *"What is the home loan / gold loan / used car loan interest rate & fee?"* | `GET /api/v1/rates/loans?variant=Car+Used` *(or `category=Gold+Loan`)* | `sub_variant`, `rate_type`, `rate_display`, `processing_fee_text` |
| *"How much is a medium locker rent in an urban/metro branch?"* | `GET /api/v1/rates/lockers?size=MEDIUM&branch_tier=Urban` | `locker_size`, `branch_tier_hint`, `annual_rent_inr` |
| *"What is the annual fee & forex markup on Zenith+ / Altura+ / Ixigo?"* | `GET /api/v1/rates/credit-cards?name=zenith+` | `card_name`, `fee_raw_text`, `forex_markup_pct`, `revolving_rate_annual` |
| *"What is the annual fee on AU Royale / Platinum debit card & waiver?"* | `GET /api/v1/rates/debit-cards?name=royale` | `card_name`, `base_annual_fee_inr`, `waiver_conditions`, `cross_currency_markup` |
| *"How much is the IMPS / NEFT / RTGS charge for ₹50,000?"* | `GET /api/v1/rates/transfers?mode=IMPS&direction=OUTWARD&amount=50000` | `transfer_mode`, `direction`, `fee_amount_inr`, `fee_display` |
| *"What is the cheque bounce / late payment / card replacement fee?"* | `GET /api/v1/rates/charges?q=late+payment` *(or `category=CHEQUE_RETURN&scope=SAVINGS`)* | `charge_name`, `direction_or_scope`, `fee_display` |
| *"Caller said a fuzzy/partial product name (e.g. 'zenith plus' / 'eternity')"* | `GET /api/v1/rates/search?q=zenith+plus` | `entity_type`, `canonical_name` → then call the specific endpoint |
| *"When were these rates updated / T&C?"* | `GET /api/v1/rates/meta` | `effective_from`, `disclaimer` |

---

### B. Combining Customer Data + Rates Data (Personalized Answers)

When a caller **is verified** (`POST /api/v1/auth/verify`), use fields from their `context` as inputs to `/api/v1/rates/*`:

1. **Minimum balance for their specific account (`Q5` & `Q6`):**
   - Take `savings_accounts[i].account_type` (e.g., `"Value"`, `"Royale"`, `"BSBDA"`).
   - Call `GET /api/v1/rates/savings/variants?residency=DOMESTIC&variant=<account_type>`.
   - Compare their live `savings_accounts[i].balance` against `urban_min_balance` / `core_min_balance` (noting that `balance` is current available balance, while `balance_metric` is `AMB`/`AQB`).
2. **Exact savings interest earned on their balance:**
   - Pass their `savings_accounts[i].balance` (rounded to integer INR) to `GET /api/v1/rates/savings/interest?balance=<bal>`.
   - Speak `total_annual_interest` and `effective_rate_pct` directly—do **not** let the LLM do slab math manually.
3. **Fee/markup for their linked debit or credit card:**
   - Take `debit_cards[0].card_type` (e.g., `"Visa Gold"` → query `name=gold`) or `credit_cards[0].card_type` (e.g., `"Zenith+"` → query `name=zenith+`).

---

### C. Best Practices for Low Latency & Small LLM Context

- **Always pass filter query params** (`variant`, `months`/`days`, `mode`+`amount`, `name`, `q`) instead of fetching all rows, so responses stay tiny (1–3 JSON items) and fast for speech generation.
- **Avoid `overview=true` during live turns** unless the user specifically asks for a full comparison table across all tiers/tenures.
- **Let the backend do math & range matching:**
  - Use `?balance=...` on `/savings/interest` for incremental slab math.
  - Use `?days=...`, `?months=...`, or `?years=...` on `/fd` for tenure matching.
  - Use `?amount=...` on `/transfers` for IMPS/NEFT/RTGS slab matching.

---

## 3. Endpoint Reference

### 3.1 `GET /api/v1/rates/meta`
Returns active schedule metadata (`effective_from`, `bank_name`, `title`, `disclaimer`).

```json
{
  "success": true,
  "data": {
    "doc_id": 1,
    "doc_code": "AU_RATES_AT_A_GLANCE",
    "title": "Rates at a Quick Glance",
    "bank_name": "AU Small Finance Bank",
    "effective_from": "2026-04-23",
    "disclaimer": "T&C Apply. Rates are subject to change at the sole discretion of AU Small Finance Bank."
  }
}
```

---

### 3.2 `GET /api/v1/rates/search`
Fuzzy FTS5 prefix search across credit cards, debit cards, savings variants, and loans (handles spoken `+` as `plus` and strips punctuation safely).

- **Query Params:**
  - `q` *(required)*: search text (e.g. `zenith+`, `royale`, `car`)
  - `type` *(optional)*: `CREDIT_CARD` | `DEBIT_CARD` | `SAVINGS` | `LOAN`
  - `limit` *(optional)*: `1–50` (default `10`)

---

### 3.3 `GET /api/v1/rates/savings/variants`
Minimum balance rules (`AMB`, `AQB`, or `NIL`) for Domestic and NRE/NRO savings & current variants.

- **Query Params:**
  - `residency`: `DOMESTIC` | `NRE_NRO`
  - `category`: `SAVINGS` | `CURRENT`
  - `variant`: case-insensitive substring (e.g. `Value`, `Royale`, `BSBDA`, `Digital`, `Platinum`, `Vikaas`)

Example response (`?residency=DOMESTIC&variant=Value`):
```json
{
  "success": true,
  "data": [
    {
      "effective_from": "2026-04-23",
      "residency": "DOMESTIC",
      "account_category": "SAVINGS",
      "variant_name": "Value Savings Account",
      "urban_min_balance": 10000,
      "core_min_balance": 5000,
      "balance_metric": "AMB",
      "source_page": 1
    }
  ]
}
```
*(Note: `urban_min_balance: null` and `balance_metric: "NIL"` means zero minimum balance, e.g. BSBDA or Digital Savings Account.)*

---

### 3.4 `GET /api/v1/rates/savings/interest`
Returns incremental savings interest slabs, or calculates exact annual interest when `balance` is supplied.

- **Query Params:**
  - `residency` *(optional, default `DOMESTIC`)*: `DOMESTIC` | `NRE_NRO`
  - `balance` *(optional)*: non-negative integer INR amount (e.g. `400000`)

Example response (`?residency=DOMESTIC&balance=400000`):
```json
{
  "success": true,
  "data": {
    "residency": "DOMESTIC",
    "balance_inr": 400000,
    "matched_slab": {
      "effective_from": "2026-04-23",
      "residency": "DOMESTIC",
      "slab_code": "(c)",
      "slab_label": "For incremental balances from INR 3 Lakhs to less than INR 5 Lakhs",
      "min_balance_inr": 300000,
      "max_balance_inr": 500000,
      "rate_pct": 2.75,
      "special_note": "Incremental balance slab",
      "source_page": 1
    },
    "total_annual_interest": 10250,
    "effective_rate_pct": 2.5625,
    "contact_branch_required": false,
    "breakdown": [
      { "slab_code": "(a)", "amount_in_slab": 100000, "rate_pct": 2.5, "annual_interest": 2500 },
      { "slab_code": "(b)", "amount_in_slab": 200000, "rate_pct": 2.5, "annual_interest": 5000 },
      { "slab_code": "(c)", "amount_in_slab": 100000, "rate_pct": 2.75, "annual_interest": 2750 }
    ]
  }
}
```
*(If `contact_branch_required` is `true`, the balance reached `>= 100 Cr` and the agent should tell the caller to contact their branch or RM for that slab.)*

---

### 3.5 `GET /api/v1/rates/fd`
Retail Fixed Deposit rates (`< 3 Cr`) for Domestic, NRO, and NRE deposits. Returns the annual interest rate (`rate_pct`, `% p.a.`).

- **Query Params:**
  - `residency`: `DOMESTIC` | `NRO` | `NRE`
  - `customer_type`: `REGULAR` | `SENIOR_CITIZEN`
  - `callable`: `true` | `false` *(premature withdrawal allowed vs. non-callable)*
  - `days`: exact tenure in days *(e.g. `400`)*
  - `months`: alias (`12` → `365` days; otherwise `months * 30`)
  - `years`: alias (`years * 365`)
  - `overview`: `true` for pivoted overview columns

- **How to handle range questions (e.g., *"3 months to 6 months"*):**
  - `months=6` (`180` days) returns **`3 Months 1 Day to 6 Months`** (`91–180` days: `5.25%` Regular, `5.75%` Senior Citizen).
  - `months=3` (`90` days) returns **`1 Month 16 Days to 3 Months`** (`46–90` days: `4.75%` Regular, `5.25%` Senior Citizen).
  - Use `overview=true` (`?residency=DOMESTIC&overview=true`) when the caller asks across multiple tenure buckets.
  - Note: this endpoint returns `% p.a.` rates (not a rupee payout calculation).

---

### 3.6 `GET /api/v1/rates/fcnr`
FCNR (B) foreign-currency term deposit rates.

- **Query Params:**
  - `currency`: `USD` | `GBP` | `EUR` | `CAD`
  - `years`: `1`–`5`
  - `amount_band`: `< 500000` | `>= 500000` | `ALL`
  - `overview`: `true`

---

### 3.7 `GET /api/v1/rates/loans`
Loan interest rates, rate type (`FIXED`/`FLOATING`), tenure slabs, and processing fees.

- **Query Params:**
  - `category`: substring match (e.g. `Vehicle Loan`, `Housing Loan`, `Gold Loan`, `Personal Loan`, `Educational Loans`, `Micro Business Loan`, `Commercial Banking`, `Unsecured Business Loans`)
  - `variant`: substring match (e.g. `Car New`, `Car Used`, `Two Wheeler`, `Consumer Durable`)
  - `rate_type`: `FIXED` | `FLOATING`
  - `overview`: `true`

---

### 3.8 `GET /api/v1/rates/lockers`
Annual safe-deposit locker rent in INR.

- **Query Params:**
  - `size`: `SMALL` | `MEDIUM` | `FILE` | `LARGE` | `EXTRA_LARGE`
  - `branch_category`: `A` *(Metro)* | `B` *(Urban)* | `C` *(Semi Urban)* | `D` *(Rural)*
  - `branch_tier`: substring (`Metro`, `Urban`, `Semi Urban`, `Rural`)
  - `overview`: `true`

---

### 3.9 `GET /api/v1/rates/credit-cards`
Credit card annual/monthly fees, forex markup, and revolving interest rates.

- **Query Params:**
  - `name`: card name or alias (e.g. `zenith+`, `altura plus`, `vetta`, `ixigo`, `lit`, `xcite`)

---

### 3.10 `GET /api/v1/rates/debit-cards`
Debit card annual fees, account-based fee waivers, cross-currency markup, and GST note.

- **Query Params:**
  - `name`: card name (e.g. `royale`, `platinum`, `gold`, `ivy`, `eternity`, `rupay classic`, `rupay platinum`)

---

### 3.11 `GET /api/v1/rates/transfers`
NEFT, IMPS, and RTGS transfer charges by direction and amount slab.

- **Query Params:**
  - `mode`: `NEFT` | `IMPS` | `RTGS`
  - `direction`: `INWARD` | `OUTWARD`
  - `amount`: integer INR transfer amount (e.g. `50000` returns the exact matching slab)

---

### 3.12 `GET /api/v1/rates/charges`
General service charges (cheque book, cheque return, drafts/TT/MT, duplicate no-dues certificate, debit/credit card miscellaneous charges).

- **Query Params:**
  - `category`: `CREDIT_CARD_OTHER` | `DEBIT_CARD_OTHER` | `CHEQUE_RETURN` | `CHEQUE_BOOK` | `DRAFTS_TT_MT` | `OUTSTATION_CHEQUE` | `NO_DUES_CERTIFICATE` | `NEFT` | `IMPS` | `RTGS`
  - `scope`: `ALL` | `SAVINGS` | `CURRENT_OD_CC` | `DOMESTIC` | `NRE_NRO` | `INWARD` | `OUTWARD`
  - `q`: keyword search (e.g. `late payment`, `cash advance`, `replacement`, `overlimit`)

---

## 4. Voice-Agent Prompt Rules for Rates & Charges

1. **Always check live `/api/v1/rates/*` tools** instead of quoting memorized interest rates or fees.
2. **Clarify ambiguous dimensions before quoting if needed:**
   - Savings minimum balance → mention **Urban vs. Core** branch amounts if the caller's branch tier isn't known.
   - FD rates → ask/clarify **Regular vs. Senior Citizen**, **Callable vs. Non-Callable**, and **tenure**.
   - Lockers → ask **size** (`Small`, `Medium`, `Large`, etc.) and **branch location tier** (`Metro`, `Urban`, `Semi Urban`, `Rural`).
3. **Mention GST / T&C naturally:** Many card fees and service charges carry `"plus applicable taxes"` / GST; state `"plus applicable taxes"` briefly and mention rates are effective **23 April 2026** (`T&C apply`) when appropriate.
4. **Never guess out-of-scope values:** If `rate_pct` is `null` (e.g., `>= 100 Cr` savings balance) or a product isn't returned, instruct the caller to contact their branch or RM.
