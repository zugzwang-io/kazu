# Kazu build plan

Phased plan toward DESIGN.md's build order (§8). **The plan tracks the product**: PRs that only change the dev setup — agent instructions, repo tooling and bot workflows, plan housekeeping (this note, the legend, regrouping finished records) — get no line; git history is their record. A PR an existing bullet describes is always tracked. **Each PR keeps its own line true**: a PR marks its own bullet `[x] #N` (adding it under the right phase if the plan has none) and edits no line carrying another open PR's number, so the plan on main is true the moment a PR merges and no PR rewrites another's status. PRs that add lines at the same spot can still collide; that's a keep-both rebase. Work in review shows in the session brief and `gh pr list`, not here. `/sync-plan` does the marking and catches drift; humans edit the phase structure. Status comes from real PR/merge state, never aspiration.

Legend: `[x]` merged · `[ ]` not started

Every bullet from Phase 3 on is **one PR**: small enough to review in one sitting, with its tests, stacked on the bullet above it unless noted. A bullet that turns out to need two PRs is split in the plan first.

## v1 scope

**v1 is Phases 3–6.** Done when a team with a docker-compose system and GitHub Actions (or any CI, via shards) can gate PRs on resilience regressions without help from us. The open-source launch happens at the end of Phase 5 as v0.x; v1.0 is tagged at the end of Phase 6.

| In v1 | Deferred, and where |
|---|---|
| Compose driver; sealed, fresh system per trial | Kubernetes (K3s) driver → Phase 7 (v1.1) |
| Faults: `latency`, `down`, `partition`, `reset`, `bandwidth`, `errors`, `crash`, `pause`, `cpu`, `memory`, `disk_full`; wall-clock and request-count triggers | Kernel-level partitions, in-code SDK fault points → not planned |
| Default checks: setup facts, crashes, exits, traffic exit, landed, no-data; regression defaults on user-facing edges; opt-in language log checks | Traces as evidence → Phase 10 |
| Checks: Python, TypeScript and Go SDK images with `@after`/`@eventually`; one-line `sql`, `http`, `recovers`, `no_regression`, `slo`, `metric` | Java/Kotlin, Ruby SDKs → community, after v1 |
| OTLP receiver, per-trial metric store, PromQL | — |
| Verdict: trial pairs, per-run noise, adaptive trials, underpowered, false-discovery control | History-informed starting trial count → Phase 8 |
| Static shards + `merge`; GitHub Action; PR comment; JUnit/Markdown/JSON; OTLP/S3/webhook sinks | Coordinator, dynamic workers, Kubernetes runner → Phase 8 (v1.2) |
| Run records, `replay`, `explain`, `diff`; `init` (+ CI templates for five CIs), `doctor`, `auto_scenarios` | — |
| GoReleaser: binaries, brew, Docker image, installer; npm + PyPI `kazu-cli`; SDK images on GHCR | Hosted lanes → Phase 10 |
| Terminal, PR comment and Markdown summary as the only UIs | Web UI, control plane, consumer contracts, AI → Phase 9 (paid v1) |

## Phase 0 — Spec, design and CI foundations

- [x] Shop spec and ground-truth matrix (#1, #3)
- [x] CI gate: lint and tests on every PR, stacked PRs included; all five checks required on main (#8, #10, #18, #23; rulesets 2026-10-14 and 2026-10-15)
- [x] DESIGN.md in the repo, and this plan: every DESIGN §8 step refined into single-PR bullets, v1 scope, frontend sketch (#19, #26, #27)
- [x] Config decisions: ADR-0002 and ADR-0004 accepted and folded into DESIGN.md (#31); the planner rejects config it can't run yet (ADR-0007) and traffic decides its own length, capped at 30 min (ADR-0006) (#37); scenario `duration:` removed (#38)
- [x] Phase 3 derisked by the 2026-10-16 foundations review: S14, networking spike, slice order, ADR-0003 accepted (#32); ADR-0005 accepted with the spike's findings, with follow-ups to ADR-0004/0006 (#39)
- [x] #51 DESIGN §6.7 Antithesis alignment checked against Antithesis's docs: claims corrected, unrecorded deviations recorded
- [ ] Pre-public pass: decide DESIGN.md's public scope (§7 pricing, §9 risks, §1 other Zugzwang project names — keep public or split to a private home); generalize "Varun" → "the maintainer" in the repo's agent instructions
- [ ] Before open-source launch: USPTO search for "Kazu" (classes 9 and 42); check a Zugzwang domain; publish the defensive package claims (DESIGN §1)

## Phase 1 — Shop, build step 1 (the system Kazu is built against) ✅

- [x] fakestripe (#4)
- [x] payments, with load shedding (#5)
- [x] checkout, schema per service, integration suite (#6)
- [x] compose: the sealed system end to end (#7)

The k6 template and the `PAYMENTS_BY_IP` trap were listed here but need Kazu's runtime; they are Phase 3 bullets now.

## Phase 2 — kazu.yaml config ✅

Merged 2026-10-16; ADR-0002 and ADR-0004 accepted. Held until this plan's frontend sketch had been worked backwards to the config (see "Frontend sketch", below): the screens need nothing `kazu.yaml` doesn't already carry, so [ADR-0002](docs/adr/0002-kazu-yaml-schema-shape.md) stands as proposed and the stack can be reviewed on its own merits. Reworked in review (2026-10-15): the schema drops `telemetry`, `auto_scenarios`, `defaults` and `gate` until they're built, keeps every other key at its intended shape, adds scenario `checks` and relative triggers ([ADR-0004](docs/adr/0004-relative-fault-triggers.md)), and `sql` checks pass on zero rows. The not-supported-yet list was dropped in #17 (YAGNI); a Phase 5 launch bullet trims the schema to what's built.

- [x] #13 config 1/5: JSON schema for kazu.yaml — **the one to agree on**; decisions recorded in ADR-0002 and ADR-0004
- [x] #14 config 2/5: Go types for kazu.yaml
- [x] #15 config 3/5: decode kazu.yaml into Config
- [x] #16 config 4/5: readable errors with positions (works around a jsonschema v6.0.3 propertyNames location bug)
- [x] #17 config 5/5: rules that relate one key to another (rejects row S3) and anchor rules

## Phase 3 — Walking skeleton: `kazu run` end to end (DESIGN §8 step 1)

Done when `kazu run` drives the shop's `checkout → payments → postgres` through one scenario, base and head, and rows V0, S1–S3 and S14 gate Kazu's own PRs. S14 expects REGRESSED, so the gate catches a Kazu that passes everything, not only one that fails everything.

Order (2026-10-16 foundations review, updated 2026-12-09): the networking spike first, then the thinnest slice that gates the rows: the proxy (forwarder, fault program, `latency`, the refusal rule, `down`, control service), the in-network helper, the image, the driver, the controller with the landed check, and the one-line `sql` check run by the host (checks 1/4). Verdict, cli, the shop config and the e2e gate stack directly on checks 1/4, in that order; checks 2/4–4/4 (the SDK and `@after`) and the gate's `@after` row follow, stacked on the gate. The shop fixes below are independent and go first, because they change how the shop behaves under the faults the slice injects; so are the `NO_RECONNECT` flag and the `PAYMENTS_BY_IP` trap, which the shop config needs.

Networking (derisk first):

- [x] spike → ADR-0005 (accepted 2026-10-16; branch `spike-network`, all checks pass on a GitHub runner and Colima): Kazu reaches the trial network through one in-network helper container (decided 2026-10-16). Prove it on a GitHub-hosted Linux runner first (CI is what matters; macOS second): the shop up with one Kazu-injected proxy and an `extra_hosts` alias on its caller, on a Kazu-allocated subnet with a static proxy IP, on a sealed (`internal`) network; the host drives the helper over one channel to read the proxy's counters and run a SQL query against `postgres`
- [x] #56 spike: clustered servers (Kafka, Redis Cluster, MongoDB) route every connection through per-node proxies once they advertise names; multi-node Cassandra hands out peer IPs and bypasses them ([docs/spikes/advertised-addresses](docs/spikes/advertised-addresses/))

Proxy (`kazu proxy`, one container per declared edge; tests run against an in-process echo server):

- [x] #41 proxy 1/6: TCP forwarder with live connection and byte counters; `kazu proxy` subcommand
- [x] #48 proxy bench: direct vs proxied throughput, round-trip and connect benchmarks; advisory base-vs-head CI job
- [x] #52 ADR-0008 (accepted 2026-11-26): network faults have a direction; `blackhole` becomes `partition`; `timeout` is dropped
- [x] #60 config: fault direction (latency, reset, bandwidth), blackhole renamed partition, timeout removed, same-kind overlap rejected
- [x] #63 design: ADR-0008 folded into DESIGN.md, PLAN.md and SPEC.md
- [x] #64 ADR-0012 (accepted 2026-11-27): Kazu builds its own proxy (Envoy, nginx and a Toxiproxy fork considered); every run measures the proxy's own forwarding overhead and accept lag, shows proxy forwarding p99 per scenario for base and head and stores both measures with the proxy counters, with no effect on any result; gating is deferred to a later ADR
- [ ] proxy 2/6: fault program — `after`/`for` on a clock the controller starts; the per-direction pipeline with only the stages Phase 3 builds, `down` then `latency`, in the fixed order (`partition`'s read and write gates come with `partition`); applied-fault counters with a direction label for the landed check; forwarding-overhead and accept-lag timing built into the forwarding path from here, with the hook through which a stage that delays a chunk on purpose reports when it meant to release it, so overhead is measured through the pipeline, tested with a test stage; its cost read from the bench job (ADR-0012)
- [ ] proxy 3/6: `latency` fault — in the fault's `direction` (default `response`), each chunk's delay uniform in `delay ± jitter`, clamped at 0, seeded per (run seed, edge, connection number, direction); reproducible in distribution only, because chunking depends on timing; error answers the proxy writes later pass through it; reports each chunk's planned release through proxy 2/6's hook
- [ ] proxy 4/6: refusal rule — a packet-filter rule in the proxy's network namespace, programmed from Go over netlink (no `nft` binary in the image), that answers new connections on given ports with a TCP RST, with a counter. Its test, in its own Linux test container with `NET_ADMIN`, proves the rule yields ECONNREFUSED and that its counter increments once per attempt, on Colima and on a GitHub-hosted runner; if any of that fails, the decision goes back to the maintainer, with no fallback to counting resets only (ADR-0008, amendment 7)
- [ ] proxy 5/6: `down` fault — while it is active, proxy 4/6's rule refuses new connections on the edge's ports (ECONNREFUSED, never accept-then-close), and its counter is the exact refusal count; the proxy resets live connections itself and counts them, so pooled connections don't ride through. Echo-server tests assert both errnos, because the shop maps refused to `failed` and reset to `pending`; asserts that `direction` is rejected and that `down` wins over every other fault
- [ ] proxy 6/6: `kazu.proxy.v1` Protobuf + gRPC control service (load program, start clock, end of traffic, read counters and the two overhead measures, ADR-0012); faults with no `for` stop at end of traffic and counters are snapshotted there; `buf` set up for the repo (the checks protocol reuses it later)
- [ ] helper: `kazu helper`, ADR-0005's in-network container — proxy control and the check host's `sql` from inside the trial network, in proto-JSON lines, its envelope in `kazu.helper.v1` in the same Protobuf schema; its tests run over in-process pipes, and the `docker compose exec -T` channel is proven by the driver or the controller; the controller and checks 1/4 depend on it
- [ ] image: Dockerfile for the `kazu` image (proxy and helper), and the image-ref resolution the driver uses: `ghcr.io/zugzwang-io/kazu:<its version>`, local builds tagged the same and never pulled when present, `KAZU_IMAGE` overriding it (development, the e2e gate); GHCR publishing is Phase 5

Driver (compose):

- [ ] driver 1/4: load the system with compose-go — services, healthchecks, one-shot jobs (`service_completed_successfully`); interpolation from `--base`/`--head` and the project's `.env` only, never the runner's environment, a `--base`/`--head` value winning over `.env` for the same variable (with a test); the minimum `docker compose` version, checked
- [ ] driver 2/4: project rewrite in memory, written out as one resolved compose file — a proxy service per declared edge, from the image ref the image bullet resolves, listening on every port the callee declares (image `EXPOSE`, compose `expose`, `ports` targets; a callee with none is a config error naming the edge), with `NET_ADMIN` on the proxy containers only; `extra_hosts` on the caller only; a project name per trial; the trial network, static proxy IPs, port removal, subnet retry and the helper as ADR-0005's Consequences list; custom networks, `ipv4_address` and `network_mode` rejected with a positioned error, as ADR-0007 rejects config; a test with an interpolated value containing `$`, written escaped as `$$`, so the compose CLI can't re-interpolate it from the runner's environment
- [ ] templates: `templates/k6/traffic.js` (DESIGN §4.3) and the shop's `load/traffic.js` edited from it
- [ ] driver 3/4: lifecycle through the `docker compose` CLI — up, ready (every healthcheck passing, every one-shot exited 0) within a fixed 5 min, past which it is a run error naming the side and service (exit 2 once cli lands); start traffic with `KAZU_SEED` and the scenario's `env`, wait for exit, stopping a trial still running after 30 min (*not exercised*, [ADR-0006](docs/adr/0006-traffic-decides-its-length.md)); traffic's exit code recorded, not judged until Phase 4's default checks; the logs of every Kazu container (proxies, helper) saved under `.kazu/runs/<timestamp>/` before delete (Phase 4's run record swaps the timestamp for the run id)
- [ ] driver 4/4: trial plan — scenarios × {base, head}; accepts `http` and `grpc` edges, whose bytes the Phase 3 proxy forwards; rejects, naming it, every config field the runtime doesn't implement yet ([ADR-0007](docs/adr/0007-the-planner-rejects-what-it-cant-run.md)): the faults `partition`, `reset`, `bandwidth`, `errors`, `crash`, `pause`, `cpu`, `memory` and `disk_full`; `after_requests`; `from`; faults on a `service:`; a scenario's `traffic:` override; `not_exercised: warn` on a scenario or a check; an edge's `tls` (leaves with the launch schema trim, unless something builds it first); `system: { manifests }`; `image` code checks (with their `command`, `volumes` and `environment`); the `http`, `recovers`, `no_regression`, `slo` and `metric` checks; `requires: requests`. A table test over every entry, the features that need request parsing (`errors`, `after_requests`, `requires: requests`) included; each later bullet deletes its own entry
- [ ] controller: pushes programs to proxies through the helper, starts their clocks at traffic start, calls end of traffic when traffic exits, collects counters; the landed check turns a fault that never applied into **not exercised** with its reason

Checks:

- [x] #53 ADR-0009 (accepted 2026-10-29; superseded by ADR-0011): a `sometimes` check; a check that never saw its signal is *not exercised*, never a pass
- [x] #57 ADR-0011 (accepted 2026-11-10): every check declares `requires:` (eligibility) apart from its decision; an ineligible check is *not exercised*; supersedes ADR-0009's `sometimes`
- [x] #62 design: ADR-0011 folded into DESIGN.md (§2, §4.4, §4.6, §4.8, §6.6, §6.7)
- [x] #65 config: `requires:` (sql, requests) and per-check `not_exercised` in the schema and Config
- [ ] checks 1/4: runtime only (its schema half merged in #65): `sql:` one-line check run by the host through `connections:` and the helper (no SDK): passes when the query returns no rows; reads only the first few rows, under a statement timeout; `requires: sql` conditions evaluated once per trial, after the checks finish. On the slice; until the proxy counts requests, the planner rejects `requires: requests`
- [ ] checks 2/4 (stacked on the e2e gate): `kazu.sdk.v1` Protobuf — newline-delimited proto-JSON over stdio in a `oneof` envelope; `initialize` (with the mount targets the check files are under), `list`, `check`, `result` (pass, fail or error) and the `sql` callback, whose rows carry each column's Postgres type, wide values (bigint, numeric) as strings, capped at a named constant of 1,000 rows: past it the call fails loudly ("aggregate in SQL") and the check reports check error, never a silent truncation; a `buf lint` rule or a test keeps `google.protobuf.Any` out of the schema
- [ ] checks 3/4: Python `kazu_sdk` (`after`, `run.sql`, `run.sql_value`) and the `kazu-python` image; check files found by extension under the mount targets `initialize` sends; values converted to native types (bigint → `int`, numeric → `Decimal`, timestamps → `datetime`, NULL → `None`), so `run.sql_value("select count(*) …") == 0` works, with tests pinning the mapping, a `count(*)` case and a bigint above 2^53 included
- [ ] checks 4/4: check host — runs the checks container per trial over stdio, answers `sql` through the same connection path; SDK check errors feed the verdict's incompatible-with-base rule; the planner stops rejecting `image` checks
- [ ] e2e gate: row V0 gains one `@after` check; the gate builds `kazu-python`

Verdict and CLI:

- [x] #66 ADR-0013 (accepted 2026-11-27): a check passes only if head is verifiably no worse than base (head passed every trial, base failed every trial, or a relative comparison within tolerance); a scenario passes only if it ran and every check passed; an unknown is resolved against head; applies from the one-pair verdict; underpowered fails by default, with a scenario `underpowered: warn` override; `flaky` and `gate.flaky` are removed; a scenario `blocking: false` waiver; amends ADR-0011's verdict rules and roll-up
- [x] #69 design: ADR-0012 and ADR-0013 folded into DESIGN.md, PLAN.md and SPEC.md; ADR-0011 carries the amendment note
- [x] #70 design: Phase 3 readiness decisions folded into DESIGN.md, SPEC.md and ADR-0008
- [ ] verdict (stacked on checks 1/4): per scenario, a check that passes on base and fails on head is REGRESSED, a violation on both is a pass; under ADR-0013's rule a check eligible on head only passes if head passed it and is *new check failing* otherwise, a check error is unverifiable for its side, and a check that errors on base is **incompatible with base** and judged on head: it passes, so labelled, if head passed it, and fails otherwise (ADR-0013), and a pair Kazu failed to run is *trial incomplete*; terminal output (§4.8 layout, with pass, REGRESSED, not exercised, new check failing, check error, incompatible with base and trial incomplete only; proxy forwarding p99 for base and head on every scenario line, with the `▲` marker, changing no result); `--json path` writes a provisional minimal result, declared unstable until Phase 4's run record, with ADR-0013's result names fixed as strings: per-edge proxy counters, the two overhead measures and a defined result for a config error (S2 and S3 assert on them)
- [ ] cli: `kazu run [scenario] [--suite] [-f path] --base --head [--seed] [--json path]` wired through config → plan → driver → controller → checks → verdict; `-f` selects the config (default `./kazu.yaml`) and relative paths in it resolve against its own directory, with a test that runs from a different working directory; `--seed` defaults to a random seed, printed; exits 0 when the run passes, 1 when a blocking scenario failed, 2 on a config, planner or run error; one shop trial end to end

Shop and the e2e gate:

- [x] #33 shop: post-charge writes get a deadline (payments' charge row, checkout's order resolve): a detached context keeps no deadline, so a database that stops answering hangs them, fills payments' in-flight limit and turns into mass `failed` orders
- [x] #34 shop: a test for a connection reset mid-request (→ `pending`); it found net/http silently resending a reset request, which could mark a charged order `failed` (fixed)
- [x] #35 shop: integration tests open one pool per service with production settings and `search_path`, not one shared pool
- [x] #36 shop: hygiene — `attemptResult`'s zero value is not `paid`; `svc.EnvInt` rejects values below 1; attempt errors are logged; shared `/healthz` and DB setup in `internal/svc`
- [ ] shop: `SHOP_BUG_NO_RECONNECT` — payments never redials its database after its connections drop; a test showing the shop's suite still passes with the flag on, and the bug proof (a database restarted mid-test leaves later orders unpaid)
- [ ] shop: `SHOP_TRAP_PAYMENTS_BY_IP` — with the trap on, checkout resolves `payments` by querying Docker's DNS server (127.0.0.11) directly, so the hosts-file alias never applies and it gets payments' real address on whatever subnet the trial has (a static IP would need a pinned subnet, which collides across parallel trials); compose only; the plain Go test runs against a fake DNS server, with a hosts entry pointing elsewhere, and asserts the DNS answer wins
- [ ] shop: step-1 `kazu.yaml`, with the quickstart's `payments_db_down` scenario (the same fault as S14), whose zero-row checks carry a `requires:` that some order got paid ([ADR-0011](docs/adr/0011-checks-declare-what-makes-them-eligible.md)), with SPEC's liveness-check paragraph to match; `safety/<row>.yaml` for S1–S3 and S14 (S14's `sql` check pinned and proven: it passes on base and fails on head); `expectations.yaml` with V0, S1–S3 and S14
- [ ] e2e gate: workflow that builds the binary and the `kazu` image (through `KAZU_IMAGE`) and runs the shop as a customer would; a Go asserter (not Kazu) compares each row's JSON to `expectations.yaml` and requires nonzero user-facing edge counters on V0 and S2. Making rows V0, S1–S3 and S14 required checks is a branch-ruleset change the maintainer makes himself

## Phase 4 — Trustworthy (DESIGN §8 step 2)

Done when a verdict can be reproduced from its record (`kazu replay`) and the default setup and correctness checks come from container events.

- [ ] seeds: the `(seed, edge, request number)` PRNG helper for per-request draws, which every probabilistic fault uses; `latency` keeps its per-connection seeding
- [ ] proxy: HTTP mode — request/response framing, per-request latency histogram, status classes, request counter per edge, which deletes the planner's `requires: requests` rejection; its own timing points for the two overhead measures, and how a request's wait for a pooled upstream connection is counted (ADR-0012)
- [ ] proxy: `after_requests` triggers on `http` edges, with the runtime guard that mirrors config 5/5
- [ ] proxy: `errors` (rate, code) fault on HTTP edges
- [ ] proxy: gRPC mode — HTTP/2 framing, `grpc-status` trailers, `errors` with gRPC codes; its own timing points for the two overhead measures (ADR-0012)
- [ ] proxy: `partition`, `reset`, `bandwidth` — the partition holds both ways and delivers on heal; `reset` draws per request on `http`/`grpc` edges (needs the HTTP mode's request counter) and per connection on `tcp` edges
- [ ] events: Docker event and exit watcher → default checks: ready, no unexpected crash (signal), no unexpected exit (non-zero, OOM, crash loop), traffic exited 0; one-shot jobs exempt
- [ ] process faults: `crash` (kill in place, restarted after `for`) and `pause`, recorded as Kazu's own so the crash default excludes them
- [ ] checks: `@eventually(within=…)` in the SDK and the host's retry loop
- [ ] checks: `http:` one-line check and the `http` SDK callback
- [ ] plan: resolve fault anchors (`from`, joins) into times (ADR-0004)
- [ ] faults on a service: network faults on every declared inbound edge of the service
- [ ] scenarios: a scenario's `traffic:` override, merged over the default traffic
- [ ] run record: JSON schema with no product name in it; `.kazu/runs/<id>` with `r_xxxx` ids; plan with every image pinned by digest (traffic, checks, each system service on base and head) and the resolved base and head variables + per-trial results + proxy counters and the two overhead measures in full (count, p50, p99, max; per edge, per trial, base and head) + where each trial's Kazu container logs are; `--json` writes the record; one-line checks get stable ids (see "Frontend sketch")
- [ ] `kazu replay <run-id> [--trial N]`
- [ ] shop: `fraud` gRPC service, payments calls it for orders ≥ 1,000 cents (business rule 6), integration tests
- [ ] shop: full `kazu.yaml` and `checks/shop.py`; scenarios Kazu can't run yet marked skipped in `expectations.yaml`
- [ ] shop: CI runs the test suite once per bug flag (ground rule 1 enforced mechanically)
- [ ] shop: redesign or replace `RETRY_NEW_KEY` (disqualified as drafted); row V1 recorded
- [ ] shop: redesign or replace `TIMEOUT_AS_FAILURE` (disqualified as drafted); row V2 recorded

## Phase 5 — Gate, then open-source launch (DESIGN §8 step 3)

Done when the shop's rows gate Kazu's PRs through the same GitHub Action a customer uses, and v0.x is public.

- [ ] spike → ADR: the statistical method, validated on the shop's race flag and repeated baselines — test, minimum pairs, budget, default tolerances as policy (DESIGN §8 spike, §10). Underpowered fails by default (ADR-0013), so the budget and the minimum number of pairs set how often a PR is blocked: the spike reports the underpowered rate on unchanged baselines per measure, with the stopping rule and the two-way pull of the trial count as inputs
  Input from the 2026-10-16 noise spike (branch `spike-noise`; 3 conditions × 20 runs, consecutive base/head pairs on one GitHub runner, no order bias): whole-run p99 with no fault differed by >20% in 1 of 10 identical pairs while p95 stayed within 0.7%, and the recovery window was the noisiest (p90 pair difference 109–507%); latency during a fault is stable (≤0.2%, set by timeouts); unpaid-order rate differed by ~1 pp overall and up to 4 pp during a fault; HTTP error rate stayed 0 throughout a payments outage, because checkout answers 202 pending. Starting points: p95 as the default latency measure, at least 3 pairs with the median of per-pair ratios, comparisons per fault window, an error tolerance wider than 0.5 pp and measured on failed outcomes rather than HTTP status
- [ ] verdict: trial pairs — same seed, base and head back to back; fixed `gate.trials: N` (adds `gate` to the schema); pair results in the record
- [ ] verdict: paired comparison with the per-run noise estimate; **underpowered** when the budget can't resolve the tolerance, which fails by default; it covers relative measures and eligible-trial counts, while a pass/fail check follows the three proofs and is never underpowered (ADR-0013)
- [ ] verdict: adaptive trials (`trials: auto`) — stop early when decided, add pairs while undecided, up to the budget; a pass/fail check is never undecided, so trials stop at the minimum unless a relative measure or an eligibility count is still undecided, and pairs stop being added for a check once the minimum shows *no baseline* or *new check failing* (ADR-0013)
- [ ] checks: `no_regression`, `slo`, `recovers` one-line checks over proxy measures (`p50/p90/p95/p99/error_rate`)
- [ ] defaults: regression defaults (`latency_within`, `error_rate_within`, `recovers_within`) on user-facing edges; `defaults.off` (adds `defaults` to the schema); a recovery window cut short by the end of traffic is *not exercised*, never a pass (ADR-0006)
- [ ] verdict: `gate.fail_on`, `gate.not_exercised`, `gate.no_data`, `gate.underpowered` (default `fail`) honoured end to end, with the scenario `underpowered: warn | fail` switch and the scenario and check `not_exercised: warn` keys (deleting the planner's rejection of them), *no baseline*, *fails on head* and *fails intermittently on head*, and the roll-up (a scenario fails on any result at `fail` severity); `scenarios.<name>.blocking` and the run outcome it sets, marked in every output; these keys join the schema here (ADR-0013)
- [ ] verdict: false-discovery control across many scenarios and checks
- [ ] output: `--junit` and `--markdown` sinks from the record
- [ ] shards: `--shard i/N` (deterministic partition of trial pairs) and `kazu merge <results…>`
- [ ] GitHub Action: `action.yml` in the repo — install a pinned binary, run, upload the record
- [ ] GitHub Action: PR comment (§4.8 condensed) and status check
- [ ] release: GoReleaser — binaries, Homebrew tap, Docker image, `curl | sh` installer; SDK images to GHCR on tag
- [ ] e2e gate switches to the Action, sharded across ~10 jobs, same ~10-minute budget as a customer's gate
- [ ] shop: `NO_DEADLINE_PROPAGATION` and `SHARED_POOL` flags with bug proofs; rows V3, V6
- [ ] shop: `RACE_P` and `NO_SHEDDING` flags with bug proofs; rows V9, V10
- [ ] shop: rows S4–S6 (regression not violation; fails intermittently on head, at a fixed 14 pairs with the redesigned race flag's rate set here; statistical power, with S6 redesigned here on a relative check) in `safety/`
- [ ] shop: `SCHEMA_V2` trap; rows S7 (20 repeats as 20 shards; an underpowered `no_regression` counts as a miss), S8 (fails as underpowered), S9 (passes on head, labelled incompatible with base)
- [ ] docs: GitHub Pages at `zugzwang-io.github.io/kazu` — install, quickstart on the shop, reference, schema served at its `$id`
- [ ] launch: README rewrite, the Phase 0 pre-public pass, package claims (`kazu-cli` on npm and PyPI, placeholders on crates.io), trademark check, v0.x tag
- [ ] launch: the schema holds only what Kazu implements; anything still unbuilt, edge `tls` included, leaves `kazu.schema.json` before the v0.x tag (ADR-0002, decision 12)

## Phase 6 — Easy and everywhere (DESIGN §8 step 4) → v1.0

Done when Priya's Day 0 and Day 1 (DESIGN §3) work as written: `init`, `doctor`, a verdict from defaults alone, metric checks over her existing telemetry, three SDK languages.

- [ ] telemetry 1/4: OTLP receiver (gRPC and HTTP) as a service in the trial network; `OTEL_EXPORTER_OTLP_ENDPOINT` set on every service, or `telemetry.collector` aliased to it (adds `telemetry` to the schema)
- [ ] telemetry 2/4: OTLP → Prometheus naming and a per-trial in-memory TSDB; proxy counters and the two overhead measures written to the same store (ADR for the name mapping, DESIGN §10)
- [ ] telemetry 3/4: PromQL engine; `metric:` check with `max`/`min`/`within`; **no data** result and `no_data: warn`
- [ ] telemetry 4/4: `run.metrics()` SDK callback
- [ ] defaults: opt-in language log checks (`defaults.languages`: go, java, rust)
- [ ] faults: `cpu`, `memory`, `disk_full`
- [ ] scenarios: `auto_scenarios` (crash each service, take each edge down) and `auto` in suites (adds `auto_scenarios` to the schema)
- [ ] `kazu init`: drafts `kazu.yaml` from the compose file (candidate edges from env values, the collector it finds) and writes the k6 template
- [ ] `kazu init --ci github`: writes the customer workflow (the e2e gate's workflow becomes its output)
- [ ] `kazu init --ci` templates for GitLab, CircleCI, Buildkite, Jenkins
- [ ] `kazu doctor`: per edge which faults apply (TLS edges flagged), undeclared callers, unsealed services, services that sent telemetry, whether user-facing edges exist
- [ ] SDK: TypeScript `kazu-sdk` on npm and the `kazu-node` image, generated from the same Protobuf schema
- [ ] SDK: Go `sdk/go` and the `kazu-go` image
- [ ] sinks: `--otlp`, `--s3`, `--webhook`
- [ ] distribution: `kazu-cli` on npm (per-platform optional dependencies) and PyPI (per-platform wheels)
- [ ] `kazu explain <run-id>` and `kazu diff <run-a> <run-b>` over local records
- [ ] shop: `worker` and `rabbitmq` — ledger entries, dead-letter queue, `parked` (business rule 5), unit and integration tests
- [ ] shop: `otel-collector` and the SPEC telemetry table; `NO_OTEL` trap; row S10
- [ ] shop: `UNBOUNDED_RETRY_QUEUE` and `RETRY_NO_BACKOFF` flags with bug proofs; rows V4, V5
- [ ] shop: `POOL_LEAK` flag with its bug proof; rows V7, V8 (`NO_RECONNECT`, built in Phase 3), S11
- [ ] shop: `ACK_BEFORE_WRITE` and `REQUEUE_FOREVER` flags with bug proofs; rows V11, V12
- [ ] v1.0 tag; DESIGN §3 journey re-walked on the shop and a second system

## Phase 7 — Kubernetes target (v1.1)

K3s moves out of DESIGN §8 step 4 so v1.0 ships compose-only ([ADR-0003](docs/adr/0003-v1-is-compose-only.md)). The driver interface from Phase 3 is the seam; nothing above it changes.

- [ ] spike → ADR: K3s in Docker on GitHub-hosted runners — boot time, memory, privileges; decides whether K3s rows gate PRs or need a self-hosted runner
- [ ] driver: K3s cluster per runner, namespace per trial, rendered manifests, readiness probes as ready, Jobs as one-shots
- [ ] driver: `hostAliases` per caller (short and cluster forms), proxies as pods
- [ ] faults: `crash` in place via the kubelet, `pause`, resource faults on pods
- [ ] shop: `k8s/rendered/`; rows S12, S13

## Phase 8 — Smart parallelism (v1.2; DESIGN §8 step 5)

- [x] #54 ADR-0010 (accepted 2026-11-10): every scenario runs on every run; content addressing pins inputs for replay and never skips a scenario
- [x] #61 design: ADR-0010 folded into DESIGN.md and PLAN.md
- [ ] coordinator protocol: Connect — lease a trial pair, expiry, report results; its package name is decided here (DESIGN §1)
- [ ] `kazu coordinator`: self-hosted, single process, state in SQLite
- [ ] `kazu worker --coordinator <addr>`
- [ ] verdict: history-informed starting trial count from stored records (never the verdict)
- [ ] driver: base image cache across trials on one runner
- [ ] Kubernetes runner: Helm chart and Job template for workers

## Phase 9 — Control plane: paid v1 (DESIGN §8 step 6)

The control plane lives in a private repo (`zugzwang-io/kazu-cloud`, DESIGN §11) that imports this one's shared packages. Public-repo PRs first; the private work is listed at coarser grain and refined there.

Public repo:

- [ ] ADR + PR: shared packages (run record, leasing) move from `internal/` to importable paths
- [ ] `kazu.cloud.v1` Connect API schema: policies and contracts before a run, records after
- [ ] `kazu run --cloud`: token auth, record upload, policy fetch; falls back to local gating when the control plane is unreachable

Private repo:

- [ ] control plane skeleton: Postgres (pgx, sqlc, goose), River jobs, Connect handlers, orgs/repos/runs
- [ ] org-wide GitHub App: install flow, checks and comments, cross-repo triggers
- [ ] web UI: run explorer (templ + htmx) — the "Run" screen in the frontend sketch
- [ ] web UI: repo overview — scenario × commit history, ownership routing
- [ ] consumer resilience contracts: consumer registry, provider PRs run consumers' invariants, the "Contracts" screen
- [ ] billing: Stripe, Pro tier, metering for AI calls
- [ ] AI: incident → scenario draft
- [ ] AI: PR coverage review and suggested invariants

## Phase 10 — Later (DESIGN §8 step 7, unrefined)

Traces as evidence (same receiver, span-structure checks); org registry of standard suites; policy-as-code; coverage map; hosted lanes (Firecracker spike first); SSO/SCIM, RBAC, audit export, self-hosted control plane. Refine when Phase 9 is underway.

## Post-v1 backlog (faults and features from comparable tools)

Ideas gathered from Toxiproxy, netem/Pumba, Envoy/Istio/gRPC fault injection, Chaos Mesh, Litmus, Gremlin, Steadybit, AWS FIS, Antithesis, Jepsen and FoundationDB (survey of 2026-10-28). Unordered within a group; nothing here is scheduled. An item moves into a phase as its own bullet when it is picked up.

- [x] #49 survey of comparable tools recorded as this backlog

**Network faults (proxy)**
- `limit_data`: cut the connection after N bytes — truncated responses accepted as complete.
- `slicer`: split writes into small chunks — framing and partial-read bugs.
- Heavy-tail latency distributions (normal, pareto) and correlated delay — p99 behaviour uniform jitter hides.
- `slow_close`: delay the close after EOF.
- Per-connection probability for `latency` and `partition`, seeded.
- Per-scenario override of the order faults compose in when they overlap on one edge.
- Connect-time faults (SYN drop, connect latency) via a DROP rule in the proxy's own network namespace — missing connect timeouts.
- Edge connection cap: limit concurrent upstream connections — pool sizing and acquire-timeout bugs.

**HTTP/gRPC faults (proxy)**
- Request matching by path, method and header for every HTTP fault — partial outages, faults kept off health probes.
- Per-request delay with a rate (`latency` on a sampled fraction of requests).
- Response body and header mutation (replace, JSON patch) — parse panics, silently wrong stored values.
- Abort extras: custom body and headers (e.g. `Retry-After`).
- Request duplication and delayed redelivery — idempotency and dedup.

**Process and resource faults**
- Graceful stop: SIGTERM, grace period, SIGKILL, then restart — drain and shutdown bugs.
- File-descriptor and PID limits for a window, with a leak check head vs base (FDs, threads).
- User-defined fault: an attack and a revert command run with `docker exec` at planned times.
- CPU throttling by cgroup quota (alongside or instead of a stress load).
- Clock skew per container (needs a privileged helper; no arm64 support upstream today).

**Checks and verdict**
- Peak memory and log volume as default checks, head vs base.
- "Fixed by head" and "fails on base too" lines in the verdict.
- A fault-window timeline (error rate and latency with faults overlaid) in reports.
- `kazu doctor` risk warnings: no healthcheck, no memory limit, `depends_on` without `service_healthy`.

**Considered and rejected**
- Packet loss, corruption, reordering, duplication at packet level: TCP hides them from a userspace proxy; chunk-dropping corrupts streams no real network would.
- DNS faults: edges route by hosts-file alias and a sealed system has no external names; would need a Kazu DNS server.
- Envoy `max_active_faults` and header-triggered faults: base and head could see different faults.
- Stop/halt conditions: a sealed trial has no blast radius, and halting early biases the paired comparison.
- Resilience scores (Litmus, Gremlin): a weighted score hides which check failed.
- JVM/runtime-specific faults: language-specific, like in-code fault points.

---

## Frontend sketch (the design-backwards exercise)

Five screens on one canvas: [Kazu platform screens](https://claude.ai/artifact/2Xt7QZ2ybq8PJyRUKJfwdf) (private to the maintainer's account until shared).

| Screen | Tier | Phase |
|---|---|---|
| Terminal: `kazu run` and `kazu doctor` output | free, CLI | 3–6 |
| PR comment with status check | free, GitHub Action | 5 |
| Run explorer: one run, scenarios, trial pairs, fault timeline, noise, reproduce | paid web UI | 9 |
| Repo overview: scenario × commit history, coverage | paid web UI | 9 |
| Contracts: provider → consumers, whose invariants run on whose PRs | paid web UI | 9 |

What working backwards from the screens changed or confirmed:

- **The run record is the contract every surface renders.** Terminal, Markdown, PR comment, `explain` and the web UI are projections of one JSON record, so the record (Phase 4) is designed first and the renderers are thin. Nothing a screen shows is computed outside the record.
- **`kazu.yaml` needs nothing new.** Every screen's fields come from the config as ADR-0002 shapes it plus run-time facts (image digests, counters, trial results). The config stack can be reviewed as is.
- **One-line checks need stable identities.** History and contract views key on `(scenario, check)` across commits; naming an unnamed check by its position breaks when the list is reordered. Decide in the run-record PR: a content-derived id, with `name:` recommended in the templates.
- **"Changed since base" is derivable.** The PR comment names the services whose images differ between base and head; the run record pins every service's image on base and head by digest, so no extra config.
- **No free web UI in v1.** The screens confirm the terminal plus PR comment carry everything a developer needs; an HTML report is not added (YAGNI, DESIGN §11).

---

## Open decisions

- **A user's compose restart policy vs `crash`**: `restart: always` restarts the container before its `for` ends, so the fault barely happens. Claude's proposal: Kazu sets the target's restart policy to `no` for the trial and `kazu doctor` lists services that have one. Decide before Phase 4's process-faults PR.
- **`cpu` fault: a load or a quota?** The schema has `load` today. Claude's proposal: a cgroup quota (`docker update --cpus`), as Antithesis throttles CPU time: nothing needed in the user's image, and less runner noise than a stress load. Changes the `cpu` (and possibly `memory`) fields. Decide before Phase 6's resource-faults PR.
- **How trials are configured** (a per-scenario trial budget, e.g. `max_trials`): deferred to Phase 5, decided with the verdict-method spike. Run-wide `gate.trials` stays as designed.
- **Spikes before committing** (DESIGN §8): the verdict method before Phase 5's stats work; K3s on GitHub-hosted runners before Phase 7.

Resolved since the old plan: CI on stacked PRs (#18); the schema decisions (ADR-0002's 14, plus ADR-0004's relative triggers, pending acceptance with #13); the platform design exercise (this plan and the frontend sketch), which found no reason to change the config contract; K3s out of v1.0 ([ADR-0003](docs/adr/0003-v1-is-compose-only.md), agreed 2026-10-14); row S1's head is the same as its base, the trap alone, since every scenario runs whether or not base and head differ ([ADR-0010](docs/adr/0010-every-scenario-runs-on-every-run.md)); the latency fault's direction (`response` by default, or `request`; [ADR-0008](docs/adr/0008-network-faults-have-a-direction.md)).
