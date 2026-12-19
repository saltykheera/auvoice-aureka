# Wealth, Investments & Insurance KB (`wealth_kb.db`) — Voice Agent Tool Guide

Reference for wiring the AI voice agent (`auvoice`) to the **AU Small Finance Bank Wealth, Investments & Insurance Knowledge Base** (`MF HI LI 3IN1 KB.docx`), covering **4 products**, **8 insurance sub-plans**, and **28 listed partner AMCs (38 total)** in lean read-only SQLite + FTS5 (`porter unicode61`).

---

## 1. Endpoints & Connection

- **Base URLs:**
  - EC2 internal (`auvoice` on same VM): `http://localhost:8080`
  - Public HTTPS (via Caddy): `https://13.201.186.110.sslip.io/bank`
  - Local dev: `http://localhost:3020`
- **Auth:** **None required** (public read-only product knowledge base).
- **Interactive Swagger UI:** `https://13.201.186.110.sslip.io/bank/docs` (section **Wealth & Insurance KB**)

| Tool Function | HTTP Endpoint | Purpose |
| :--- | :--- | :--- |
| `get_wealth_or_insurance_product(product_id)` | `GET /api/v1/wealth/products/{id}` | Lookup by parent product ID (`au_mutual_funds`, `au_3_in_1_account`, `au_life_insurance`, `au_health_insurance`) **or** any of the 8 child `sub_plan` IDs (`health_top_up_plan`, `life_term_plan`, etc.) |
| `search_wealth_and_insurance_kb(query, limit=2)` | `GET /api/v1/wealth/search?q=...&limit=2` | FTS5 `porter unicode61` + `bm25` full-text search across benefits, KRA eligibility, partner AMCs, regulatory disclosures, and sub-plans |

---

## 2. How the Voice Agent Should Use These Endpoints

1. **Direct Product or Sub-Plan Questions → `get_wealth_or_insurance_product`**
   - *"How do I open a 3-in-1 Account / what are the charges?"* → `au_3_in_1_account` (`account_opening_fee_inr: 0`, Savings + Trading + Demat, earns savings interest until trade execution, Research 360 App, 4 AU 0101 App steps).
   - *"Explain Top-Up / Super Top-Up health insurance"* → `health_top_up_plan` (automatically resolves to `au_health_insurance` + `matched_sub_plan`).
   - *"What Term Life plans or ULIPs / Savings plans do you offer?"* → `au_life_insurance` or `life_term_plan`.

2. **Keyword, Regulatory, AMC, or Comparison Questions → `search_wealth_and_insurance_kb`**
   - *"What is AU Bank's AMFI ARN number or registration validity?"* → `?q=ARN-124591`
   - *"Do you offer Parag Parikh / PPFAS / SBI / HDFC mutual funds?"* → `?q=Parag+Parikh+PPFAS`
   - *"Which KRA agencies are supported for mutual fund KYC?"* → `?q=CAMS+KRA`
   - *"I got a call claiming to be from IRDAI selling a policy"* → `?q=IRDAI+suspicious+calls`
   - *"Compare Term Plan vs Savings Plan in life insurance"* → `?q=Term+Plan+vs+Savings+Plan`

---

## 3. OpenAI / Pipecat Tool Definitions

```json
[
  {
    "type": "function",
    "function": {
      "name": "get_wealth_or_insurance_product",
      "description": "Fetch full details of an AU Bank wealth, investment, or insurance product or sub-plan. Accepts parent IDs (au_mutual_funds, au_3_in_1_account, au_life_insurance, au_health_insurance) or sub-plan IDs (life_term_plan, life_savings_plan, life_investment_plan, life_health_plan, health_hospitalization_plan, health_critical_illness_plan, health_personal_accident_plan, health_top_up_plan).",
      "parameters": {
        "type": "object",
        "properties": {
          "product_id": {
            "type": "string",
            "description": "Parent product ID or sub-plan ID"
          }
        },
        "required": ["product_id"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "search_wealth_and_insurance_kb",
      "description": "Full-text search across AU Mutual Funds, AU 3-in-1 Account, AU Life Insurance, and AU Health Insurance (AMCs, ARN details, KRA agencies, IRDAI disclosures, and plan comparisons).",
      "parameters": {
        "type": "object",
        "properties": {
          "query": {
            "type": "string",
            "description": "Keywords from the caller's question (e.g. 'ARN-124591', 'Parag Parikh PPFAS', 'CAMS KRA', 'IRDAI suspicious calls', 'Term Plan vs Savings Plan')"
          },
          "limit": {
            "type": "integer",
            "minimum": 1,
            "maximum": 4,
            "default": 2
          }
        },
        "required": ["query"]
      }
    }
  }
]
```

---

## 4. Product & Sub-Plan ID Cheat Sheet

| Parent ID (`category`) | Child Sub-Plan IDs |
| :--- | :--- |
| `au_mutual_funds` (`mutual_funds`) | *(none)* |
| `au_3_in_1_account` (`3_in_1_account`) | *(none)* |
| `au_life_insurance` (`life_insurance`) | `life_savings_plan`, `life_investment_plan`, `life_health_plan`, `life_term_plan` |
| `au_health_insurance` (`health_insurance`) | `health_hospitalization_plan`, `health_critical_illness_plan`, `health_personal_accident_plan`, `health_top_up_plan` |

---

## 5. Voice-Agent Guardrails (Critical)

1. **AMC Completeness Guardrail:** `au_mutual_funds` has `partner_amcs.total_count_claimed = 38` and `partner_amcs.is_complete_list = false` (only 28 AMCs are explicitly named in `listed_names`). **Never** tell a caller an unlisted AMC is unavailable — confirm the 28 explicitly listed AMCs and state that AU offers schemes from 38 fund houses in total (offer checking the AU 0101 App or branch/RM for an unlisted fund house).
2. **Disclosures:** For Mutual Funds, note that AU acts as an AMFI-registered distributor (`ARN-124591`, valid through `2029-06-30`) and mutual fund investments are subject to market risks. For suspicious insurance calls, quote the IRDAI advisory to report them to police.
3. **Never guess premiums or partner insurers:** Neither `au_life_insurance` nor `au_health_insurance` lists specific insurer names or premium amounts in the KB.
