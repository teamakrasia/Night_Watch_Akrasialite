# Night Watch

Real-time fraud decision service for **Byte City Bank**, built for the **RUET CSE Fest 2K27 AI Hackathon — Mission 01: Night Watch**.

Night Watch receives every event of a simulated banking night over HTTP, restores the events into their true order, keeps the bank's ledger for that night, compiles the risk desk's English fraud rules into an exact rule tree, and returns the one correct decision for every delivery — synchronously, under an 8-second budget, with several nights in flight at once.

The implementation follows the *Night Watch Problem Statement* and *Night Watch Rule Language* documents as the single source of truth for the API contract, bank mechanics, error taxonomy, and the keyword table.

---

## Table of contents

- [Mission context](#mission-context)
- [Capabilities](#capabilities)
- [API](#api)
- [Decision pipeline](#decision-pipeline)
- [Rule language engine](#rule-language-engine)
- [Facts and features](#facts-and-features)
- [Bank mechanics](#bank-mechanics)
- [Delivery semantics](#delivery-semantics)
- [Error contract](#error-contract)
- [Architecture](#architecture)
- [Project layout](#project-layout)
- [Getting started](#getting-started)
- [Testing](#testing)
- [Night 0 replay](#night-0-replay)
- [Container image](#container-image)
- [Deployment notes](#deployment-notes)
- [Spec traceability](#spec-traceability)
- [Design notes](#design-notes)

---

## Mission context

It is 10 PM in Byte City. Salaries have landed, wedding season is at its peak, and remittances are pouring in. A crew that has been probing the bank for weeks strikes tonight: account takeovers, mule chains, scam calls, stolen cards, dormant accounts woken up and emptied.

The risk desk writes the rules in plain English and can replace the whole ruleset mid-night. Night Watch is the engine that enforces them exactly — while the delivery is messy (events arrive late, twice, out of order, or never), and while money must remain real: every account balance, hold reservation, and freeze has to stay correct.

Each night is an isolated `session_id` with `seq = 1 … N`, beginning with `SESSION_START` and ending with `SESSION_END`. Nothing carries between nights.

## Capabilities

| Area | What the service does |
|---|---|
| **Rule engine** | Compiles each spoken rule text into the exact condition tree of the rule language, using the published keyword table — never sentence templates. Handles outcome-first wording, nested `both … and …` / `either … or …` / spoken lists, boundary phrases, quoted lists, empty groups, and type-strict comparisons. |
| **Facts & features** | Computes all 8 built-in facts and all keyword-table window features from the night's processed history, with inclusive windows, Dhaka time semantics, and `null` for missing values. Echoes only the facts the enabled live ruleset reads. |
| **Ordering** | Buffers out-of-order events and releases them in `seq` order. A configurable gap timeout (`gap_timeout_ms`, default 1500 ms) gives up on lost events instead of waiting forever. |
| **Idempotency** | A repeated delivery replays the exact stored response for that `seq` — even if the ruleset has changed since. Conflicting payloads return `PAYLOAD_MISMATCH`; late events for an abandoned slot return `STALE_SEQ`. |
| **Ledger** | Available balance = settled balance − reserved holds. Approve debits, inbound credits (even when frozen), holds reserve, analyst verdicts release or capture. |
| **Holds** | Hourly analyst capacity by the Dhaka clock; only final holds consume capacity; capacity never returns within the hour. |
| **Consequences** | Analyst verdicts, `FREEZE` actions, and confirmed-fraud payee propagation carry forward for the rest of the night. |
| **Concurrency** | One serialized actor per session; sessions run concurrently. Race-tested under concurrent mixes. |
| **Validation** | Full request schema enforcement and the exact `400/409/422` error contract. |
| **Isolation** | Every night owns its balances, history, ruleset, holds, freezes, and responses. |

## API

The grader calls exactly two endpoints.

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/health` | Readiness probe: `200 {"status":"ok"}` |
| `POST` | `/decide` | One event in, one response out |

The server listens on `PORT` (default `8080`).

### `POST /decide` — request

Every request is one JSON object: the envelope (`session_id`, `seq`, `type`, `ts`, `received_at`) plus the fields of its type. Timestamps are whole-second Bangladesh time, always `YYYY-MM-DDTHH:MM:SS+06:00`. `received_at` never precedes `ts` and is never used by any rule or pipeline step. Unknown fields are ignored.

Supported event types:

```text
SESSION_START  SESSION_END     RULES_UPDATE    ANALYST_VERDICT
TRANSFER       MFS_CASHOUT     CARD_TXN        BILL_PAY
SALARY_CREDIT  REMITTANCE_IN   LOGIN           PASSWORD_RESET
DEVICE_CHANGE  SIM_SWAP        BENEFICIARY_ADD
```

Example — a money-out event:

```json
{
  "session_id": "S-014",
  "seq": 6,
  "type": "TRANSFER",
  "ts": "2026-12-10T23:20:00+06:00",
  "received_at": "2026-12-10T23:20:03+06:00",
  "customer": {
    "id": "C-113",
    "segment": "SALARIED",
    "age_band": "26-35",
    "account_age_days": 1460,
    "last_active_days": 1,
    "avg_monthly_out": 30000,
    "home_geo": "Rajshahi"
  },
  "account_id": "A-113",
  "amount": 15000,
  "rail": "NPSB",
  "device_id": "D-ff02",
  "geo": "Dhaka",
  "counterparty": {
    "account_id": "X-771",
    "bank": "Eastern Bank",
    "name": "Rakib Traders",
    "first_seen": null
  },
  "memo": "invest bonus"
}
```

### `POST /decide` — response

Every valid event gets HTTP 200 and one JSON object:

```json
{
  "decision": "HOLD",
  "reason_codes": ["ACCOUNT_TAKEOVER"],
  "matched_rules": ["R-ATO-03"],
  "actions": [],
  "balance_after": 85000,
  "facts": {
    "account.balance": 100000,
    "f.failed_logins_45m": 3,
    "f.mins_since_sim_swap": 25
  },
  "explanation": "HOLD by R-ATO-03 (ACCOUNT_TAKEOVER)."
}
```

- `decision` — `APPROVE` / `HOLD` / `DECLINE` for money-out events; `APPROVE` for money coming in; `ACK` for everything else.
- `reason_codes` - for rule-engine decisions, reasons from matched rules whose decision is the winning rule-engine decision (in matched order, de-duplicated); or one system/pipeline code (e.g. `ACCOUNT_FROZEN`, `INSUFFICIENT_FUNDS`, `HOLD_CAPACITY_EXCEEDED`). `["NONE"]` when there is nothing to report; if multiple reason codes are present, `NONE` is not included.
- `matched_rules` — rule ids in evaluation order (priority ascending, ties by id).
- `actions` — `[]` or one `{"type":"FREEZE","account_id":"…"}`.
- `balance_after` — available balance after the event (money events only).
- `facts` — every feature and built-in fact that an enabled live rule reads, with `null` for missing values. Event fields are never echoed, and facts of disabled rules are never computed.
- `explanation` — human-readable rationale; required on money events, not scored.

Non-money events answer exactly:

```json
{"decision":"ACK","reason_codes":["NONE"],"matched_rules":[],"actions":[]}
```

## Decision pipeline

Every valid, new money event runs the pipeline in spec order. The first terminal step ends it, except that steps 5–7 always follow step 4.

```text
Money event
   │
   ├─ 1. Money in (SALARY_CREDIT, REMITTANCE_IN)
   │      credit always, even if frozen → APPROVE ["NONE"]
   │
   ├─ 2. Frozen account        → DECLINE ["ACCOUNT_FROZEN"]
   ├─ 3. Insufficient funds    → DECLINE ["INSUFFICIENT_FUNDS"]
   │
   ├─ 4. Rule engine           → APPROVE / HOLD / DECLINE + reasons + matched rules
   │
   ├─ 5. Hold capacity         → HOLD becomes APPROVE ["HOLD_CAPACITY_EXCEEDED"]
   ├─ 6. Freeze                → DECLINE + freeze:true yields a FREEZE action
   └─ 7. Apply and store       → ledger effect, balance_after, response stored under seq
```

Responses from steps 2 and 3 carry empty `matched_rules` and `actions` and are stored like any other response; they do not reach the rule engine, so they need no facts.

## Rule language engine

Rulesets arrive as JSON metadata (`version`, `default`, and each rule's `id`, `priority`, `enabled`) plus one piece of natural English per rule — the `text`. The engine compiles each text on the spot and evaluates the enabled rules in priority order.

### Compilation

`rules.CompileText` (`rules/parser.go`) follows the desk's published conventions rather than memorising sentences:

1. **Protect literals** — numbers and quoted strings are replaced with placeholders before any structural work, so commas and conjunctions inside lists such as `"Cash"`, `"GROCERY"` or Bangla memo words can never split a clause.
2. **Normalise boundaries** — phrases like `X or more`, `no more than X`, `less than X` are converted to `gte` / `lte` / `gt` / `lt` operators, and `is missing or null` to `is_missing`.
3. **Extract the outcome** — decision, fraud reason, freeze flag, and stop flag are parsed once, in any position, and removed from the condition text.
4. **Rebuild the condition tree** — spoken grouping (`both … and …`, `either … or …`, `all of these: …`, `three things: …`, comma lists) becomes nested `all` / `any` / `not` nodes; noun lists of event types are kept intact.
5. **Recover facts by meaning** — features are matched by their dimensions (aggregation, event types, shared key, window, inclusive flag, filter, field) against the keyword table; built-in facts and event fields are recovered from their published phrases.
6. **Verify** — every number said in the text must survive into the compiled tree. A missing decision phrase marks the ruleset uncompilable, returning `422` instead of crashing.

For example, this spoken rule:

> Decline it as an account takeover and freeze the account when three things come together: the customer's latest SIM swap was 60 minutes ago or less, it's a transfer to a payee this customer has never paid before, and either the amount is at least 50000 Taka or this account already made at least 1 outgoing payment (a transfer, MFS cash-out, card payment or bill payment) in the 10 minutes before this one. Once that matches, don't check any further rules.

compiles to:

```json
{
  "when": {
    "all": [
      { "fact": "f.mins_since_sim_swap", "op": "lte", "value": 60 },
      { "fact": "counterparty.is_new",  "op": "eq",  "value": true },
      { "any": [
          { "fact": "event.amount",     "op": "gte", "value": 50000 },
          { "fact": "f.out_count_10m",  "op": "gte", "value": 1 }
      ] }
    ]
  },
  "then": { "decision": "DECLINE", "reason": "ACCOUNT_TAKEOVER", "freeze": true },
  "stop": true
}
```

Compilation is deliberately **lenient**: a best-effort rule is worth more than a `422`, which is never the expected answer. Only a ruleset that cannot yield a usable decision returns `422 COMPILATION_FAILED`. Per spec, that event still takes its `seq`'s turn: a failed `SESSION_START` leaves the night alive with config and accounts but no rules (its default applies), and a failed `RULES_UPDATE` leaves the previous ruleset in force. A duplicate of a failed update receives the same `422`.

### Evaluation

`rules.Ruleset.Evaluate` (`rules/eval.go`) walks enabled rules in priority order:

- A rule whose condition is true is recorded in `matched_rules`.
- A `stop` rule ends evaluation immediately; a non-matching stop rule has no effect.
- The final decision is the most severe among matched rules (`DECLINE` > `HOLD` > `APPROVE`).
- `reason_codes` are the winning rule-engine decision's reasons, taken only from matched rules whose decision equals that winning decision, de-duplicated, in matched order (if multiple reason codes are present, `NONE` is not included).
- A freeze applies only when the final decision is `DECLINE` and a matched `DECLINE` rule asked for it.
- With no match, the ruleset's `default` decision and reason apply.

Operators are type-strict exactly as specified: `eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `in`, `not_in`, `contains_any` (NFC-normalised, case-insensitive substring match), and `is_missing`. Any fact that is missing, `null`, or of an incompatible type makes every operator except `is_missing` false — including `neq` and `not_in` — and surrounding `not` groups invert that false as intended.

## Facts and features

The engine implements the complete keyword table:

- **Event fields** — any field of the current event by dotted path (`event.amount`, `event.customer.segment`, `event.merchant.country`, …), with absent or `null` paths counting as missing.
- **8 built-in facts** — `account.balance`, `txn.hour`, `txn.geo_is_home`, `txn.amount_pct_of_monthly_avg`, and the counterparty facts `is_new`, `first_seen_days`, `confirmed_fraud`, `mins_since_beneficiary_add`, each restricted to the event types the table defines.
- **49 window features** — counts, sums, maxima, distinct values, latest values, and elapsed minutes over all keyword-table windows (5–120 minutes), with the correct shared key (account, customer, card, device, payee), event-type set, filter (`failed`, `success`, `big`, `small`, `newpayee`), and inclusive-current-event rule.

Feature computation (`features.go`) reads only the session's processed history, so a feature is available to a new rule immediately after a `RULES_UPDATE` even when no earlier rule ever read it — and it sees every valid, non-duplicate event processed so far, whatever decision it received. Event time windows are inclusive at both ends, and "minutes since" values are whole minutes rounded down. Every fact is memoised per event.

<details>
<summary><strong>Feature keywords by family</strong></summary>

| Family | Keywords |
|---|---|
| Agent / MFS | `f.agents_90m`, `f.cash_count_60m`, `f.cash_max_45m`, `f.cashouts_10m` |
| Bills | `f.bills_20m` |
| Cards | `f.card_30m`, `f.card_cnt_5m`, `f.card_count_10m`, `f.card_max_120m`, `f.card_max_30m`, `f.card_txn_15m`, `f.small_card_10m` |
| Payee / senders | `f.cp_senders_30m`, `f.payers_60m`, `f.senders_15m`, `f.senders_to_cp_60m` |
| Outgoing totals | `f.out_cnt_60m`, `f.out_count_10m/15m/20m/25m/30m`, `f.out_sum_15m/30m/60m/90m`, `f.out_sum_30m_inc`, `f.out_new_sum_90m`, `f.tr_max_60m`, `f.cust_amt_60m` |
| Failed logins | `f.failed_25m`, `f.failed_logins_20m/30m/45m/60m`, `f.dev_fail_30m`, `f.mins_since_fail` |
| Logins / devices | `f.dev_people_60m`, `f.dev_big_60m`, `f.devices_60m`, `f.mins_since_login`, `f.mins_since_device_change`, `f.new_device` |
| Memo / reset history | `f.last_memo`, `f.last_out_memo`, `f.last_reset_method`, `f.mins_since_reset` |
| Dormancy / recency | `f.mins_since_out`, `f.mins_since_sim_swap` |

</details>

## Bank mechanics

### Ledger

Each `A-` account opens the night with `config.accounts[].balance`. The available balance is what remains after every approved debit, reserved hold, and credit.

| Outcome | Settled balance | Reserved | Receiver (INTERNAL transfer) |
|---|---|---|---|
| `APPROVE` | debited | — | credited immediately |
| `HOLD` | — | debited | credited only if an analyst later says `LEGIT` |
| `DECLINE` | — | — | — |
| Money in | credited | — | — |

`balance_after` is the available balance after the event is applied.

### Holds and analyst capacity

- Analysts can take at most `hold_capacity_per_hour` final holds in each Dhaka-clock hour in which held events happened.
- A `HOLD` downgraded to `APPROVE` at step 5 uses no capacity.
- Capacity never returns within the hour, even after a hold is resolved.

### Analyst verdicts

`ANALYST_VERDICT` names an earlier event by `ref_seq`:

- `FRAUD` on an open hold releases the reservation.
- `LEGIT` on an open hold captures it as a final debit (and credits the receiving account for an `INTERNAL` transfer).
- Any other verdict (not a hold, already resolved, never processed, abandoned, future, or not a money event) has no money effect.
- A `FRAUD` verdict on a `TRANSFER` marks its payee as a confirmed fraudster for every later transfer to that account.

### Freeze

A freeze immediately returns an `actions` entry and lasts for the rest of the night. All later money-out events from the account are declined at step 2; money coming in is unaffected.

## Delivery semantics

### Ordering and gaps

- Events are ordered by `seq`, starting at 1.
- An event that arrives early is buffered; when the expected `seq` arrives, the buffer drains in order.
- When a gap opens, the session arms a timer for `config.gap_timeout_ms` (default 1500 ms). On expiry, every `seq` below the smallest buffered one is considered lost, and processing resumes there.
- A late copy of an abandoned event arrives after the night has moved past its slot and receives `409 STALE_SEQ`.

### Duplicates and idempotency

- The canonical payload for identity excludes `received_at` (transport metadata, per spec) and compares everything else.
- The first processed response for a `seq` is stored and replayed byte-for-byte for duplicate deliveries, including `422 COMPILATION_FAILED`.
- Same `seq` with a different payload → `409 PAYLOAD_MISMATCH`.
- A duplicate that arrives while its `seq` is still buffered is grouped with the original and answered with the same result.

### Sessions and isolation

- The first valid `SESSION_START` creates the night; any event for an unknown session gets `400 UNKNOWN_SESSION`.
- Balances, history, ruleset, holds, freezes, fraud payees, and stored responses all live inside the session.
- Sessions are fully independent and processed concurrently; a slow or stalled night never blocks another.

### Concurrency

Each session is an actor with its own goroutine and input channel. Arrival, buffering, gap expiry, evaluation, and ledger updates are serialized per night, which removes account-level races by construction while allowing many nights to run in parallel. Requests wait for their decision within an internal 7.5 s budget so the 8 s HTTP limit is never exceeded.

## Error contract

Errors have a status and `{"error":"<CODE>"}`.

| Status | Code | When |
|---|---|---|
| `400` | `MALFORMED_JSON` | Body is not valid JSON or not a JSON object (also oversized bodies, > 8 MiB). |
| `400` | `MISSING_FIELD` | A required field is absent or `null`. |
| `400` | `INVALID_FIELD` | Wrong type or impossible value: non-integer/non-positive amount, unknown rail, malformed timestamp, `received_at` before `ts`, … |
| `400` | `UNKNOWN_TYPE` | `type` is not one of the event types. |
| `400` | `UNKNOWN_SESSION` | No `SESSION_START` has been accepted for the `session_id`. |
| `400` | `UNKNOWN_ACCOUNT` | A money event's account, or an `INTERNAL` transfer's counterparty, is not in `config.accounts`. |
| `409` | `PAYLOAD_MISMATCH` | A known `seq` arrives with a different payload. |
| `409` | `STALE_SEQ` | An event arrives after the night has moved past its `seq`. |
| `422` | `COMPILATION_FAILED` | A valid `SESSION_START` / `RULES_UPDATE` ruleset could not be compiled. Takes its `seq`'s turn. |

An invalid `400` event changes no state, is not stored, and does not consume its `seq`'s slot.

## Architecture

```text
                       ┌──────────────────────────────┐
  POST /decide ──────► │ main.go                      │
                       │  body limit → decode →       │
                       │  validate → account check    │
                       └──────────────┬───────────────┘
                                      │ submit(seq, canon)
                       ┌──────────────▼───────────────┐
                       │ store.go   session registry  │
                       └──────────────┬───────────────┘
                                      │ one actor per session
                       ┌──────────────▼───────────────┐
                       │ session.go                   │
                       │  seq ordering · buffer ·     │
                       │  gap timer · duplicates ·    │
                       │  stored responses            │
                       └──────────────┬───────────────┘
                                      │ in-order event
                       ┌──────────────▼───────────────┐
                       │ pipeline.go                  │
                       │  money in · frozen · funds · │
                       │  rules · capacity · freeze · │
                       │  ledger · verdicts           │
                       └───────┬──────────────┬───────┘
                               │              │
                 ┌─────────────▼───┐   ┌──────▼─────────────┐
                 │ compile.go      │   │ features.go        │
                 │ ruleset decode  │   │ history features,  │
                 │ + compilation   │   │ built-in facts     │
                 └─────────┬───────┘   └────────────────────┘
                           │
                 ┌─────────▼─────────────────────────────┐
                 │ rules/                                │
                 │  parser.go, parser_facts.go           │
                 │  eval.go, meta.go                     │
                 │  English → condition tree → outcome   │
                 └───────────────────────────────────────┘
```

## Project layout

```text
main.go        HTTP routes, PORT configuration, request entry, replay flag
session.go     per-session actor: seq ordering, buffering, gap timer,
               duplicate handling, config parsing, stored responses
store.go       concurrency-safe session registry
pipeline.go    decision pipeline, ledger, holds, verdicts, freeze, facts response
features.go    keyword-table features and built-in facts from session history
validate.go    request schema, enums, and error contract
compile.go     ruleset decoding and compilation into the rule AST
util.go        JSON canonicalisation, Dhaka time, dotted-path lookup, errors
replay.go      developer replay of a Night 0-style file with field-level diff
rules/
  parser.go         spoken-rule preprocessor, outcome extraction, condition tree
  parser_facts.go   feature descriptor recovery and fact phrase table
  eval.go           rule AST, operators, fact collection, evaluation
  meta.go           event types, built-in fact names, feature keyword table
*_test.go      API, parser, evaluator, concurrency, Night 0 replay tests
Dockerfile     static build → distroless non-root runtime
```

## Getting started

### Requirements

- Go 1.26 or newer
- Docker (optional, for the container image)

### Run locally

```sh
go run .
```

The service starts on `http://localhost:8080`. Set another port with `PORT=9000 go run .`.

```sh
curl -i http://localhost:8080/health

curl -i -X POST http://localhost:8080/decide \
  -H 'Content-Type: application/json' \
  --data-binary @event.json
```

### Build

```sh
go build -o nightwatch .
```

## Testing

```sh
go test ./...
go test -race ./...
go vet ./...
```

The test suite exercises the full contract:

- request validation and every error code,
- out-of-order waves, duplicates, payload mismatches, and stale sequences,
- `422` slot consumption and failed-start/failed-update ruleset behaviour,
- hold capacity per Dhaka hour, verdict release/capture, internal credits, and freeze,
- facts echoing restricted to enabled live rules, missing facts as `null`, inclusive windows,
- concurrent bursts without overspending, session isolation, health, and the parser's wording variants.

## Night 0 replay

The companion practice night is not part of the service. Two ways to use it:

1. **Test suite** — place `Night_Watch_Night_0.json` at `../problem_set/Night_Watch_Night_0.json` relative to the repository root; `TestNight0Replay` then runs the official deliveries, including the out-of-order wave, and compares every field. Without the file, the test skips cleanly.
2. **Built-in replay** — point the binary at any night file:

```sh
go run . -replay /path/to/Night_Watch_Night_0.json
```

The replay runner mounts the real handlers on an in-process test server, sends each `ooo` wave concurrently (later seqs first, so re-ordering is genuinely exercised), and diffs status plus every response field, ignoring the unscored `explanation`. It exits 0 when the night matches and 1 with a field-level diff otherwise.

## Container image

```sh
docker build -t nightwatch .
docker run --rm -p 8080:8080 -e PORT=8080 nightwatch
```

The multi-stage build produces a static, stripped binary and runs it as the distroless `nonroot` user — no shell, no package manager, no runtime dependencies.

## Deployment notes

- **Health first.** The grader allows up to 90 seconds for `GET /health` before the first night, so free-tier cold starts are acceptable.
- **Keep it up.** The service must remain reachable for the entire 48-hour evaluation window.
- **Sessions live in memory.** State is per process and resets on restart. Run a single replica (or guarantee session affinity); do not horizontally scale behind a load balancer while a night is running.
- **HTTPS terminates at the platform.** The service speaks plain HTTP on `PORT`; deploy behind an HTTPS reverse proxy or a platform ingress.
- **Latency.** Every `/decide` call is answered within 8 seconds, including events buffered for re-ordering. The internal wait budget (7.5 s) leaves headroom for transport.
- **Resource use.** No database and no disk I/O on the request path; a small free-tier instance is sufficient for bursts of ~30 concurrent requests.

## Spec traceability

| Spec area | Implementation |
|---|---|
| §5 API contract | `main.go` — `/health`, `/decide`, PORT |
| §6 nights, order, duplicates | `session.go`, `store.go` |
| §7 request schema | `validate.go` |
| §8 response schema & codes | `pipeline.go`, `rules/eval.go` |
| §9 rules | `compile.go`, `rules/` |
| Rule Language §1.1–1.4 language & operators | `rules/parser.go`, `rules/eval.go` |
| Rule Language §1.5–1.6 facts & features | `features.go`, `rules/meta.go`, `rules/parser_facts.go` |
| Rule Language §1.7 wording conventions | `rules/parser.go`, `rules/parser_facts.go` |
| Rule Language §1.8 compilation failure (422) | `pipeline.go`, `session.go` |
| §10.1–10.5 bank mechanics | `pipeline.go`, `session.go` |

### Scoring alignment

| Dimension | Mechanism |
|---|---|
| Facts & features (18) | Complete keyword table; facts echoed only for enabled live rules; `null` for missing. |
| Rule engine (14) | Meaning-based compiler, strict operators, priority/stop/severity semantics. |
| Concurrency (12) | Per-session actor serialization; race-tested concurrent bursts. |
| Out-of-order handling (12) | Seq buffer, gap timer, stale detection. |
| Consequences (12) | Verdicts, release/capture, freeze, confirmed-fraud payees. |
| Ledger (10) | Available = settled − reserved; every pipeline branch updates consistently. |
| Idempotency (9) | Canonical payload comparison and stored byte-exact responses. |
| Validation (7) | Missing/invalid/unknown-type/session/account and 409/422 contracts. |
| Isolation (6) | All night state owned by the session. |

## Design notes

- **Meaning, not templates.** The rule compiler recovers each fact by matching a descriptor (aggregation, types, key, window, inclusive flag, filter, field) against the keyword table. Re-wordings after a `RULES_UPDATE` therefore compile to the same rule, and unknown phrases degrade to missing facts instead of false matches.
- **Leniency beats 422.** A best-effort compilation keeps the night scoring; a `422` is never the expected answer. Literal protection and number round-trip verification keep the best effort faithful.
- **Order is owned by the session, not the network.** `received_at` is ignored for identity and ordering; only `seq` and `ts` matter, exactly as the spec requires.
- **Facts are state-before-effect.** `account.balance` and the other facts are computed just before step 7 mutates the ledger, so they describe the moment the rules saw.
- **No hidden fraud checks.** The service applies only what the live ruleset says. When the desk's text and intent seem to differ, the text wins.

## Development tooling

- **Tooling:** OpenCode
- **AI models used:** DeepSeek V4.1, Iceman

---

Built for **RUET CSE Fest 2K27 — Byte City AI Hackathon, Mission 01: Night Watch**.
Department of CSE, Rajshahi University of Engineering & Technology.
