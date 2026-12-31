# AI Agent Demo

An AI agent backend in Go with access control and human approval, shown as an internal IT service desk: employees ask about their tickets and request access to systems in a chat, and a manager approves the risky requests before anything runs.

| Part | What it is |
|---|---|
| **Agent service** | Chat, tool calls, permission checks, approvals, document answers, evaluation |
| **ITSM service** | A mock of the company's IT Service Management (ITSM) system: users, tickets, access requests |
| **Web pages** | One chat page and one approval page |

Both services are built on [go-framework](https://github.com/thor0155/go-framework) (a separate repository) and talk over HTTP. The agent calls the model API directly, with its own tool-calling loop and no agent framework.

> All users, tickets and access requests are generated sample data.

## Status

In development: the ITSM service works, and the agent service has sign-in, conversations, its lookup tools and the tool-calling loop. The loop runs in tests with a scripted model; connecting Claude is next. Parts marked 📋 describe the plan.

| Phase | Scope | Status |
|---|---|---|
| 1 | ITSM service: API, tables, sample data (20 users, 100 tickets) | ✅ |
| 2 | Agent looks up data, only what belongs to the signed-in user | 🚧 |
| 3 | Approvals: low risk runs at once, high risk waits for the manager; no action runs twice | 📋 |
| 4 | Answers from documents, with their sources | 📋 |
| 5 | Evaluation with about 50 questions (accuracy, latency, cost); deployment | 📋 |

✅ done · 🚧 in progress · 📋 planned

## Architecture

Planned: connecting the agent service to the model, the web pages, the queue in Redis, and vector search with pgvector.

```mermaid
flowchart LR
    U["Employee<br/>chat page"] -->|HTTP, SSE| A[Agent service]
    M["Manager<br/>approval page"] -->|HTTP| A
    A -->|tool calls| L[Model API]
    A -->|"HTTP: internal token<br/>+ acting user"| I["ITSM service<br/>(mock IT system)"]
    A --> ADB[("PostgreSQL agent_db<br/>pgvector")]
    A --> R[("Redis<br/>token versions,<br/>rate limits, queue")]
    I --> IDB[("PostgreSQL itsm_db")]
```

Each service has its own database and account. The agent reaches IT data only through the ITSM API.

## AI

| Use | Choice | Status |
|---|---|---|
| Code review on pull requests, and answers to `@claude` | Claude Opus 5.6 (`claude-opus-5-6`) through Claude Code GitHub Actions | ✅ set up |
| The agent's model | Claude, called through Anthropic's Go SDK (`anthropic-sdk-go/v2`). The phase 5 evaluation decides which Claude model, by accuracy, latency and cost | 📋 |
| Embeddings for document search | Not chosen yet; the vectors go into pgvector | 📋 |

The ITSM service uses no AI. No model is trained or fine-tuned.

## Design rules

| Rule | How |
|---|---|
| The backend checks permissions, never the model | The user comes from the sign-in, not from the model's tool arguments, and ITSM filters by that user again. Tests let a scripted model do what an attacker wants, and check that no other user's data comes back |
| High-risk actions wait for a person | The risk level is stored in the database. ITSM refuses a high-risk request without the approval of the requester's manager |
| No action runs twice | Every write carries an `Idempotency-Key`: the same request again returns the first result, and a different request with the same key is refused (409) |
| Answers name their sources | When the documents do not hold the answer, the agent says it does not know |

## Prerequisites

- Go 1.27.5+
- [Task](https://taskfile.dev/) 3.x
- Docker with Compose

## Quick start

### A. Everything in containers

```bash
cp .env.example .env          # optional: development defaults are built in
task docker:up                # builds the images, then starts the database, migrations, sample data and services
curl localhost:8091/readyz    # itsm
curl localhost:8092/readyz    # agent
```

A database volume from before the agent service lacks its database: run `task docker:infra docker:postgres:init` once first.

### B. Data stores in containers, services with `go run`

```bash
task backend:work             # local go.work, with a go-framework checkout next to this repository
task docker:infra
task docker:forward           # port-forward PostgreSQL to 127.0.0.1:15432 and Redis to 127.0.0.1:16379
task itsm:migrate             # create the tables
task itsm:seed                # load the sample data, the same every time (-- --reset replaces what is there)
task itsm:run
task agent:migrate agent:seed  # in another terminal: the same for the agent
task agent:run
```

### Tests

```bash
task backend:test             # unit and integration tests (PostgreSQL and Redis in testcontainers)
task backend:lint             # golangci-lint, the version CI runs; task backend:vuln for govulncheck
task itsm:e2e agent:e2e       # end-to-end, against the running stack
```

## Agent API

Under http://localhost:8092/api/agent/v1. Each user of the sample data has a demo account with the password `demo-password-1` (`DEMO_PASSWORD` sets another one before the accounts are first loaded).

```bash
curl localhost:8092/api/agent/v1/auth/login -d '{"email": "irene.lee@example.com", "password": "demo-password-1"}'
```

The other calls carry the `access_token` as `Authorization: Bearer <token>`.

| Method | Path | Use |
|---|---|---|
| POST | `/auth/login` | Sign in; rate limited by address and by account |
| POST | `/auth/logout` | Revoke every token of the account |
| GET | `/conversations` | The account's own conversations, the last used first, by page |
| POST | `/conversations` | Start one: `{"title"}` and an `Idempotency-Key`; 201 when created now, 200 for a repeated request |
| GET, POST | `/conversations/:id/messages` | Read the messages; send one and stream the answer 📋 |

## ITSM API

Under http://localhost:8091/api/itsm/v1. Every call carries the internal token (`X-Internal-Token`, in `.secrets/internal.token`) and the acting user's ID (`X-Acting-User`).

```bash
curl localhost:8091/api/itsm/v1/tickets -H "X-Internal-Token: $(cat .secrets/internal.token)" -H "X-Acting-User: 6"
```

| Method | Path | Use |
|---|---|---|
| GET | `/me` | The user and their manager |
| GET | `/tickets` | The user's own tickets, by status and page |
| GET | `/tickets/:no` | One ticket; another user's ticket answers 404 |
| GET | `/access-items` | What access can be requested, with its risk level |
| GET | `/access-requests` | The user's own requests |
| POST | `/access-requests` | Request access: `{"item_code", "reason", "approved_by"}` and an `Idempotency-Key`; 201 when given now, 200 for a repeated request |

## CI and code review

| Workflow | When | What |
|---|---|---|
| `ci.yml` | Pull requests and pushes to `main` that change code; daily | Per Go module: tidy, build, golangci-lint, govulncheck, tests with `-race`. End-to-end tests against the compose stack |
| `claude-code-review.yml` | Pull requests that are not drafts | Claude reviews the change by [docs/code-review-guidelines.md](docs/code-review-guidelines.md), read from the base branch, and comments; a person decides |
| `claude.yml` | `@claude` in an issue, a comment or a review | Claude answers, or pushes a fix to a branch |

Both Claude workflows need the [Claude GitHub App](https://github.com/apps/claude) on the repository and the secret `CLAUDE_CODE_OAUTH_TOKEN` (from `claude setup-token`).

## Layout

```
app/
├── backend/                  one shared Dockerfile; every service is its own Go module
│   ├── go.work.example       local workspace template: task backend:work
│   ├── pkg/                  project conventions: API error codes, idempotency keys, ITSM headers, keygen
│   ├── itsm/                 mock IT system: cmd/{server,migrate}, configs/, internal/{handler,service,dao,model}, e2e/
│   └── agent/                AI agent, the same layout: internal/agent (the tool-calling loop), internal/tool, internal/llm
├── infra/                    postgres/ init script
├── compose/                  infra.yaml, backend.yaml: the stack's parts
└── docker-compose.yaml       includes them
docs/                         code review guidelines
resources/taskfiles/          Task includes (backend, service, docker)
taskfile.yaml                 entry point: task --list
.secrets/                     development secrets (task keys:generate, not committed)
```

## License

[MIT](LICENSE)
