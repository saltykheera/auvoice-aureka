# AU Bank Voice Agent — Complete Tools Reference (39 Tools)

All tools available to the AU Small Finance Bank voice agent, backed by the Mock Bank & Knowledge Base API.

- **Public Base URL (for online/external agents):** `https://13.201.186.110.sslip.io/bank`
- **Same-Host EC2 Internal URL:** `http://localhost:8080`
- **Interactive Swagger UI:** `https://13.201.186.110.sslip.io/bank/docs`
- **OpenAPI 3.0 Spec:** `https://13.201.186.110.sslip.io/bank/openapi.yaml`

---

## 1. Customer Account & Card Tools (12 Tools — Auth Required)

> **Auth Flow:** Call `verify_customer(customer_name, mobile_no)` first. It returns `data.token`, `data.cif_id`, and `data.context` (balances, recent transactions, FDs, loans, and cards). Pass `Authorization: Bearer <token>` and `{cif_id}` on all subsequent customer calls.
> **Write Guardrail:** `update_debit_card_controls`, `block_*`, and `unblock_*` require `confirmed: true` **only after** repeating the action, card last 4 digits, and block type (`TEMPORARY` / `PERMANENT`) and receiving an explicit `yes` from the caller.

| # | Tool Name | Method & Path | Parameters (`*` = required) | Purpose |
|---|---|---|---|---|
| 1 | `verify_customer` | `POST /api/v1/auth/verify` | `customer_name*` (string), `mobile_no*` (10-digit string) | Verify caller identity; returns Bearer token, `cif_id`, and full account `context` |
| 2 | `get_accounts` | `GET /api/v1/customers/{cif_id}/accounts` | *(none)* | Fresh savings account balances & types |
| 3 | `get_account_transactions` | `GET /api/v1/customers/{cif_id}/accounts/{account_last4}/transactions` | `account_last4*` (string), `limit` (1–50, default 5), `type` (`CREDIT` \| `DEBIT`) | Transactions for one savings account |
| 4 | `get_transactions` | `GET /api/v1/customers/{cif_id}/transactions` | `limit` (1–50, default 5), `type` (`CREDIT` \| `DEBIT`) | Recent transactions across all accounts |
| 5 | `get_cards` | `GET /api/v1/customers/{cif_id}/cards` | *(none)* | Fresh debit & credit card statuses and channel flags |
| 6 | `get_fd` | `GET /api/v1/customers/{cif_id}/fd` | *(none)* | Fixed Deposit details |
| 7 | `get_loans` | `GET /api/v1/customers/{cif_id}/loans` | *(none)* | Loan & EMI details |
| 8 | `update_debit_card_controls` | `PATCH /api/v1/customers/{cif_id}/debit-cards/controls` | `confirmed*` (bool), `card_last4` (string), `ecom_enabled` (bool), `pos_enabled` (bool), `atm_enabled` (bool) | Enable/disable debit card ECOM, POS, or ATM channels |
| 9 | `block_debit_card` | `POST /api/v1/customers/{cif_id}/debit-cards/block` | `block_type*` (`TEMPORARY` \| `PERMANENT`), `confirmed*` (bool), `card_last4` (string) | Block debit card |
| 10 | `unblock_debit_card` | `POST /api/v1/customers/{cif_id}/debit-cards/unblock` | `confirmed*` (bool), `card_last4` (string) | Unblock `TEMPORARY` debit block (`409` if `PERMANENT`) |
| 11 | `block_credit_card` | `POST /api/v1/customers/{cif_id}/credit-cards/block` | `block_type*` (`TEMPORARY` \| `PERMANENT`), `confirmed*` (bool), `card_last4` (string) | Block credit card |
| 12 | `unblock_credit_card` | `POST /api/v1/customers/{cif_id}/credit-cards/unblock` | `confirmed*` (bool), `card_last4` (string) | Unblock `TEMPORARY` credit block (`409` if `PERMANENT`) |

**Quick Test Callers:**
- **Anjali Sharma** (`7107420369` / `CIF100001`): 2 Savings (`0001`, `0002`), FD, Loan, Debit `3257`, Credit `0106`
- **Rahul Pillai** (`8558990517` / `CIF100007`): 3 Savings (`0008`, `0009`, `0010`), FD, Debit `7787`

---

## 2. Rates at a Quick Glance & Credit Card KB Tools (14 Tools — Public, No Auth)

| # | Tool Name | Method & Path | Parameters (`*` = required) | Purpose |
|---|---|---|---|---|
| 13 | `get_rates_meta` | `GET /api/v1/rates/meta` | *(none)* | Schedule metadata (`effective_from`, disclaimer) |
| 14 | `search_rates` | `GET /api/v1/rates/search` | `q*` (string), `type` (`CREDIT_CARD` \| `DEBIT_CARD` \| `SAVINGS` \| `LOAN`), `limit` (1–50, default 5) | Fuzzy search across cards, savings variants, and loans |
| 15 | `get_savings_variants` | `GET /api/v1/rates/savings/variants` | `residency` (`DOMESTIC` \| `NRE_NRO`), `category` (`SAVINGS` \| `CURRENT`), `variant` (string) | Minimum balance rules (`AMB`/`AQB`/`NIL`, urban vs. core) |
| 16 | `get_savings_interest` | `GET /api/v1/rates/savings/interest` | `residency` (`DOMESTIC` \| `NRE_NRO`, default `DOMESTIC`), `balance` (int INR) | Savings slab rates + exact annual interest calculation |
| 17 | `get_fd_rates` | `GET /api/v1/rates/fd` | `residency` (`DOMESTIC` \| `NRO` \| `NRE`), `customer_type` (`REGULAR` \| `SENIOR_CITIZEN`), `callable` (bool), `days` (int), `months` (int), `years` (int) | Retail Fixed Deposit (`< 3 Cr`) rates |
| 18 | `get_fcnr_rates` | `GET /api/v1/rates/fcnr` | `currency` (`USD` \| `GBP` \| `EUR` \| `CAD`), `years` (1–5), `amount_band` (`< 500000` \| `>= 500000` \| `ALL`) | FCNR (B) foreign-currency term deposit rates |
| 19 | `get_loan_rates` | `GET /api/v1/rates/loans` | `category` (string), `variant` (string), `rate_type` (`FIXED` \| `FLOATING`) | Loan interest rates & processing fees by variant |
| 20 | `get_locker_rent` | `GET /api/v1/rates/lockers` | `size` (`SMALL` \| `MEDIUM` \| `FILE` \| `LARGE` \| `EXTRA_LARGE`), `branch_category` (`A` \| `B` \| `C` \| `D`), `branch_tier` (string) | Annual safe-deposit locker rent in INR |
| 21 | `get_credit_card_rates` | `GET /api/v1/rates/credit-cards` | `name` (string) | Credit card annual/monthly fees, forex markup, revolving APR |
| 22 | `get_credit_card_details` | `GET /api/v1/credit-cards/details` | `name*` (string), `section` (`all`, `eligibility`, `fees`, `features`, `rewards`, `lounge`, `emi`, `insurance`, `welcome`, `faq`, `faqs`) | Credit card KB features, rewards, lounge, welcome, EMI, eligibility, FAQs |
| 23 | `search_credit_card_kb` | `GET /api/v1/credit-cards/search` | `q*` (string), `limit` (1–25, default 5) | Full-text search across credit card KB features, rewards, lounge, EMI, FAQs |
| 24 | `get_debit_card_rates` | `GET /api/v1/rates/debit-cards` | `name` (string) | Debit card annual fees, waivers, cross-currency markup |
| 25 | `get_transfer_charges` | `GET /api/v1/rates/transfers` | `mode` (`NEFT` \| `IMPS` \| `RTGS`), `direction` (`INWARD` \| `OUTWARD`), `amount` (int INR) | NEFT / IMPS / RTGS slab fee lookup |
| 26 | `get_service_charges` | `GET /api/v1/rates/charges` | `category` (`CREDIT_CARD_OTHER`, `DEBIT_CARD_OTHER`, `CHEQUE_RETURN`, `CHEQUE_BOOK`, `DRAFTS_TT_MT`, `OUTSTATION_CHEQUE`, `NO_DUES_CERTIFICATE`, `NEFT`, `IMPS`, `RTGS`), `scope` (`ALL`, `SAVINGS`, `CURRENT_OD_CC`, `DOMESTIC`, `NRE_NRO`, `INWARD`, `OUTWARD`), `q` (string) | General service charges (cheque return, late payment, replacement, etc.) |

---

## 3. CASA & Term Deposit Knowledge Base Tools (6 Tools — Public, No Auth)

Covers 17 Savings Accounts, 10 Current Accounts, and 6 Term Deposits.

| # | Tool Name | Method & Path | Parameters (`*` = required) | Purpose |
|---|---|---|---|---|
| 27 | `kb_filter_products` | `GET /api/v1/kb/products?summary=true` | `category` (`savings_account` \| `current_account` \| `term_deposit`), `zero_balance` (bool), `lounge` (bool), `cashback` (bool), `rm` (bool), `locker_discount` (bool), `max_amb` (int), `status` (`active` \| `discontinued` \| `select_branches_only` \| `discretionary`), `segment` (string) | Filter CASA & TD products by feature (returns compact summaries) |
| 28 | `kb_get_product` | `GET /api/v1/kb/products/{id}` | `id*` (e.g. `au_royale_savings`, `au_fixed_deposit`), `section` (`balance`, `interest`, `debit_card`, `lounge`, `locker`, `cashback`, `fees`, `limits`, `insurance`, `family`, `eligibility`, `documents`, `benefits`, `exclusions`, `conditions`, `ideal`, `faqs`, `status`, `tax`, `nri`) | Fetch a targeted section of a single product + active flags |
| 29 | `kb_search` | `GET /api/v1/kb/search` | `q*` (string), `category` (`savings_account` \| `current_account` \| `term_deposit`), `limit` (1–35, default 5) | Full-text search across benefits, eligibility, docs, conditions, FAQs |
| 30 | `kb_compare_products` | `GET /api/v1/kb/compare` | `ids*` (comma-separated, e.g. `au_value_savings,au_royale_savings`) | Side-by-side comparison of 2–5 products |
| 31 | `kb_category_overview` | `GET /api/v1/kb/category/{category}` | `category*` (`savings_account` \| `current_account` \| `term_deposit`) | Shared category features, eligibility, documents & all summaries |
| 32 | `kb_data_notices` | `GET /api/v1/kb/flags` | `product_id` (string), `status` (string) | Active data-quality notices / discontinued product flags |

---

## 4. Assets / Loans Knowledge Base Tools (3 Tools — Public, No Auth)

Covers 9 loan portfolios and 24 child sub-products.

| # | Tool Name | Method & Path | Parameters (`*` = required) | Purpose |
|---|---|---|---|---|
| 33 | `get_loan_product` | `GET /api/v1/assets/products/{product_id}` | `product_id*` (parent e.g. `au_personal_loan`, `au_gold_loan`, or sub-product e.g. `lease_rental_discounting`, `overdraft_facility`, `tractor_loan`) | Full loan portfolio or sub-product details (eligibility, collateral, tenure, foreclosure, docs, FAQs) |
| 34 | `filter_loan_products` | `GET /api/v1/assets/products` | `category` (`personal_loan`, `home_loan`, `vehicle_loan`, `loan_against_vehicle`, `micro_business_loan`, `working_capital_loan`, `business_term_loan`, `business_vehicle_loan`, `gold_loan`), `collateral_required` (`yes` \| `no` \| `conditional`), `no_credit_history_ok` (bool), `no_income_proof_only` (bool), `min_amount_lte` (number), `age` (int) | Filter loans by eligibility, collateral, credit history, income proof, age, or min amount |
| 35 | `search_loan_kb` | `GET /api/v1/assets/search` | `query*` (string, mapped to `q`), `limit` (1–9, default 3) | Full-text search across loan FAQs, closure NOC docs, collateral rules, and sub-products |

---

## 5. Wealth, Investments & Insurance Knowledge Base Tools (2 Tools — Public, No Auth)

Covers Mutual Funds (38 fund houses total, 28 listed), 3-in-1 Account, Life Insurance (4 sub-plans), and Health Insurance (4 sub-plans).

| # | Tool Name | Method & Path | Parameters (`*` = required) | Purpose |
|---|---|---|---|---|
| 36 | `get_wealth_or_insurance_product` | `GET /api/v1/wealth/products/{product_id}` | `product_id*` (`au_mutual_funds`, `au_3_in_1_account`, `au_life_insurance`, `au_health_insurance`, or sub-plans `life_term_plan`, `life_savings_plan`, `life_investment_plan`, `life_health_plan`, `health_hospitalization_plan`, `health_critical_illness_plan`, `health_personal_accident_plan`, `health_top_up_plan`) | Product or sub-plan benefits, KRA eligibility, steps, and disclosures |
| 37 | `search_wealth_and_insurance_kb` | `GET /api/v1/wealth/search` | `query*` (string, mapped to `q`), `limit` (1–4, default 2) | Search AMCs, ARN (`ARN-124591`), KRA agencies, IRDAI advisories, and plan comparisons |

---

## 6. Call Control & Human Escalation Tools (2 Tools — Session Control)

| # | Tool Name | Action | Parameters (`*` = required) | Purpose |
|---|---|---|---|---|
| 38 | `end_call` | Pipeline graceful disconnect (`TTSSpeakFrame` + `EndFrame`) | `confirmed*` (bool), `farewell_message*` (string), `reason` (`customer_satisfied` \| `caller_goodbye` \| `human_transfer_agreed` \| `caller_declined`) | Speak closing goodbye and disconnect call once caller confirms they are done |
| 39 | `escalate_to_human` | Persist `UNRESOLVED` escalation in `telemetry.db` (+ optional disconnect) | `department*` (`CUSTOMER_SUPPORT`, `CARDS_TEAM`, `LOANS_CREDIT`, `ACCOUNTS_KYC`, `PAYMENTS_DISPUTES`, `WEALTH_INSURANCE`, `GRIEVANCE_REDRESSAL`), `reason_category*` (`UNSUPPORTED_REQUEST`, `SENSITIVE_ACTION`, `COMPLEX_CASE`, `LOW_CONFIDENCE`, `CUSTOMER_FRUSTRATION`), `unresolved_query*` (string), `context_summary*` (string), `recognized_intent` (string), `urgency` (`LOW`, `NORMAL`, `HIGH`, `CRITICAL`), `caller_confirmed` (bool), `disconnect_after` (bool), `farewell_message` (string) | Log unresolved request, timestamp, turn index, and handoff summary for dashboard review |
