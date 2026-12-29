# Decepticon specialist engine

Decepticon is one of the engines AegisStrike Platform orchestrates; see
[aegisstrike-platform.md](aegisstrike-platform.md) for the product model.

AegisStrike can start an optional Decepticon engagement from a task, follow its
transcript, and import the findings it reports. AegisStrike stays the console: it
owns scope, evidence and approvals. Decepticon runs as its own service, in its own
sandbox, with its own Compose stack and its own PostgreSQL and Neo4j. The native
engine and Decepticon do not share a sandbox, a database or a Docker socket.

This integration is off until an operator sets a URL. Without it AegisStrike runs
as before: the specialist card reports that the engine is not configured, and
no request is sent.

The integration talks to a Decepticon that is already running, over its
published HTTP API (port `2024`). No Decepticon source is copied into this
repository. Decepticon is Apache-2.0; AegisStrike remains AGPL-3.0.

## Run Decepticon separately

Install and start Decepticon from its own project, following
[its getting-started guide](https://github.com/BitterSecurity/Decepticon/blob/main/docs/getting-started.md).
A typical install is:

```bash
curl -fsSL https://decepticon.red/install -o /tmp/decepticon-install.sh
less /tmp/decepticon-install.sh
bash /tmp/decepticon-install.sh
decepticon onboard
decepticon
```

That stack brings up LiteLLM, PostgreSQL, Neo4j, the Kali sandbox and the
agent API. Keep it in the Decepticon install. Do not add those services to
AegisStrike Compose, and do not mount the Decepticon Docker socket into `artex` or
`artex-runner`.

Confirm the API is up on the host (default `127.0.0.1:2024`) with
`decepticon status`. `decepticon start` generates
`DECEPTICON_QUANTUM_API_TOKEN` when that value is empty. A bind that is not
loopback requires the token.

### Keep human approval on

Decepticon's high-impact approval gate is **off by default**. Empty, `0`,
`false`, `no` and `off` all skip it. Before the first AegisStrike-started
engagement, set this in the Decepticon environment (`~/.decepticon/.env` on a
launcher install) and restart the engine:

```bash
DECEPTICON_HITL__ENABLED=true
```

Leave it on for every engagement AegisStrike starts. A timeout on that gate denies
the action. AegisStrike Turbo does not start the specialist engine and does not
approve that start; start and cancel stay operator actions in the AegisStrike UI.

### Turn telemetry off

A fresh launcher install preselects basic telemetry, which can include
objectives, commands and observations after identifier masking. For an
engagement driven from AegisStrike, turn sharing off in the Decepticon environment
and restart:

```bash
DECEPTICON_TELEMETRY=off
DO_NOT_TRACK=1
```

`decepticon-cli telemetry off` writes a persistent opt-out. During
`decepticon onboard`, decline telemetry when the wizard asks. See
[Decepticon TELEMETRY.md](https://github.com/BitterSecurity/Decepticon/blob/main/TELEMETRY.md).

## Point AegisStrike at the engine

Set the API origin. The URL must be `http` or `https`, must not embed
credentials, and is the final origin: AegisStrike does not follow redirects.

| Variable | Meaning |
|---|---|
| `ARTEX_DECEPTICON_URL` | Base URL of the Decepticon API. Empty disables the integration. |
| `ARTEX_DECEPTICON_TOKEN` | Sent as `Authorization: Bearer …` and `x-api-key` when non-empty. Use the engine's `DECEPTICON_QUANTUM_API_TOKEN`. |
| `ARTEX_DECEPTICON_WORKSPACE` | Optional local directory. When set, AegisStrike also reads `findings/*.md` under that tree if the API state is incomplete. |

The same URL and token can be saved in **System → Settings**. A non-empty
stored URL or token wins over the process environment. The token is stored
encrypted and is never returned by the API.

When AegisStrike itself runs on the host, the usual URL is
`http://127.0.0.1:2024`.

When AegisStrike runs in Compose, add the overlay so the `artex` service receives
the URL and token. The overlay injects only those two variables:

```bash
# Put the values in .env first, for example:
# ARTEX_DECEPTICON_URL=http://host.docker.internal:2024
# ARTEX_DECEPTICON_TOKEN=...
docker compose -f docker-compose.yml -f docker-compose.decepticon.yml up -d
```

The GHCR file takes the same overlay:

```bash
docker compose -f docker-compose.ghcr.yml -f docker-compose.decepticon.yml up -d
```

`docker-compose.yml` already maps `host.docker.internal` to the host gateway.
Decepticon publishes the API on `127.0.0.1:2024` by default, which another
container cannot reach. Make the API reachable from the `artex` container
(keep the token required for any bind that is not loopback), then set
`ARTEX_DECEPTICON_URL` to that origin. Recreate `artex` after editing `.env`;
a restart keeps the old environment.

Use **System → Settings** to test the connection. The client refuses a URL
with embedded credentials, does not send the token through `HTTP_PROXY`, and
talks only to the configured host.

## Generate the RoE from task scope

On the task, open **Specialist engine**, enter the authorization reference,
and confirm start. AegisStrike builds the Rules of Engagement from the task; the
operator does not paste a separate RoE file.

The generated document includes `engagement_name` (`artex-<task id>-<slug>`),
client, dates, testing window, `in_scope`, `out_of_scope`,
`authorization_reference` and `machine_enforcement.in_scope`.

Scope rules:

- Only operator-approved, unexpanded `task_scope` rows become network targets.
- `icp` and `keyword` rows are coverage labels. They never become hosts, IPs
  or CIDRs.
- An approved company row contributes the frozen domain and CIDR grants for
  that task.
- Task deny constraints become `out_of_scope`.
- An empty network list, or a blank authorization reference, refuses the
  start. Hosts the specialist later observes are recorded as observations.
  They do not widen the task scope.

The native AegisStrike planner and workers can still run on the same task. They
keep the AegisStrike sandbox, recording proxy and approval gate.

## Treat imported findings as unverified

Findings pulled from the engine are stored with `source=decepticon`,
`status=pending` and `verification_status=unverified`. They have no AegisStrike
proof level. A specialist report is a lead, not a verified finding.

A finding becomes verified only under AegisStrike evidence rules: bound
proof or response, and verbatim evidence quotes. Review imported rows, attach
AegisStrike traffic or other receipts, and do not treat the Decepticon write-up as
the receipt.

The console marks imported findings with an origin badge. Sync is idempotent
for the same name and summary on that task.

## Trust boundary

- **Opt-in.** Empty URL: no specialist traffic, no UI start.
- **AegisStrike decides scope and evidence.** Start requires operator-approved
  network scope and an authorization reference. Imported findings stay
  pending and unverified.
- **Decepticon executes in its own sandbox.** AegisStrike does not mount that
  Docker socket, does not run the specialist tools, and does not re-export
  the Decepticon MCP server to workers.
- **Operator start.** `artex-mcp-server` can read specialist status. Start
  and cancel stay in the AegisStrike UI.
- **Separate licenses.** Integration is by API. This repository does not
  vendor Decepticon code.

## Troubleshooting

| Symptom | Cause |
|---|---|
| specialist card says the engine is not configured | `ARTEX_DECEPTICON_URL` is empty in the AegisStrike process, and System Settings has no URL |
| connection test fails from Compose | the URL points at `127.0.0.1` inside the `artex` container, or the API is still bound only to host loopback |
| start returns 400 about scope or authorization | the task has no operator-approved network target, or the authorization reference is blank |
| start returns 409 | a specialist run is already active on that task |
| imported finding stays unverified | expected: verify it with AegisStrike evidence, do not promote the specialist text alone |
| high-impact actions run with no pause | `DECEPTICON_HITL__ENABLED` is unset or falsy on the Decepticon engine |

## Tests

The adapter is covered without a live Decepticon stack:
`go test ./specialist/ ./server/ ./db/`. The tests use `httptest` servers for
RoE mapping, start refusals, transcript sync, pending import, cancel, invalid
URLs and redirects.
