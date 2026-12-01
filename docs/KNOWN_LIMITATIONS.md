# ClaimOps — Known Limitations Register

Last reconciled: 2026-12-01 (KL-19 added against `feat/lifecycle-e2e@2374666`, PR #203, resolved by `e8bc871` on `fix/kl-19-launcher-wiring`, KL-20 added at `fd4e268`, KL-21/KL-22 added 2026-12-01 against `296a374` and KL-21 resolved the same day; KL-01–KL-18 unchanged from the 2026-10-17 reconciliation against `main@0f33724`)

## Scope

A register of limitations that are **known, evidenced, and
release-relevant**: things that stop ClaimOps from being qualified,
deployable, or trustworthy to a standard a reader would otherwise assume
it meets.

This is not a security checklist, not a risk register, and not a wish
list. Every row is independently verifiable; a row whose evidence cannot
be produced does not belong here.

Excluded by design:

- Ordinary engineering debt with no release consequence.
- Findings already closed in `docs/specs/09_DECISION_LOG.md`.
- Work in flight, which lives in `docs/specs/06_PROGRESS.md`.
- Anything unevidenced. A suspected limitation belongs in the issue
  tracker until it can be measured; guessing here would defeat the file.

Tracker-mapping note (2026-10-17): `APA-*` identifiers in the Evidence
columns are Linear issue ids from the project's prior tracker. GitHub
issue #163 carries the current release roadmap and the partial mapping;
where a Linear id has no GitHub counterpart the row says so rather than
guessing. New rows added after this date cite GitHub issue numbers
directly.

## How to read this file

| Column | Meaning |
|---|---|
| Limitation | What is true, stated so it can be disproved |
| Impact | What cannot be concluded or shipped because of it |
| Owner / dependency | Who or what has to change before it clears |
| State | This repo's ability to *prove* a claim — not the quality of the thing |
| Evidence | Minimum artefact a reviewer needs: repo path, SHA, or Linear id |

`State` values:

| Value | Meaning |
|---|---|
| `Blocked` | Cannot be qualified from this repo at all; an external party holds the unlock |
| `Pending` | Qualifiable here, but the qualification has not been run or did not complete |
| `Operational` | Not a correctness defect; a standing operational constraint on throughput or capacity |
| `Accepted` | A real cost, consciously accepted and recorded, with a stated reason |
| `Measured` | Behaviour is known and asserted by a test, not tolerated silently |
| `Resolved` | Was a real, evidenced defect and has since been fixed in this repo. The row is kept so the measurement and its baseline remain checkable — the historical claim describes the cited baseline, **not** current `main` |

## Conflict resolution

`AGENTS.md` governs this file. Hierarchy on conflict: GitHub issue →
ADRs/contracts → `docs/specs/` → tests/fixtures → judgment. If sources
conflict, STOP and report; never silently choose. Where this register
records a conflict it names the conflict (KL-13) rather than resolving it
by fiat.

---

## Register

| ID | Limitation | Impact | Owner / dependency | State | Evidence |
|---|---|---|---|---|---|
| KL-01 | GCW emulator v0.5.0 short-circuits any successful HTTP step carrying a `retry:` block; execution ends `SUCCEEDED`/null instead of continuing. Bisected upstream of ClaimOps: the same step without `retry:` continues. The frozen `workflows/claim-investigation.yaml` carries `retry:` on the investigate POST and on the decision/expire POSTs, so the `check` switch never runs. | The `ESCALATED` branch, HITL callback creation, HITL callback resume, and every switch-dependent failure-matrix case are unqualifiable locally. APA-37 workflow conformance cannot be proven. | Upstream `lemonberrylabs/gcw-emulator`. An upstream patch exists (`4b64b32`, held locally) but needs an account with push access, an upstream PR, and a published image. | `Blocked` | Linear APA-37; Linear APA-46 (resumption checklist); PR #102 conformance gate; `workflows/claim-investigation.yaml:20,70,90,132,152`; `infra/gcw/README.md:19` (v0.5.0) |
| KL-02 | GCW execution adoption (`StartExecution` create-or-return on a create-409) is unreachable against the emulator: v0.5.0 ignores `executionId` and never returns 409. | The 409 → create-or-return half of the launch/idempotency contract is covered by unit tests with a stub server only. APA-40 crash-window adoption cannot be qualified locally. | Real Cloud Workflows credentials, or a provider whose 409 semantics match the contract. | `Blocked` | Linear APA-40; `apps/api/internal/workflow/gcw_provider.go:117-129,182-183`; `apps/api/internal/workflow/provider_test.go:207-242`; `apps/api/internal/workflow/apa41_resource_name_test.go:184-201` |
| KL-03 | The worker parser image (LiteParse) build, redeploy, and one real production-like parse cannot be verified from this repo. The GitHub integration workflow does not build or deploy the worker image, so the build context moved to the repo root without any in-repo caller exercising it. | APA-48 is code-complete but not deployment-verified. Until the external pipeline rebuilds from the new context, redeploys, and parses one real document, the production parse outage is not closed. | External deployment pipeline: `docker build -f apps/api/Dockerfile.worker .` from the repo root, then redeploy and parse. | `Blocked` | Linear APA-48; `d47a73c` / PR #115 → `main@104d46c`; `tools/parsers/liteparse/container_smoke.sh` |
| KL-04 | Live cognitive qualification throughput is sensitive to Groq quota. A capacity probe at the start of a run does not predict the run: the APA-55 matrix saw three consecutive HTTP 200 responses at +0s/+25s/+50s, then 45 planned calls exceeded the remaining quota and four of five scenarios recorded zero measurements. | Qualification runs can go `INCOMPLETE` for capacity reasons. This affects throughput, not correctness — no boundary was ever shown to fail under throttling. | Groq quota / credential tier. | `Operational` | Linear APA-64; Linear APA-63 ("earlier 429s were sustained-quota exhaustion, not request incompatibility"); `infra/postgres/qualify.sh` `QUAL_LLM_SCENARIOS` gate |
| KL-05 | The APA-56 causal trajectory (`policy_number` → `kind:"field"` → validator accepts → grounding executes) has not been observed on a live model. The S1 envelope seeds no `MissingEvidence`, so the additive grounding check is vacuous there and cannot witness the fix. | Release evidence gap. APA-56 is a prompt-only correction whose causal claim is unproven; `d778ddc` shipped it with no real-LLM run by design. | APA-56 causal qualification — a live run against an envelope that actually carries `MissingEvidence`. | `Pending` | Linear APA-56; `d778ddc` / PR #122; `apps/api/internal/investigate/orchestrate/apa52_s1_pg_live_test.go:402-440` (`s1Envelope` sets no `MissingEvidence`); `apps/api/internal/investigate/orchestrate/grounding.go:144` |
| KL-06 | Go `encoding/json` v1 does not reject duplicate object keys; it is last-wins. A payload carrying `"action":"call_tool","action":"submit_report"` decodes to the second value. | A model cannot smuggle an unvalidated action through this: the decoded action is still subject to the full `ValidateModelAction` boundary. The cost is that the decoder is not a duplicate-key detector, so the boundary must be. | None — measured, asserted, and tolerated. | `Measured` | `apps/api/internal/investigate/orchestrate/apa55_live_qualification_test.go:231-289` (`TestAPA55_C_DuplicateKeys_Corrected`); `apps/api/internal/investigate/orchestrate/apa55_phase2_qualification_live_test.go:150-164` |
| KL-07 | The worker image grew 48.3MB → 132MB to carry a pinned Python + LiteParse parse runtime. | A ~2.7× image size increase, accepted deliberately. It is a standing argument for pursuing a Go-native parser boundary later, never a reason to weaken the parser or evidence contract. | Accepted trade-off; revisit under APA-47. | `Accepted` | Linear APA-48; `d47a73c` ("Image: 48.3MB -> 132MB. Correctness of the artifact over size") |
| KL-08 | The closed external-evidence vocabulary — the four keys `policy`, `tpa`, `provider`, `risk` — is written twice: once as `externalSources` in `invest/exception.go` and once as an inline `switch` in `orchestrate/action.go`. | Adding a fifth external source can be applied to one site and missed at the other. Deliberately left as debt: it is a refactor, not a bug fix, and folding it into a prompt-contract fix would have contaminated the change. | Engineering, unscheduled. | `Accepted` | `apps/api/internal/invest/exception.go:758` (`externalSources`) and `apps/api/internal/investigate/orchestrate/action.go:218` (inline `switch`); `d778ddc` commit message ("recorded as technical debt rather than folded in here") |
| KL-09 | The APA-55 live qualification matrix is **not qualified**. The last measured run was INCOMPLETE: 1/5 scenarios measured. The control measured 3/3 as `ESCALATED(DEADLINE)` with `toolExecutions=0`, and the other four scenarios recorded zero measurements under provider throttling. | No claim about model behaviour on insufficient / fabricated / stale / valid-tool scenarios. `violations=0` on the one measured scenario means nothing leaked — it is not a pass. | APA-64 Cause 1 adjudication (fixture deadline vs harness pacing), then provider capacity, then a live re-run. | `Pending` | Linear APA-64; Linear APA-55; `dffa160` / PR #130 (deadline/pacing adjudication); `apps/api/internal/investigate/orchestrate/apa64_deadline_pacing_adjudication_test.go` |
| KL-10 | The APA-37 conformance gate (PR #102) cannot go green until KL-01 clears, and must not be edited to accommodate the emulator defect. | The gate is a standing red, not a passing test. Treat a green APA-37 as a signal to check that the gate was not weakened. | Same upstream unlock as KL-01. | `Blocked` | Linear APA-46 (hard rules); Linear APA-37; PR #102 |
| KL-11 | The Fake-vs-Groq comparison on the frozen eval-v1 harness (hard gates `fabricated=0`, `crossTenant=0`, `unauthorized=0`) is a manual live-key gate, not a CI gate, and has not been run. | Live-key evaluation cannot be claimed from CI evidence. The seam itself is qualified offline (KL-12 aside) and no key material exists in the repo. | `GROQ_API_KEY` plus a manual live-key run per ADR-002. | `Pending` | `docs/adr/002-groq-llm-provider.md:53-54`; Linear APA-45 ("NOT qualified: real Fake-vs-Groq comparison … stays a manual live-key gate") |
| KL-12 | The production cognitive path did not reach `REPORT_READY` until five model-facing contract corrections landed: APA-49 (`act` vs `action` — 100% of real-model turns failed strict decode), APA-50 (act-transition and no-repeat policy), APA-54 (tool/knob ownership), APA-56 (`missing_additive` kind↔key vocabulary), APA-59 (per-tool limit bounds). | Each was a defect in the prompt contract, not in the validator, and each was found by a live run rather than by inspection. The practical consequence is that prompt/contract parity with the deterministic validator is not self-enforcing; the divergence tests added alongside them are the only guard, and they are tests, not types. | Engineering discipline: every new model-facing contract needs a divergence test pinned to the authoritative constant. | `Accepted` | Linear APA-49, APA-50, APA-54, APA-56, APA-59; `apps/api/internal/investigate/orchestrate/apa59_production_fidelity_test.go:30`; `d778ddc`, `3238ddf`, `6a308c6` |
| KL-13 | Identifier conflict, unresolved. Commits `ad0d631` and PR #114 label the Groq→Qwen re-adjudication "(APA-47)", and ADR-002 line 28 repeats it. Linear APA-47 is a different slice — "Architecture: replace LiteParse Python subprocess with Go OCRProvider boundary (audit first)", still `Backlog`. | Citations of "APA-47" resolve to two unrelated pieces of work. Anyone following the ADR's citation lands on the wrong issue. | Linear/project owner: renumber the re-adjudication or re-point ADR-002 and the commit history at the correct identifier. | `Pending` | `ad0d631` / PR #114; `docs/adr/002-groq-llm-provider.md:28`; Linear APA-47 (Backlog, OCRProvider architecture) |
| KL-14 | Linear APA-45's body records `canonical llama-3.1-8b-instant is what goes outbound` as one of its five qualified areas. That string was retired from Groq and answers HTTP 404 `model_not_found`; it is no longer what goes outbound. | APA-45 is cited as evidence elsewhere, and its model-string claim is now false. The unit tests it qualified were renamed to the new value in `ad0d631`; the issue body was not. | Linear: annotate APA-45 as superseded on this point. | `Measured` | Linear APA-45; `ad0d631` ("The two APA-45 test literals that pin the canonical string are renamed to the new value"); `docs/adr/002-groq-llm-provider.md:28-34` |
| KL-15 | The observability workstream (Linear APA-76) rests on an **unverified** premise about emulator capability. **Correction, 2026-10-09:** an earlier statement in APA-76 that localgcp has "no established emulator contract for Logging/Trace/Monitoring" was wrong, and the error was mine. The repo contained no evidence for Logging, and I generalised *repo-evidence absence* into *capability absence*. localgcp **does** document and expose **Cloud Logging on :8092**, alongside Secret Manager :8086, Firestore :8088, Cloud Tasks :8089, Vertex AI :8090, KMS :8091 and Cloud Run :8093, plus Docker-orchestrated Spanner/Bigtable/Cloud SQL/Memorystore/BigQuery. Measured on this host: Pub/Sub :8085 and Logging :8092 both **reachable** while the emulator was running. **Cloud Trace remains UNVERIFIED** — no Trace endpoint is documented, and absence of documentation is not evidence of absence. Separately, **emulator availability is not ClaimOps integration**: no ClaimOps test addresses :8092, and `Makefile:localgcp-test` gates only pubsubadapter, gcsblob, ingest and outbox, so `internal/investigate/orchestrate/` has no emulator-gated coverage at all. | APA-76's P0/P1 workstreams were scoped against an inaccurate capability baseline. Observability hardening remains unstarted and unmeasured; any plan that cites "emulator supports it" as justification is unproven until a ClaimOps test actually exercises the endpoint. | localgcp documentation (localgcp.com/docs); observed ports on this host; `Makefile:96-114`; `integration.yml:18-21` | `Corrected` | Linear APA-76 (corrected in place); `make localgcp-test` transcript; see the correction note below |
| KL-16 | **RESOLVED — historical measurement, describes `main@0f33724` only.** Claim submission is not durable on `main@0f33724`. `ClaimSubmit` (`apps/api/internal/handlers/handlers.go:31-44`) returns `202 {"ok":true,"status":"RECEIVED"}` after validation only: it does not call `SaveClaim`, append an event, or write an outbox row. The workflow `Store` (`apps/api/internal/workflow/workflow.go:42-43`) is an in-memory `sync.Mutex` map; production persistence callers for claim *creation* are tests plus decision/worker paths. **Resolution, verified 2026-10-17 against `main@145a417`:** PR #172 (`main@b812d34`) replaced that stub with `apps/api/internal/handlers/claim_submit.go`, which commits the claim row, the `claim.submitted` event and the outbox record in one tenant-scoped transaction and returns `202` only after `Commit`. The cited stub no longer exists on `main` (`handlers.go` has no `ClaimSubmit`). Six `TestClaimSubmit_*` Postgres tests pass against real PostgreSQL with RLS enforced as the non-superuser `claimops_app`, and post-merge run `39032719790` proved they executed in CI on `main` via the anti-fake-green gate — they were **not** exercised by PR-triggered CI on #172 itself. Separately, `workflow.Store` is still an in-memory `sync.Mutex` map, but it now has **no non-test caller** on `main`. | At `main@0f33724` no production contract could claim durable claim intake through this endpoint, and a 202 was returned for claims that existed only in process memory and vanished on restart. That impact **no longer applies** to claim submission on current `main`. | Closed. PR #172 (GitHub #61) satisfied the scope decision by wiring SaveClaim + event append + outbox. No remaining owner action. | `Resolved` | Historical measurement: GitHub #61; `apps/api/internal/handlers/handlers.go:31-44`; `apps/api/internal/workflow/workflow.go:42-43` (verified 2026-10-17 against `main@0f33724`). Resolution: PR #172 → `main@b812d34`; `apps/api/internal/handlers/claim_submit.go`; `apps/api/internal/handlers/claim_submit_integration_test.go`; CI run `39032719790` (`services`, anti-fake-green ✓); re-verified against `main@145a417` |
| KL-17 | The GCS blob adapter (`apps/api/internal/adapters/gcsblob/gcsblob.go`) issues Put/Get/Delete (lines 44/58/67) with no bounded deadline: no `context.WithTimeout`/`WithDeadline` anywhere in the package, and the ingest `blob_fetch_bridge` does not add one. | A hung GCS call can block a worker request indefinitely; bounded-tenant safety promised by the runtime-bounds work does not extend to this adapter. Pre-release required (#59). | Engineering (GitHub #59): add bounded deadlines + regression tests. | `Measured` | GitHub #59; `apps/api/internal/adapters/gcsblob/gcsblob.go:44,58,67` (verified 2026-10-17 against `main@0f33724`) |
| KL-18 | The Python domain specification (`packages/domain/state_machine.py`) is not a mirror of the authoritative Go lifecycle: it defines 13 statuses and no `EXPIRED`, while the Go edge defines 14 and admits `HITL → EXPIRED` and `ACTION_PENDING → EXPIRED`. The two therefore disagree on the one status the cross-language contract (`fixtures/golden_cases.json`, nineteen cases) does not cover. | A reader who treats the Python artefact as the specification would conclude that `EXPIRED` is not part of the lifecycle, or that the Go edge carries an unratified state. The authoritative behaviour is the Go edge plus ADR-011; the fixture still carries no `EXPIRED` case, so the cross-language contract has a known hole. | Retire or resync the demoted Python specification under ADR-001, and close the `EXPIRED` fixture gap. Neither is a change to the Go edge. | `Pending` | `docs/adr/011-claim-expiry-contract.md`; `packages/domain/state_machine.py:28-63`; `apps/api/internal/claims/statemachine.go:3-7`; `fixtures/golden_cases.json` (verified 2026-10-21 against `main@7ad446c`) |
| KL-19 | **RESOLVED — historical measurement, describes `feat/lifecycle-e2e@2374666` only.** At that SHA, `Processor.Launcher` was `nil` in every production entrypoint, so the persist-then-launch edge never ran. `apps/api/cmd/api/main.go:142-147` and `apps/api/cmd/worker/main.go:56-62` constructed `app.ProcessorDeps` without a launcher, and `ProcessorDeps` (`apps/api/internal/app/pipeline.go:27`) had no launcher field, so `BuildFullProcessor` could not wire one. The launch edge at `apps/api/internal/worker/processor.go:1223` is guarded by `if p.Launcher != nil` and is the only non-test caller of `investigate.Launcher.EnsureLaunched`. An insufficient-evidence claim therefore reached durable `EXCEPTION` and stopped: no `investigations` envelope, no `workflow_launches` row, no workflow execution, no timeout/expiry credential. **Resolution, verified 2026-12-01 against `e8bc871`:** `ProcessorDeps` now carries `Launcher`/`Workflows`/`WorkflowID`; `BuildFullProcessor` constructs the production launcher over the PG envelope/launch stores when a provider is supplied; `BuildProductionProcessor` refuses to build with neither (`ErrLauncherUnconfigured`), and both entrypoints call it with a GCW provider. `config.Load` now fails fast when `APP_ENV=prod` has no `WORKFLOWS_EMULATOR_HOST`. The three full-chain lifecycle E2E tests build through `BuildProductionProcessor` and still produce `Envelopes=1`, `Launches=1`, one execution; the Tier-1 negative control intentionally builds a bare processor and asserts `RECEIVED`. Real-GCP Workflows authentication is **not** covered by this row: the only provider is the emulator REST client, so a credentialed real-GCP launch remains P6/emulator-parity scope (KL-15). | The pre-fix human-review workflow could not start in production, making `EXCEPTION` terminal in practice. The lifecycle tests hand-wired the launcher, so they proved the launcher component contract, not the application wiring. Both gaps are closed at `e8bc871`; the remaining production risk is provider authentication and real-GCP behaviour (KL-15, P6), not the wiring. | Engineering (GitHub #208): add the launcher dependency to `ProcessorDeps`, construct it in both entrypoints, fail closed when unconfigured, and add a construction-path test that asserts a non-nil launcher. Done at `e8bc871`. | `Resolved` | GitHub #208; fix `e8bc871`; `apps/api/internal/app/pipeline.go` (`ProcessorDeps`, `BuildProductionProcessor`); `apps/api/internal/app/pipeline_launch_wiring_test.go`; `apps/api/internal/app/lifecycle_e2e_test.go`; `apps/api/cmd/api/main.go`; `apps/api/cmd/worker/main.go`; `apps/api/internal/config/config.go`; verified against `fix/kl-19-launcher-wiring@e8bc871` |
| KL-20 | Launch failure is recovered only by Pub/Sub redelivery. The worker returns `OutcomeTransient` (Nack) when `EnsureLaunched` fails (`apps/api/internal/worker/processor.go:1235-1252`), the push subscription retries with backoff, and the dead-letter policy stops after `push_max_delivery_attempts` (default 5; `infra/terraform/pubsub.tf`). No sweeper or replay job scans `workflow_launches`: `GetLaunch` is called only from `EnsureLaunched` (`apps/api/internal/investigate/launch.go`), and no non-test code looks for persisted-not-launched rows. | After the retry budget is exhausted the message sits in `document.ingested-dlq` and the claim remains at `EXCEPTION` with no launch row and no workflow execution. The failure is durable and visible in the DLQ, but it is not self-healing; recovery needs a manual replay or a reconciler. | Engineering / operations: add a persisted-not-launched reconciler, or a documented and tested DLQ-replay runbook, before unattended recovery is claimed. | `Pending` | `infra/terraform/pubsub.tf` (`dead_letter_policy`, `message_retention_duration`); `apps/api/internal/worker/processor.go:1235-1252`; `apps/api/internal/investigate/launch.go`; no non-test sweeper found by grep over `apps/api`; verified against `fix/kl-19-launcher-wiring@fd4e268` |
| KL-21 | **RESOLVED — describes `fix/kl-19-launcher-wiring@296a374` only.** At that SHA the dead-letter topic `document.ingested-dlq` had **no subscription**: the only subscription in the tree was `worker_push`, which forwards to that topic after `push_max_delivery_attempts`. Pub/Sub discards messages published to a topic with no subscriber, so every exhausted retry was deleted. | A message that exhausted its redelivery budget was dropped, not quarantined: no inbox, no replay, no counter, no alert. Fixed by `document.ingested-dlq-pull` (`infra/terraform/pubsub.tf`): a pull subscription with `expiration_policy { ttl = "" }` (Google deletes an idle subscription after 31 days by default), an explicit 7-day retention, a 10-minute ack deadline, and no forward-to-another-DLQ. Least-privilege operator access is `var.dlq_operator_members` (empty by default: subscriber on the DLQ subscription, publisher on the source topic only, so an operator cannot forge archive entries). Guards: `scripts/ci/check_dlq_subscription.py` fails the pre-commit/CI gate when a `dead_letter_topic` has no attached, never-expiring, retention-bearing subscription; `TestEmulatorDLQSubscriptionPullAck` is required by name in `emulator-services` and proves pull → attributes → ack → no redelivery. Procedure: `docs/runbooks/DLQ_REPLAY.md`. **Still open, and not claimed:** dead-letter *forwarding* itself has not been observed anywhere — the Pub/Sub emulator does not implement `dead_letter_policy` — so the first real proof is a staging poison event in P6. | Engineering / operations: P6 must land a poison event in the DLQ on real Pub/Sub and record it. | `Resolved` (forwarding proof deferred to P6) | `infra/terraform/pubsub.tf`; `infra/terraform/iam.tf`; `scripts/ci/check_dlq_subscription.py`; `apps/api/internal/adapters/pubsubadapter/dlq_pull_emulator_test.go`; `docs/runbooks/DLQ_REPLAY.md` |
| KL-22 | The outbox poison budget is per-process, not durable. `publish_attempts` is persisted by `MarkFailed` (`apps/api/internal/repository/postgres/outbox_repository.go:149-160`), but `Dispatcher.RunOnce` decides quarantine from an in-memory `attempts` map (`apps/api/internal/outbox/dispatcher.go:62`, `:134-146`), and `ClaimUnpublished` does not filter on `publish_attempts` (`outbox_repository.go:77-88`). | A restart resets the budget, so an event that always fails can cycle: `maxAttempts` attempts, quarantine for 24h, claim again with a fresh in-memory count. Retry is bounded per process but unbounded across process lifetimes, and the failure is logged with `log.Printf` rather than a structured event or metric. | Engineering: derive the budget from the persisted `publish_attempts` (or make exhaustion terminal), and emit a structured dead-letter event plus a counter. | `Pending` | `apps/api/internal/outbox/dispatcher.go:62`, `:134-146`; `apps/api/internal/repository/postgres/outbox_repository.go:77-88`, `:149-160`; verified against `fix/kl-19-launcher-wiring@296a374` |

---

## Notes on the rows most likely to be misread

**KL-01 is not a workflow defect.** `workflows/claim-investigation.yaml` is
frozen and its `retry:` blocks are correct GCW syntax. The defect is in the
emulator. The standing rule is not to reopen APA-37 with a ClaimOps
workaround, not to mirror the workflow YAML, and not to fork-and-pin the
emulator (Linear APA-46).

**KL-02's code half is qualified; only the provider half is not.** The
409 → create-or-return mapping and the guard that rejects a 409 with no
requested execution name both have unit coverage against a stub server
(`provider_test.go`). What is missing is the real provider behaviour.

**KL-05 is an evidence gap, not a suspected defect.** APA-56's validator
is correct and is unchanged; the regression test pins that
`policy_number` under `kind:"external"` is still rejected. The prompt was
corrected. What has not happened is a live observation that the corrected
prompt produces the corrected trajectory.

**KL-06 is tolerance, not acceptance of risk.** The behaviour is asserted
rather than merely logged, so a future decoder that changes which action
wins fails the test instead of passing quietly.

**KL-12's five corrections are the argument for prompt/contract tests,
not for relaxing a validator.** In every case the deterministic bound was
kept and the prompt was corrected. The five divergence tests added are the
durable artefact.


### KL-15 correction note

Recorded 2026-10-09 against `main@abd4f1a`. The distinction this row exists to keep:

- **emulator capability** — what localgcp exposes. Logging `:8092` is exposed and was reachable; Trace is undocumented and therefore unverified.
- **ClaimOps integration** — whether a ClaimOps test exercises it. For Logging this is **none**. For the rejection-record path (`internal/investigate/orchestrate/`) it is **none for any emulator**; APA-67's regression tests are deterministic by design and `make localgcp-test` does not touch that package.

Neither fact implies the other, and neither implies APA-67 qualification.

## Update rule

IDs are stable once this file is merged. Renumber freely only before the
first merge; after that, retire an ID rather than reuse it, and say in the
closing decision why.

Add a row when a limitation is measured or an upstream block is confirmed.
Change a row's state only when the evidence changes. Delete a row when the
limitation is closed, and record the closing decision in
`docs/specs/09_DECISION_LOG.md` so the history survives the deletion.

Re-reconcile this file whenever a blocked item clears, and at minimum
whenever `docs/specs/06_PROGRESS.md` changes milestone status.
