# AegisStrike Platform

**AegisStrike orchestrates offensive security engines.**

AegisStrike Platform is a console. It holds the engagement (scope, authorization,
approvals, evidence, findings, reports) and drives engines that do the offensive work.
The console talks to each engine over its API. Each engine runs as its own service and
keeps its own database.

## Parts

| Part | Role | Service | Database |
| --- | --- | --- | --- |
| **Console** | Web UI, REST API, scope and approval gates, evidence rules, reports, the MCP stdio server | `artex` binary or image | PostgreSQL of the console |
| **Native engine** | Planner and workers that explore a target, the recording proxy, the per-task sandbox | Planner and scheduler inside the `artex` process; execution in `artex-runner`, `artex-worker` and `artex-egress-proxy` | PostgreSQL of the console |
| **Decepticon engine** (optional) | Specialist kill-chain engine | Its own Compose stack (agent API on port `2024`, LiteLLM, Kali sandbox) | Its own PostgreSQL and Neo4j |

The console shows this on the **Engines** page: which engines are configured, whether
each one answers, and where each one keeps its data.

### What is separate today, and what is not

- The **Decepticon engine** is fully separate. The console reaches it only over its HTTP
  API. It is installed, started and upgraded from its own project. The console never
  opens its PostgreSQL or Neo4j, never mounts its Docker socket and runs none of its tools.
  No Decepticon source is copied into this repository.
- The **native engine** is not yet a separate process. Its planner and scheduler are
  compiled into the console binary, and its data is in the console's PostgreSQL. Its
  execution side already runs as separate services: the runner, and one worker and one
  egress proxy per task.
- The databases are not merged and there is no plan to merge them. Findings that come
  from another engine are imported through that engine's API and stored as the console's
  own rows, marked with the engine they came from.

## What the console enforces on every engine

These rules are in the console, not in the engines, so they hold whichever engine runs:

- **Approved scope.** A Decepticon run starts only when the task has operator-approved
  network scope. The Rules of Engagement sent to the engine are built from that scope.
  Hosts an engine observes do not widen the task scope.
- **Authorization reference.** A Decepticon run starts only with an authorization
  reference entered by the operator. It is written into the Rules of Engagement.
- **Operator actions.** Starting and cancelling a Decepticon run are operator actions in
  the console. Turbo and the MCP stdio server do neither.
- **Imported findings stay pending.** A finding imported from an engine is stored
  `pending` and `unverified`, with its source engine. It becomes verified only under the
  console's evidence rules, the same ones as for native findings.
- **Encrypted token.** The Decepticon API token is sealed at rest with the console's
  secret key and is never returned by the API or shown in the UI.

See [decepticon.md](decepticon.md) for setup and [ARCHITECTURE.md](ARCHITECTURE.md) for
the code-level map.

## Distribution

AegisStrike Platform ships as the console binary plus the services of each engine.

| You install | From | Contains |
| --- | --- | --- |
| Console | Release zip (`artex`, `start.sh` / `start.bat`, `skills/`, `config.example.json`), the `artex` image, or a source build | Console with the web UI embedded, and the native engine's planner |
| Native engine services | `docker-compose.yml` / `docker-compose.ghcr.yml` (images `artex-runner`, `artex-worker`, `artex-egress-proxy`), or the Helm chart | Sandbox runner, per-task worker, per-task egress proxy |
| Console database | The `postgres` service of the Compose files, or your own PostgreSQL 16+ | Console and native-engine data |
| Decepticon engine | The Decepticon project's own installer and Compose stack | Agent API, LiteLLM, Kali sandbox, its PostgreSQL and Neo4j |

`docker-compose.decepticon.yml` does not start Decepticon. It only passes the engine URL
and token to the console. Kali, Sliver, BloodHound, Tor and the other specialist tools
are not part of the console image or of the native engine images; they stay in the
engine that uses them.

A console started from the binary alone, with `ARTEX_SANDBOX=off`, runs the native engine
without its sandbox services. That mode is for local development; see
[SANDBOX.md](SANDBOX.md).

## Names

The product name is **AegisStrike Platform** (short form: AegisStrike). It is built on
the open-source ARTEX project, and the technical identifiers keep the original name so
that existing installs, scripts and data keep working:

| Kept as is | Examples |
| --- | --- |
| Binaries, images, services | `artex`, `artex-runner`, `artex-worker`, `artex-egress-proxy`, `artex-mcp-server`, `artex.service` |
| Configuration | `ARTEX_*` environment variables, the Helm chart name |
| Data | Database name and user `artex`, finding source `artex`, migrations |
| Sign-in | The stored name of the built-in account stays `ARTEX` (the login page shows AegisStrike); the `artex_token` cookie and storage key |
| Wire formats | `X-ARTEX-*` headers, the `ARTEX-Assessment/1.0` User-Agent, `_artexExchangeId` in HAR exports, the `service` field of `/api/health` |
| Agent protocol | Control markers the native engine's agents read, such as `[ARTEX platform control, not target defense]`, and the texts of the bundled skills |
| Source | Go module path, repository URLs, the changelog history |

"Decepticon" is the name of an engine made by another project, so it is not renamed.
Inside a task, the Decepticon engine appears as the **specialist engine**.

## License

AegisStrike Platform remains under AGPL-3.0, as the ARTEX project it is built on.
Decepticon is a separate Apache-2.0 program.
