# `examples/shop` — toy system spec

A small checkout system with **realistic resilience mechanisms and bugs you can switch on**. It is three things at once:

1. **The thing Kazu is built against.** Build step 1 targets `checkout → payments → postgres`; later steps add services as Kazu gains features.
2. **Kazu's test oracle.** Every Kazu PR runs the shop the way a customer would and asserts the results (see "How Kazu's PRs use the shop").
3. **The quickstart demo.** `cd examples/shop && kazu run payments_db_down --base TAG=dev --head TAG=dev --head SHOP_BUG_NO_RECONNECT=1`: one bug switched on in head, one regression found.

It is laid out exactly like a customer repo (DESIGN.md §4.1): the **system** in `docker-compose.yml`, **traffic** as the k6 template, **checks** in `checks/` for Kazu's Python SDK image, and **`kazu.yaml`**. It follows the packaging rules Kazu asks of customers, which are Antithesis's rules: a complete, isolated system, no outbound internet, services reach each other by name.

Status: spec. Code lands in small PRs: one per service (with its Dockerfile and tests), then compose and traffic, then the Kazu config and checks.

---

## Ground rules

1. **Every bug must pass the shop's own test suite**, which is the suite a strong team writes: unit tests, plus integration tests across services covering every end-to-end path an order can take, including each way a dependency can fail during a request. A bug that suite catches demonstrates nothing, so it is redesigned or dropped. Kazu earns its place on what such a suite can't reasonably reach: dependencies failing mid-traffic, latency and contention under real concurrency, resource exhaustion, recovery over time.
2. **Misses are recorded, not patched.** Outcomes come from real runs. A miss is fixed only by a generic Kazu improvement that helps every customer, never by a shop-specific check.

The shop's checks are written by people who know its bugs, so the shop tests Kazu's mechanics; its catch rate is not evidence of what Kazu finds on real systems. That evidence comes from dogfooding.

---

## Non-goals

Keep it boring. Realistic enough to fail the way real systems fail, and no more.

- No auth, no UI, no real Stripe.
- No business logic beyond the business rules below.
- Target: about 1,500 lines of Go across all services, most of it configuring standard libraries, plus SQL, compose and manifests.
- No circuit breakers, caches, autoscaling or service mesh: backoff plus load shedding already produce the overload dynamics, and the rest are system-level choices rather than per-service mechanisms.

---

## Business rules

From the product spec. Rule 5 arrives with the worker (step 4) and rule 6 with fraud (step 2).

1. One order per idempotency key.
2. A customer is charged at most once per order.
3. A paid order has exactly one charge. A failed order has no charge.
4. Every order eventually leaves `pending` once dependencies are healthy.
5. Every paid order gets ledger entries, and each order's ledger entries sum to zero. Parked orders are excluded (handled manually).
6. Orders over 100000 cents are rejected by fraud.

---

## Services

All services are Go, one module, with **one binary and one image per service** (`shop-checkout:${TAG}`, ...), so base and head can differ in a single service. Images are `alpine`, so compose healthchecks can use `wget`. Services find each other **by name** (`payments`, `postgres`, ...), read from env vars with those names as defaults.

| Service | Protocol | Port | Calls | Arrives in build step |
|---|---|---|---|---|
| `checkout` | HTTP | 8080 | `payments`, `postgres`, `rabbitmq` (step 4) | 1 |
| `payments` | HTTP | 8081 | `fraud` (step 2), `fakestripe`, `postgres` | 1 |
| `postgres` | TCP | 5432 | — | 1 |
| `fakestripe` | HTTP | 12111 | — | 1 |
| `fraud` | gRPC | 9090 | — | 2 |
| `worker` | AMQP consumer | — | `rabbitmq`, `postgres` | 4 |
| `rabbitmq` | TCP | 5672 | — | 4 |
| `otel-collector` | OTLP | 4317 | — | 4 |

### Resilience mechanisms

Each is a standard library or pattern a real Go service uses, with one env var to tune it. Bug flags break exactly one of them.

| Mechanism | Implementation | Default |
|---|---|---|
| Database pools | `pgxpool` | 10 connections per service, 500 ms acquire timeout, redials after failures |
| Timeouts | `net/http` client; Postgres `statement_timeout`; request context passed to every downstream call and query | 1 s per payments attempt; 2 s per query; deadlines flow downstream |
| Retries | `cenkalti/backoff` | Exponential backoff with full jitter (100 ms base), max 3 attempts, same idempotency key; only timeouts, resets, 5xx and refused connections |
| Reconciler | Goroutine in checkout | Every 5 s, re-sends orders pending > 10 s with their original key |
| Load shedding | Concurrency limit in payments (a buffered channel) | 20 requests in flight; beyond that, an immediate 503 |
| Queue consumption | RabbitMQ prefetch, dead-letter exchange | Prefetch 10; after 3 failed deliveries → dead-letter queue, order marked `parked` |
| Realistic capacity | `fakestripe` responds in 200 ms ± 50 ms, like a real card processor; every request does real database work | Payments capacity ≈ 20 in flight / ~0.25 s ≈ 80 charges/s, set by limits and latencies rather than runner CPU, so it is the same on every machine |

The default traffic (100 iterations/s, 70% checkout) puts payments near 70 charges/s, close to capacity, so faults cause real queueing, pool pressure and shedding.

### `checkout`

| Endpoint | Behaviour |
|---|---|
| `POST /orders` | Body `{amount_cents}`, header `Idempotency-Key` (required). Inserts an order as `pending` and calls `POST /charges` on payments with the timeout and retry policy above. **2xx** → `paid`; **4xx, or every attempt refused or shed with 503** (definitely not processed) → `failed`; **any attempt timed out, reset or got another 5xx** (outcome unknown) → stays `pending` for the reconciler. Responds 200 with the order, or 202 while it is still pending. Publishes `order.paid` (step 4). A repeat of the same key returns the existing order, resuming the payment call if it is still `pending`. |
| `GET /orders/{id}` | The order. |
| `GET /orders?status=` | Orders filtered by status. |
| `GET /healthz` | 200 once the database is reachable. |

### `payments`

| Endpoint | Behaviour |
|---|---|
| `POST /charges` | Body `{order_id, amount_cents}`, header `Idempotency-Key`. Load shedding as above. Step 2+: calls `fraud.Check` for orders of 1,000 cents or more (denied → 402). Returns the existing charge if the key has one; otherwise calls `fakestripe` `POST /v1/charges` with the same key (processor failure → 502), then records the charge under a Postgres advisory lock on the key (lock, look up, insert if absent), so concurrent repeats record one charge. |
| `GET /healthz` | 200 once the database is reachable. |

### `fraud` (gRPC)

`Check(CheckRequest{order_id, amount_cents}) → CheckResponse{allow}`. Deterministic: deny if `amount_cents > 100000`. Stateless.

### `worker`

Consumes `order.paid` with prefetch 10. For each message, writes two ledger entries (debit customer, credit merchant) in one transaction, then acks. After 3 failed deliveries the message goes to the dead-letter queue and the order is marked `parked`.

### `fakestripe`

Plain HTTP on stripe-mock's port. `POST /v1/charges` responds in 200 ms ± 50 ms with a charge id, idempotent on `Idempotency-Key`, in memory. It stands in for an external card processor the way stripe-mock would in a sealed system.

---

## Data

One database, `shop`, with a Postgres schema per service. Each service owns its tables in `services/<name>/schema.sql` and connects with `search_path` set to its schema, so its queries never name another service's tables. The `migrate` one-shot job (compose) or an init Job (Kubernetes) applies every service's file. One database rather than one per service keeps cross-service checks a plain SQL join (`checkout.orders` with `payments.charges`).

- `checkout.orders (id, idempotency_key unique, amount_cents, status, created_at, updated_at)`: `id` is `ord_` + the key; status is `pending`, `paid` or `failed` (`parked` arrives with the worker).
- `payments.charges (id bigserial, stripe_id, order_id, idempotency_key, amount_cents, created_at)`: `idempotency_key` is deliberately **not** unique, and `id` is a serial rather than derived from the key: payments dedups under an advisory lock, so the race flag has something to break, and a second charge for an order shows up as a second row.
- The worker's `ledger_entries` arrive in step 4.

Every trial gets a fresh system, so checks query the tables directly; there is no run tagging. Order ids and processor charge ids derive from the idempotency key, and fakestripe's latency jitter from a hash of the key. The only randomness is retry jitter and the race flag below.

---

## Telemetry

Every service uses the standard OpenTelemetry Go SDK and exports over OTLP to `OTEL_EXPORTER_OTLP_ENDPOINT`, which the compose file points at an `otel-collector` service. Kazu aliases that name to its own receiver (DESIGN.md §6.8).

| Metric | Type | Service | Meaning |
|---|---|---|---|
| HTTP server/client request duration | histogram, by route | all HTTP services | OpenTelemetry semantic conventions |
| gRPC durations | histogram | payments, fraud | OpenTelemetry semantic conventions |
| `shop.orders.created` | counter | checkout | Orders accepted by `POST /orders` |
| `shop.payments.attempts` | counter, attr `outcome` | checkout | Every call to payments, including retries and reconciler calls |
| `shop.db.pool.acquire` | histogram (seconds) | checkout, payments | Time waiting for a database connection |
| `shop.orders.pending` | gauge | checkout | Orders currently `pending` |
| `shop.ledger.lag` | histogram (seconds) | worker | From `order.paid` publish to ledger write |
| `shop.queue.depth` | gauge | worker | Messages waiting in `order.paid` |

---

## Traffic

`load/traffic.js`: Kazu's k6 template (DESIGN.md §4.3), edited the way a customer would, run in `grafana/k6`. Kazu starts it once the system is ready; it sends at a constant arrival rate and exits after `DURATION`.

| Env var | Set by | Effect |
|---|---|---|
| `KAZU_SEED` | Kazu | Idempotency keys and amounts derive from it, so base and head send the same sequence. Amounts: about 70% below 1,000 cents, 30% at or above (so the fraud edge is exercised), and about 1% above the fraud limit |
| `DURATION` | the scenario's `env` | How long to send; 120 s unless a scenario changes it |
| `FLOW` | `kazu.yaml` | Weighted mix: `checkout` (create an order, then read it) and `browse` (read paid orders). Default `checkout:7,browse:3` |
| `RATE` | template default | 100 iterations/s |
| `DUPLICATE_RATE` | `kazu.yaml` | Fraction of orders submitted twice at once with the same key, like double-clicks. Default 0; the shop's config will use 0.05, and 0.3 in `double_click` |
| `CHECKOUT_URL` | — | Default `http://checkout:8080` |

The load never judges; it exits 0 if it sent its requests, whatever the responses were. Requests time out after 10 s.

---

## The shop's own test suite

What a strong team would have before Kazu, and the bar every bug must clear (ground rule 1). It runs with `go test ./...` in the shop's module; tests that need Postgres start it with testcontainers (one container per package, a fresh database per test), so they need Docker and nothing else. CI (`.github/workflows/pr-shop.yml`) runs it, builds every image, and starts the compose system to place one order end to end, which checks the wiring. Behaviour under load and faults is Kazu's job, starting with the no-fault baseline row V0.

| Layer | Covers |
|---|---|
| Unit, mocked dependencies | Order creation and idempotent repeat; each payments outcome (2xx → paid, 4xx → failed, refused → failed, timeout → pending); retry policy (attempt count, same key, which errors retry); reconciler picks up a pending order and resolves it; fraud boundary (100000 allowed, 100001 denied); payments dedup returns the existing charge; load shedding returns 503 above the limit; worker writes two balanced entries and acks; a message failing 3 times is dead-lettered and its order parked |
| Integration (`integration/`): the services over real HTTP, real Postgres, nothing mocked (RabbitMQ from step 4) | Each order path end to end, checked in checkout's API, payments' records and the processor: paid with one charge (→ two ledger entries, step 4); a repeated key returns the same order; ten simultaneous submits of one key make one order and one charge; payments unreachable → failed, no charge; payments shedding every attempt → failed, no charge; a timed-out call that charged anyway → pending, then reconciled with one charge; processor down → pending, then reconciled once it's back; a client retry racing the reconciler → one charge; an over-limit order fails with no charge (step 2) |

CI runs the suite once per bug flag with the flag on. A flag that makes any test fail is disqualified as a demonstration and must be rewritten or dropped. Where a bug's realistic version changes a test along with the code (`RETRY_NO_BACKOFF`, `NO_SHEDDING`, `REQUEUE_FOREVER`), the flag carries that test change too, the way the PR would, as long as the change is one a reviewer would plausibly accept.

---

## Bug flags

Each flag is an env var read at startup, passed through compose interpolation (`SHOP_BUG_X: ${SHOP_BUG_X:-}`), so base and head are the same images with different variables (DESIGN.md §4.1):

```
kazu run payments_db_down --base TAG=dev --head TAG=dev --head SHOP_BUG_NO_RECONNECT=1
```

Each is a mistake a reasonable developer could make in a reviewed PR, and must pass the test suite above. These are draft definitions, finalised as each flag is coded.

| Flag | Service | The change | Why ordinary tests miss it |
|---|---|---|---|
| `SHOP_BUG_RETRY_NEW_KEY` | checkout | The reconciler builds a fresh idempotency key when it re-sends a pending order; normal retries still reuse the key | **Disqualified as drafted:** the integration tests for a timed-out order and for a retry racing the reconciler catch it. Redesign or drop in step 2 |
| `SHOP_BUG_TIMEOUT_AS_FAILURE` | checkout | A timeout is treated as "definitely not charged": the order is marked `failed` instead of left `pending` | **Disqualified as drafted:** three integration tests catch it (timed-out order, processor outage, retry racing the reconciler), and a PR would have to rewrite all three against their own intent. Redesign or drop in step 2 |
| `SHOP_BUG_NO_DEADLINE_PROPAGATION` | checkout | Database queries use `context.Background()` instead of the request context | Results are identical; it only matters when requests are abandoned under a slow database |
| `SHOP_BUG_UNBOUNDED_RETRY_QUEUE` | checkout | Failed payment calls are also queued in memory for a background retry, with no bound | Correct results; memory only grows during a sustained outage |
| `SHOP_BUG_RETRY_NO_BACKOFF` | checkout | "Payments is flaky, retry harder": up to 10 attempts, no backoff | Retry tests mock payments and pass; the harm is load on a struggling dependency |
| `SHOP_BUG_SHARED_POOL` | checkout | Holds its database connection while calling payments, to update the order in the same transaction | Correct results; pool starvation needs concurrency and a slow dependency |
| `SHOP_BUG_POOL_LEAK` | payments | When the fraud call fails, returns 503 without releasing its database connection until a 5 s timeout | Correct results; the pool only drains under concurrent load |
| `SHOP_BUG_NO_RECONNECT` | payments | Never redials its database after its connections drop, so orders placed after a database outage never get paid | Tests never restart the database mid-test |
| `SHOP_BUG_RACE_P=<p>` | payments | With probability `p` per request, skips the advisory lock, leaving a bare check-then-insert. Uses the service's own unseeded RNG on purpose: nondeterminism Kazu does not control | **Likely disqualified as drafted:** the step-1 suite already sends concurrent duplicate requests (ten at once per key, in the integration and store tests), so it would catch the bare check-then-insert. Redesign before step 3; V9, S5 and S6 and the verdict spike depend on it. S6 stops using the race when it is redesigned in the Phase 5 shop-rows PR |
| `SHOP_BUG_NO_SHEDDING` | payments | The concurrency limit is removed "to stop rejecting customers"; requests queue instead | Correct results; queueing only hurts near capacity |
| `SHOP_BUG_ACK_BEFORE_WRITE` | worker | Acks the message, then writes ledger entries, with a fixed 50 ms gap | Needs a crash in that window |
| `SHOP_BUG_REQUEUE_FOREVER` | worker | Failed messages are requeued without a delivery limit, so nothing is dead-lettered | The dead-letter unit test is removed with the feature; harm needs a message that can never succeed |

Removed from earlier drafts because ordinary tests catch them: `NO_TIMEOUT` (linters flag a client without a timeout), `FAIL_OPEN` and `PANIC_ON_UNAVAILABLE` (unit tests of the error path), `NO_RECONCILE` (the reconciler unit test).

### Traps

Off by default. These exist for the mechanics rows: they test Kazu's own safety checks, not the shop.

| Trap | What it does | What Kazu must do |
|---|---|---|
| `SHOP_TRAP_PAYMENTS_BY_IP` | Checkout resolves `payments` through Docker's DNS server directly, so the hosts-file alias never applies. Compose only | Report every fault on `checkout -> payments` as **not exercised**, never `pass` |
| `SHOP_TRAP_SCHEMA_V2` | Adds a `currency` column to `orders`; the safety config has one check that reads it | When base runs without the flag, judge that check on head: `pass` when head passes it, labelled **incompatible with base** |
| `SHOP_TRAP_NO_OTEL` | Services export telemetry nowhere | Report every metric check as **no data**, never `pass` |

---

## Bug rows

Run with the shop's `kazu.yaml` and every scenario. Base has no flags; head has one. Outcomes are **recorded from real runs**, not predicted: for each row, whether it was caught and by which check. A catch counts only if the check that fired matches the bug's harm; a check that fires because head is *better* than base is recorded as spurious and not counted.

| # | Head flag | Harm a check should detect | Step |
|---|---|---|---|
| V0 | — | none: everything should pass | 1 |
| V1 | `RETRY_NEW_KEY` | a customer charged twice for one order | 2 |
| V2 | `TIMEOUT_AS_FAILURE` | a charge on a failed order | 2 |
| V3 | `NO_DEADLINE_PROPAGATION` | pool starvation and slow or failed requests when the database is slow | 3 |
| V4 | `UNBOUNDED_RETRY_QUEUE` | memory growth and extra load on payments during an outage | 4 |
| V5 | `RETRY_NO_BACKOFF` | load amplification on payments during an outage | 4 |
| V6 | `SHARED_POOL` | checkout requests slow or failing when payments is slow | 3 |
| V7 | `POOL_LEAK` | payments slow or failing when fraud fails | 4 |
| V8 | `NO_RECONNECT` | payments not recovering after a database outage | 4 |
| V9 | `RACE_P` | a customer charged twice under duplicate submits | 3 |
| V10 | `NO_SHEDDING` | payments latency and timeouts near capacity | 3 |
| V11 | `ACK_BEFORE_WRITE` | paid orders with missing ledger entries after a worker crash | 4 |
| V12 | `REQUEUE_FOREVER` | a message that can never succeed blocks or starves the queue | 4 |

Amplified parameters, chosen so a bug shows up within a ~90 s trial: the 50 ms ack gap (V11), the 5 s connection hold (V7), and the race probability used for gating (V9).

---

## Mechanics rows

Configs written for the test, one file per row (`safety/<row>.yaml`, run with `kazu run -f safety/<row>.yaml`), each targeting one of Kazu's own mechanics.

| # | Base | Head | Scenario | Expected | Tests | Step |
|---|---|---|---|---|---|---|
| S1 | trap `PAYMENTS_BY_IP` | trap `PAYMENTS_BY_IP` | latency on `checkout -> payments` | **not exercised**, never `pass` | The landed check: no false pass when a fault can't land | 1 |
| S2 | — | — | `down` on `payments -> postgres` only | `pass`; proxy counters show checkout's database traffic untouched | Per-edge routing: one caller's alias doesn't leak to another | 1 |
| S3 | — | — | an `after_requests` trigger on `checkout -> postgres` (TCP) | **config error** before any trial | Request-count triggers are rejected on TCP edges | 1 |
| S14 | — | `NO_RECONNECT` | `down` on `payments -> postgres` for 15 s | `REGRESSED`, caught by a `sql` check that passes on base (payments reconnects and keeps charging) and fails on head (orders placed after the outage never get paid), such as "the most recent orders all reached `paid`". Orders placed during the outage stay `pending` on both sides (payments answers 500), and on base they only reach `paid` once the reconciler re-sends them, so the check leaves them out; the shop PR pins the exact query and proves it | Base vs head: a check that passes on base and fails on head is a regression, so a Kazu that passes everything fails the gate | 1 |
| S4 | `RETRY_NEW_KEY` | `RETRY_NEW_KEY` | `payments_slow` | `pass` (violation in both) | Regression, not violation, gates | 3 |
| S5 | `RACE_P`, at the rate below | `RACE_P`, at the same rate | `double_click`, a fixed 14 pairs | fails: **fails intermittently on head** | A check that fails in any head trial fails, even when base flakes too | 3 |
| S6 | — | a head made worse on a measure by more than the tolerance; redesigned in the Phase 5 shop-rows PR | set with the redesign | `REGRESSED` once enough pairs are in | Statistical power of adaptive trials, on a relative check: a pass/fail check is never undecided, so the race no longer tests it | 3 |
| S7 | — | — | `baseline`, repeated 20 times | `pass` on every `no_regression` in at least the target share of runs; an underpowered `no_regression` counts as a miss, and the share is set with that in mind | False-positive rate of the per-run noise estimate | 3 |
| S8 | — | — | `baseline` with a 1% tolerance on user-facing p99 | a failing scenario whose result is **underpowered**, never `pass` and never `REGRESSED` | Kazu says when noise is too large to decide | 3 |
| S9 | — | trap `SCHEMA_V2` | `baseline` | `pass` for the check reading `currency`, labelled **incompatible with base**, because head passes it | A check that errors on base is judged on head | 3 |
| S10 | trap `NO_OTEL` | trap `NO_OTEL` | `payments_flaky` | metric checks **no data**, never `pass` | A missing signal is never a pass | 4 |
| S11 | — | `NO_RECONNECT` | `auto_scenarios`, with every check removed | `REGRESSED` on the `payments -> postgres` down and `postgres` crash scenarios | Defaults and auto scenarios give a verdict from a near-empty config | 4 |
| S12 | — | `TIMEOUT_AS_FAILURE` | `payments_slow`, **on K3s** | `REGRESSED` | Same verdict from the Kubernetes driver | 4 |
| S13 | — | `NO_RECONNECT` | `auto-crash-postgres`, **on K3s** | `REGRESSED` | Crash restarts the container in place, not a new pod | 4 |

---

## How Kazu's PRs use the shop

Every Kazu PR runs the shop as a customer would (DESIGN.md §8, "Testing Kazu"): the PR's own `kazu` binary and SDK images, in the GitHub Actions workflow `kazu init --ci github` writes for customers, sharded across about 10 jobs. Rows join the gate in the build step that delivers what they need.

1. **Shop test suite per bug flag:** every flag must pass the shop's own tests (ground rule 1).
2. **Shop bug proofs:** each flag also has a plain Go test showing the bug happens without Kazu (for example, with `NO_RECONNECT`, a database restarted mid-test leaves every later order unpaid), so a failing row says whether the shop or Kazu broke.
3. **Bug and mechanics rows:** a small Go asserter, not Kazu, compares each row's JSON result with `expectations.yaml`. Any mismatch blocks the merge, including a recorded miss that is suddenly caught (update the record deliberately) or a caught bug that is suddenly missed (a Kazu regression).

Statistical rows are made decisive for gating: V9 uses a race probability high enough that detection is near certain, and S7's 20 repeats run as 20 shards. S5 needs both sides mixed: the race's rate is set so that a trial fails about half the time, and the row runs a fixed 14 pairs, so each side is mixed in all but about 1 run in 8,200 and the row misses in about 1 run in 4,100. A per-trial rate anywhere from about 0.42 to 0.58 keeps the miss rate under 1 in 1,000 at 14 pairs; that band is the acceptance test for the redesigned flag, and the exact rate is set in the Phase 5 shop-rows PR, with the flag's redesign.

`expectations.yaml` records each row's outcome from real runs:

```yaml
- id: V2
  head: { SHOP_BUG_TIMEOUT_AS_FAILURE: "1" }
  recorded:                     # from the first real run; changes are deliberate
    caught_by: [failed_orders_have_no_charge]
```

Each row runs with a fixed `--seed`, so a failing row prints the `kazu replay` command like any other failure.

---

## Layout

```
examples/shop/
  SPEC.md                 # this file
  kazu.yaml               # step 1; the full config in step 2
  checks/shop.py          # step 2; mounted into the kazu-python SDK image
  safety/                 # one config per mechanics row: safety/<row>.yaml
  expectations.yaml       # recorded outcomes of every row
  go.mod                  # own module, so the example reads like a customer repo
  docker-compose.yml
  load/traffic.js         # the k6 template, edited
  k8s/rendered/           # raw manifests for K3s (step 4)
  cmd/<service>/          # each service's main
  services/<service>/     # each service's code, tests, Dockerfile and schema.sql:
                          #   checkout, payments, fakestripe; fraud (step 2); worker (step 4)
  internal/svc/           # env-var config helpers
  internal/db/            # the Postgres pool; dbtest/ makes a fresh database per test
  integration/            # tests across services: checkout, payments and fakestripe together
  proto/fraud.proto
```

A separate Go module keeps the services' dependencies out of Kazu's `go.mod`, and makes the example look like what a customer would point Kazu at.

---

## Delivery, by build step

| Step | Shop adds | Rows |
|---|---|---|
| 1 | `checkout` (with reconciler), `payments` (with shedding), `postgres`, `fakestripe`, schema, compose, the shop test suite; `load/traffic.js` with the step-1 `kazu.yaml`; `NO_RECONNECT`; `PAYMENTS_BY_IP` trap; `expectations.yaml` and its asserter, with the e2e gate | V0, S1–S3, S14 |
| 2 | the full `kazu.yaml` + `checks/shop.py`; `fraud` (gRPC); the per-flag test run; redesign or replace `RETRY_NEW_KEY` and `TIMEOUT_AS_FAILURE`, which the integration suite catches (V1 and V2 use them; mechanics rows S4 and S12 can keep them, since those rows test Kazu, not the bug) | V1, V2 |
| 3 | `NO_DEADLINE_PROPAGATION`, `SHARED_POOL`, `RACE_P`, `NO_SHEDDING`, `SCHEMA_V2` trap | V3, V6, V9, V10, S4–S9 |
| 4 | `worker`, `rabbitmq`, `otel-collector` and telemetry, `UNBOUNDED_RETRY_QUEUE`, `RETRY_NO_BACKOFF`, `POOL_LEAK`, `ACK_BEFORE_WRITE`, `REQUEUE_FOREVER`, `NO_OTEL` trap, `k8s/rendered/` | V4, V5, V7, V8, V11, V12, S10–S13 |

Bug rows run the shop's whole config, which uses only what Kazu implements: the schema accepts only what's built before the first release, so a scenario or check Kazu can't run yet is added when it can, and its rows are marked skipped in `expectations.yaml` until then.

Every config includes a liveness check (`select 'no paid orders' where not exists (select 1 from checkout.orders where status = 'paid')`): a zero-row `sql` check passes when traffic never reached the system, so without it a Kazu that miswires traffic passes every row.

## Behaviour decisions

Choices that matter to a bug, recorded as the code makes them.

- **Payments follows the caller's context while charging.** If checkout gives up, payments' call to fakestripe is cancelled, like any Go handler using the request context. Fakestripe still charges (a real processor doesn't notice the caller leaving), so the charge exists at the processor with no row yet; the retry with the same key gets the same processor charge back and records it.
- **The charge row is written after the processor call**, under the advisory lock, on a context detached from the caller: once money has moved it is recorded even if the caller has gone. The detached write still has a 5 s deadline, longer than the statement timeout, so a database that stops answering can't hold it, and the request slot behind it, until TCP gives up.
- **Checkout resolves an order on a detached context** for the same reason: a paid order is marked paid even if the client hung up.
- **After retries run out, an order whose outcome is unknown stays `pending`** and the reconciler retries it with the same key every 5 s; there is no terminal "unknown" state. Orders whose every attempt was refused or shed fail.

## Open questions

- Whether the worker processes messages concurrently (step 4).

Decided for the proxy, because the shop's outcome rules depend on it: `down` **refuses** new connections (ECONNREFUSED, which checkout treats as definitely not processed → `failed`) and **resets** live ones (an unknown outcome → `pending`). Accepting and then closing would turn a dead service into an unknown outcome. `latency` delays the **response** by default, so payments acts on time and checkout's 1 s timeout turns a long delay into silent response loss (`pending`, then the reconciler); `direction: request` delivers the request late, after checkout may have given up. `partition` holds traffic both ways and delivers it when the window ends, so same-key retries sent during the split arrive at payments together, a test of its dedup; it is a proxy fault, landing in Phase 4 with `reset` and `bandwidth`. `reset` with `direction: response` gives response loss with an error: payments has done the work, checkout gets ECONNRESET on that attempt, and if no attempt gets an answer the order stays `pending`.
