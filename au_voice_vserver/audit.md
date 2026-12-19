# AU Bank Voice Agent — Production Audit Information & Metrics

> **Source Database:** EC2 production SQLite telemetry snapshot pulled into [`data/telemetry.db`](file:///Users/vishalkumar/voice-agent/data/telemetry.db) (`180 KB`)  
> **Collection Window:** `2026-12-17T11:07:03Z` to `2026-12-17T12:51:24Z` (~1 hour 44 minutes of live production calls)  
> **Infrastructure:** AWS Mumbai (`ap-south-1`), co-located FastAPI + Pipecat 1.18.0 voice orchestrator and Go Banking API (`localhost:8080`), Sarvam real-time stack (`saaras:v4` STT, `sarvam-105b-conversations` LLM, `bulbul:v4-flash` TTS)

---

## 1. Overall Volume, Reliability & Engagement

| Metric | Value | Notes |
|---|---|---|
| Total calls audited | **17** (`17` ended, `0` active) | `7` WebRTC · `10` WebSocket |
| Total conversation turns | **190** | Mean `11.2` turns per call |
| Total call duration | **1,875.84 s** (**31.26 minutes**) | Mean `110.34 s` per call |
| Total STT audio processed | **1,692.01 s** (`28.20 minutes`) | Continuous VAD-streamed user audio |
| Total TTS characters synthesized | **19,834 characters** | Mean `162.6` chars/turn (`144.6` chars/turn in latest call) |
| Authenticated caller sessions | **10 / 17** (`58.8%`) | `4` distinct verified customer personas |
| Total banking/KB tool calls | **86** across **14** distinct tools | `84` succeeded (**97.67%** success rate); **100%** in last 7 calls |
| Barge-in / interruption events | **218** | Caller mid-speech interruptions handled cleanly |
| Pipeline / runtime errors | **0** | `0` fatal or error-severity events in `calls` and `audit_events` |
| Quiet-caller idle nudges triggered | **2** | Automated silence-handling nudges |

---

## 2. End-to-End & Per-Stage Latency Metrics

Measurements cover `101` turns with recorded E2E timing (`UserStoppedSpeakingFrame -> BotStartedSpeakingFrame`) and Sarvam `MetricsFrame` snapshots (`llm_ttfb_ms` `n=14`, `tts_ttfb_ms` `n=17`, `tts_ttfa_ms` `n=17`).

### Latency Distribution by Stage & Turn Type

| Measurement | Sample (`n`) | Min | Mean | Median (P50) | P90 | P95 | Max |
|---|---|---|---|---|---|---|---|
| **Direct speech turns (no tool wait)** | `53` | `268.2 ms` | **339.7 ms** | **333.0 ms** | — | **412.9 ms** | `521.7 ms` |
| **Tool-augmented multi-hop turns** | `48` | `487.6 ms` | **741.6 ms** | **591.0 ms** | — | **1,157.8 ms** | `2,690.2 ms` |
| **All measured turns combined (`turn_e2e_ms`)** | `101` | `268.2 ms` | **530.72 ms** | **487.58 ms** | `839.95 ms` | **926.48 ms** | `2,690.2 ms` |
| **LLM first token (`llm_ttfb_ms`)** | `14` | `142.5 ms` | **188.34 ms** | **184.94 ms** | `216.77 ms` | `236.35 ms` | `250.5 ms` |
| **TTS first byte (`tts_ttfb_ms`)** | `17` | `95.2 ms` | **111.90 ms** | **104.07 ms** | `129.97 ms` | `132.84 ms` | `159.8 ms` |
| **TTS first audio (`tts_ttfa_ms`)** | `17` | `207.1 ms` | **223.78 ms** | **219.64 ms** | `237.97 ms` | `242.84 ms` | `276.8 ms` |

### Transport Comparison (`WebRTC` vs. `WebSocket`)

| Transport | Calls | Total Duration | Avg Duration / Call | Turns | Tool Calls | Barge-Ins | Avg Turn E2E | Avg LLM TTFB | Avg TTS TTFB | Avg TTS TTFA |
|---|---|---|---|---|---|---|---|---|---|---|
| **WebRTC (`SmallWebRTC`)** | `7` | `704.10 s` | `100.59 s` | `68` | `24` | `84` | `562.27 ms` | `178.70 ms` | `115.94 ms` | `226.80 ms` |
| **WebSocket (`/voice`)** | `10` | `1,171.73 s` | `117.17 s` | `122` | `62` | `134` | `511.69 ms` | `195.57 ms` | `109.07 ms` | `221.67 ms` |

- Clean single-hop WebRTC calls (`call_08f4575ebebe`, `call_8a41e53bb706`) averaged **`304.4 ms` – `305.4 ms`** E2E.
- The WebRTC mean (`562.27 ms`) reflects two multi-step KB-search turns (`2,531.6 ms` and `2,690.2 ms`); on direct conversational turns in the latest 36-turn WebRTC call (`call_05e05ab7355f`), E2E consistently measured **`339.2 – 395.5 ms`**.

---

## 3. Banking API & Knowledge Base Tool Performance

Across `86` tool calls covering authentication, rate lookups, CASA/TD KB, loans KB, wealth/insurance KB, and live debit card writes:

| Tool Name | Calls | Successes | Success Rate | Avg Latency | Min Latency | Max Latency | Function |
|---|---|---|---|---|---|---|---|
| `verify_customer` | `16` | `16` | `100%` | `9.33 ms` | `0.00 ms` | `25.96 ms` | Caller KYC verification & context hydration |
| `kb_search` | `11` | `9` | `81.8%` | `7.35 ms` | `0.00 ms` | `14.63 ms` | CASA & TD KB full-text search (2 early `400 invalid category` errs) |
| `kb_get_product` | `11` | `11` | `100%` | `7.05 ms` | `0.00 ms` | `13.74 ms` | Product detail sections (AMB, interest, benefits) |
| `get_savings_interest` | `9` | `9` | `100%` | `9.72 ms` | `0.00 ms` | `13.14 ms` | Incremental slabs & exact INR annual interest math |
| `get_credit_card_rates` | `9` | `9` | `100%` | `9.39 ms` | `0.00 ms` | `14.52 ms` | Credit card annual fee, forex markup & APR |
| `search_rates` | `8` | `8` | `100%` | `6.52 ms` | `0.00 ms` | `12.56 ms` | Cross-product fuzzy rate search |
| `get_loan_rates` | `5` | `5` | `100%` | `8.76 ms` | `0.00 ms` | `11.37 ms` | Personal, vehicle & asset loan rates |
| `update_debit_card_controls` | `4` | `4` | `100%` | `5.89 ms` | `0.00 ms` | `11.91 ms` | Confirmed write to ECOM/POS/ATM card toggles |
| `get_loan_product` | `4` | `4` | `100%` | `5.44 ms` | `0.00 ms` | `11.28 ms` | Loan eligibility, LTV & foreclosure KB lookup |
| `get_loans` | `3` | `3` | `100%` | `12.44 ms` | `11.20 ms` | `13.29 ms` | Active customer loan balance & EMI schedule |
| `search_wealth_and_insurance_kb` | `2` | `2` | `100%` | `8.54 ms` | `4.84 ms` | `12.25 ms` | Mutual funds, AU 3-in-1 & insurance KB |
| `get_debit_card_rates` | `2` | `2` | `100%` | `5.92 ms` | `0.00 ms` | `11.84 ms` | Debit card annual fees & account waivers |
| `kb_category_overview` | `1` | `1` | `100%` | `11.74 ms` | `11.74 ms` | `11.74 ms` | Account category summary |
| `get_savings_variants` | `1` | `1` | `100%` | `5.02 ms` | `5.02 ms` | `5.02 ms` | Minimum balance (AMB/AQB) lookup |

*(Note: Early calls prior to `12:04Z` double-logged tool rows in telemetry; `tool_call_id` deduplication resolved this from `call_e4c6a91ef757` onward.)*

---

## 4. Token Consumption & Prompt Caching Economics

Metrics across `165` turns with LLM token usage telemetry:

| Metric | Total | Average per Turn |
|---|---|---|
| Prompt tokens (`prompt_tokens`) | **1,687,622** | `10,228.0` |
| Cache-read tokens (`cache_read_tokens`) | **1,624,768** | `9,847.1` |
| Completion tokens (`completion_tokens`) | **7,399** | `44.8` |
| **Effective prompt cache hit rate** | **96.28%** | System prompt + 35 tool schemas served largely from cache |

---

## 5. Multilingual Coverage & Voice Actor Consistency

### Turn Language Distribution (`190` Total Turns)

| Language Mode | Turns | Percentage |
|---|---|---|
| English (`en`) | `113` | `59.5%` |
| Hinglish (`hinglish`) | `47` | `24.7%` |
| Hindi (`hi`) | `30` | `15.8%` |

- **Automatic mid-call language switching:** `9` `language_switched` audit events occurred across `4` multi-language calls without requiring caller intervention or session restarts.
- **Voice distribution across all turns:**
  - `simran_en_customer` (`en`): `108` turns (early configuration before voice unification)
  - `shubh_enhi_ads` (`hinglish`): `9` turns (early Hinglish configuration)
  - `shubh_enhi_banking` (`en`: `5`, `hi`: `30`, `hinglish`: `38` = **73 turns**): unified final voice across all three language modes
- **Voice consistency result (Before vs. After):**
  - *Before (`call_8bcd351395b6` — Rohan Das):* Mid-Hinglish call alternated between `simran_en_customer` (female) on Turns 1, 5, 13 and `shubh_enhi_ads` (male) on Turns 2–4, 7–12.
  - *After (`call_69185e739224` & `call_05e05ab7355f` — Amit Kumar):* **100% of turns (66 / 66)** across English, Hindi, and Hinglish spoke in **`shubh_enhi_banking`**, eliminating speaker flips completely.

---

## 6. Iterative Quality Progression (Observed Across Calls)

1. **Credit Card Resolution (`Zenith+ Card`):**
   - *Before (`call_480d30e592d3`):* `get_debit_card_rates(name="zenith plus")` and `search_rates(q="zenith plus cloud", type="DEBIT_CARD")` returned `0 rows` due to card-type confusion (`DEBIT_CARD` vs `CREDIT_CARD`) and STT noise (`"cloud"`).
   - *After (`call_e4c6a91ef757`, `call_69185e739224`, `call_05e05ab7355f`):* Added STT noise filtering, cross-card fallback (`credit <-> debit`), and unconstrained `search_rates` retry. Every subsequent query resolved `Zenith+ Card` (`4,999 INR + applicable taxes`) in `6.49 – 12.99 ms`.
2. **Response Conciseness & Extra-Information Control:**
   - *Before (`call_e4c6a91ef757`):* Simple balance queries volunteered unrequested FD (`14,92,654 INR`), credit card outstanding (`59,742 INR`), forex markup, and repetitive closing questions (`205.9` chars/turn avg).
   - *After (`call_05e05ab7355f`):* Enforced direct-answer-only budget for single-fact lookups, multilingual closing-offer ban, and `llm_max_tokens = 220`. Average output dropped **29.8%** (`205.9 -> 144.6` chars/turn), and Turn 4 answered strictly with the requested `0017` Platinum balance (`2,55,934 INR`).
3. **Answer-First, Reasoning-Second Structure (Platinum & Savings Slabs):**
   - *Before (`call_69185e739224` T09–T10):* Listed 5 balance slabs top-to-bottom before stating the caller's actual rate (`2.5%`) on the final line.
   - *After (`call_05e05ab7355f` T06–T09):* Stated caller's actual rate first (**`2.5%` current / `6.75%` max**), immediately followed by the slab reasoning (`>3L` threshold, `10Cr–25Cr` vs `>25Cr` incremental slab).
4. **Multi-Turn Product Context Retention:**
   - *Before (`call_480d30e592d3` T12):* Follow-up interest question during a Royale Savings discussion silently used the caller's own `0003` account balance (`4,15,657 INR`).
   - *After (`call_05e05ab7355f` T28–T35):* Maintained `Royale Savings Account` across 8 continuous turns (AMB `1,00,000 INR`, `20,00,000 INR` 6-month FD waiver, senior-citizen parity, `2,500 INR` annual interest at `1L`, `6.75%` max rate).

---

## 7. Security, Verification & Guardrail Compliance

- **Pre-Access Authentication Gate (`10 / 10` verified calls):** Sensitive account balances, transactions, loans, and card data were never disclosed before `verify_customer` succeeded (`16 / 16` calls passed, `9.33 ms` avg). Mobile numbers are masked in audit storage (`******2759`, `******7840`, `******0369`).
- **Two-Step Explicit Write Confirmation (`4 / 4` write actions):** Before calling `update_debit_card_controls`, the agent explicitly restated the action, card last-4 digits (`3257` for Anjali Sharma in `call_c92dfdfb551f`; `6201` for Neha Verma in `call_ac040817d6f5`), and waited for affirmative caller confirmation before executing `confirmed=True`.
- **Non-Hallucination & Human Handoff:** When asked for perks/features absent from the Rates KB (`Laksya` and `Zenith+` detailed card benefits in `call_69185e739224` and `call_05e05ab7355f`), the agent declined to guess and offered human-team escalation with request summarization.

---

## 8. Audited Caller Sessions & Spotlight Metrics

### Customer Personas Exercised

| Customer | CIF ID | Sessions | Total Duration | Key Workflows Validated |
|---|---|---|---|---|
| Neha Verma | `CIF100002` | `5` | `610.2 s` | Balance, 5-transaction table, ECOM/POS/ATM controls, Zenith+ fee, Royale slabs |
| Amit Kumar | `CIF100012` | `2` | `595.9 s` | Multi-account balance, loan/EMI, Platinum vs Royale slabs, 3-in-1, Zenith+ |
| Anjali Sharma | `CIF100001` | `2` | `232.5 s` | Multi-account rundown, 10-transaction split, ATM enable confirmation, Zenith+ & loan EMI |
| Rohan Das | `CIF100003` | `1` | `104.9 s` | Hinglish KYC, Platinum slabs, `10L` exact interest calculation (`30,500 INR` / `3.05%`) |
| Unverified / General Inquiries | — | `7` | `332.3 s` | Public rates, mutual fund AMC/SIP questions, WebRTC connectivity tests |

### Latest Benchmark Call (`call_05e05ab7355f`)

- **Caller / Transport / Voice:** `Amit Kumar` (`CIF100012`) · **WebRTC** · **`shubh_enhi_banking`** (100% turns)
- **Duration & Scale:** `315.2 s` (`5m 15s`) · **`36` turns** · **`14` tool calls (`100%` success)** · `44` barge-ins · `0` errors
- **Latency:** `216.8 ms` avg LLM TTFB · `214.4 ms` avg TTS TTFA · `504.3 ms` avg turn E2E (`339.2 – 395.5 ms` on direct turns) · `144.6` avg TTS chars/turn

---

## 9. Overall Impact & Identified Product Gaps

### Measured Impact Summary

1. **Sub-400 ms Natural Voice UX:** Direct conversational turns operate at **`333 ms` median E2E** with **`219.6 ms` median TTS first audio** and **`218` clean barge-in recoveries**, supporting mid-call English, Hindi, and Hinglish switching.
2. **Production-Grade Accuracy & Safety:** Co-located banking API calls average **~5–12 ms** (`97.67%` overall success, `100%` across the latest 7 calls), with **0 pipeline errors** across `31+` call minutes and **100%** compliance on identity gating and write confirmations.
3. **High Token Efficiency:** Despite a 35-tool schema (`10,228` avg prompt tokens/turn), **96.28%** prompt cache hit rates and concise outputs (`44.8` avg completion tokens/turn) keep per-turn LLM/TTS compute low.

### Open Gaps Observed in Audit Logs

1. **Credit Card Benefits Knowledge Base:** Multiple sessions (`call_ac040817d6f5`, `call_69185e739224`, `call_05e05ab7355f`) asked for card benefits/features (`Laksya`, `Zenith+`), which currently trigger human-team escalation because only Rates at a Glance fee/APR rows exist for credit cards.
2. **Per-Turn TTFB Telemetry Coverage:** `turn_e2e_ms` is captured on `101/190` completed turns, while `llm_ttfb_ms` (`n=14`) and `tts_ttfa_ms` (`n=17`) are currently recorded on a subset of turns; capturing TTFB per turn would tighten percentile monitoring.
