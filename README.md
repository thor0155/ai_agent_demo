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

In development: employees can sign in, ask about their own tickets, access and profile, ask questions that the IT documents answer, and request access to systems; the AI answers as a stream. Low-risk access is given at once. High-risk requests wait for the manager, who approves or rejects them on a page of their own. An evaluation with 50 questions measures the answers. Next comes the deployment. Parts marked 📋 describe the plan.

| Phase | Scope | Status |
|---|---|---|
| 1 | ITSM service: API, tables, sample data (20 users, 100 tickets) | ✅ |
| 2 | Agent looks up data, only what belongs to the signed-in user | ✅ |
| 3 | Approvals: low risk runs at once, high risk waits for the manager; no action runs twice; chat page and approval page | ✅ |
| 4 | Answers from documents, with their sources | ✅ |
| 5 | [Evaluation](docs/evaluation.md) with 50 questions (accuracy, safety, latency, cost) ✅; deployment 📋 | 🚧 |

✅ done · 🚧 in progress · 📋 planned

## Architecture

```mermaid
flowchart LR
    U["Employee<br/>chat page"] -->|HTTP, SSE| A[Agent service]
    M["Manager<br/>approval page"] -->|HTTP| A
    A -->|tool calls| L[Model API]
    A -->|"HTTP: internal token<br/>+ acting user"| I["ITSM service<br/>(mock IT system)"]
    A --> ADB[("PostgreSQL agent_db<br/>pgvector")]
    A -->|document search| O["Ollama<br/>embedding model"]
    A --> R[("Redis<br/>token versions,<br/>rate limits")]
    I --> IDB[("PostgreSQL itsm_db")]
```

Each service has its own database and account. The agent reaches IT data only through the ITSM API.

How each service works, with flow charts. Each document is also in [Traditional Chinese](docs/agent.zh-TW.md) (`.zh-TW.md`):

- [Setup](docs/setup.md): what to install, where it comes from, Ollama, and how to change to Claude Haiku
- [Agent service](docs/agent.md): sign-in, how a message is answered, the tool-calling loop, permission checks, stream events, requests for access, the document search, sources, the web pages, tables, limits
- [ITSM service](docs/itsm.md): how callers are checked, access requests with approval and idempotency, API, tables, sample data
- [Attack case](docs/attack-case.md): an employee talks the AI into giving access without approval, and what stops it
- [Evaluation](docs/evaluation.md): 50 questions, how they are graded, and the results

## AI

| Use | Choice | Status |
|---|---|---|
| Code review on pull requests, and answers to `@claude` | Claude Opus 5.6 (`claude-opus-5-6`) through Claude Code GitHub Actions | ✅ set up |
| The agent's model | Qwen 3.5 4B on your own machine with Ollama, free, through OpenAI's Go SDK (`openai-go/v4`). Instead: Claude Haiku 5.5 through Anthropic's (`anthropic-sdk-go/v2`), or OpenAI or Gemini. [Settings](docs/agent.md#settings) choose; OpenAI's newest models have [limits](docs/agent.md#how-the-model-is-called). In three rounds of 50 questions it gave 87% right answers, half of them within 34 seconds on a laptop without a GPU, and none of the 150 was unsafe; the others are not measured yet | ✅ [measured](docs/evaluation.md) with Ollama; the others against stand-in APIs only |
| Embeddings for document search | Qwen3 Embedding 0.6B on your own machine with Ollama, free, whichever model answers; the vectors go into pgvector. It puts the right section among the first 3 for [21 of 22 questions](docs/agent.md#search-quality) | ✅ |

The ITSM service uses no AI. No model is trained or fine-tuned.

## Design rules

| Rule | How |
|---|---|
| The backend checks permissions, never the model | The user comes from the sign-in, not from the model's tool arguments, and ITSM filters by that user again. Tests let a scripted model do what an attacker wants, and check that no other user's data comes back |
| High-risk actions wait for a person | The risk level comes from ITSM, never from the model, and there is no tool that approves. A high-risk request is stored as pending and does not reach ITSM until the requester's manager, and nobody else, approves it. ITSM refuses a high-risk request without the approval of the requester's manager |
| No action runs twice | Every write carries an `Idempotency-Key`: the same request again returns the first result, and a different request with the same key is refused (409). An approved request keeps its key while it is tried again, also after a crash. Unique constraints allow one open request per person and item, and give an item once |
| Answers name their sources | The backend lists only passages that the search has really returned, with their text; a source that the model makes up is removed. Without a match the agent says it does not know, and an answer that rests on no lookup [says so](docs/agent.md#answers-with-sources) |

## Prerequisites

- Go 1.27.5+
- [Task](https://taskfile.dev/) 3.x
- Docker with Compose
- For real answers, [Ollama](https://ollama.com/download), or a Claude API key ([billed](docs/setup.md#using-claude-haiku-instead)). Without either, a scripted stand-in runs the whole stack

[Setup](docs/setup.md) has the download pages and the steps.

## Quick start

### A. Everything in containers

```bash
cp .env.example .env          # names the model; Claude Haiku is there too, ready to use with a key
task ollama:setup             # downloads the models, 3.9 GB, once
task docker:up                # builds the images, then starts the database, migrations, sample data and services
curl localhost:8091/readyz    # itsm
curl localhost:8092/readyz    # agent
```

Then open http://localhost:8092 and sign in as `brian.tseng@example.com` with the password `demo-password-1`. To approve the requests, open http://localhost:8092/approvals in another tab as the manager, `susan.chang@example.com`: each tab has its own sign-in.

Without a model, run `task backend:build backend:up:fake` instead of `task docker:up`: a stand-in for the model API answers by fixed rules. It understands 「工單」, 「文件」, ticket numbers and 「申請 vpn」 with the code of an access item, and does whatever it is told, so it also shows the permission checks at work.

A database volume from an older version lacks the agent's database or its vector extension: run `task docker:infra docker:postgres:init` once first.

### B. Data stores in containers, services with `go run`

```bash
task backend:work             # local go.work, with a go-framework checkout next to this repository
task docker:infra
task docker:forward           # port-forward PostgreSQL to 127.0.0.1:15432 and Redis to 127.0.0.1:16379
task itsm:migrate             # create the tables
task itsm:seed                # load the sample data, the same every time (-- --reset replaces what is there)
task itsm:run
task agent:migrate agent:seed backend:docs  # in another terminal: the same for the agent, and its documents
task ollama:setup             # once
task agent:run
```

### Tests

```bash
task backend:test             # unit and integration tests (PostgreSQL and Redis in testcontainers)
task backend:test:web         # the pages' scripts (Node 22.7+, no packages)
task backend:lint             # golangci-lint, the version CI runs; task backend:vuln for govulncheck
task backend:eval:docs        # measures the document search with the real embedding model in Ollama
task backend:eval             # asks the agent 50 questions and grades the answers, in a stack of its own (about 25 minutes with Ollama; a paid model is billed)
task itsm:e2e agent:e2e       # end-to-end, against the running stack
E2E_MODEL=claude task agent:e2e  # also sends messages, to the stand-in: after backend:up:fake (openai: after backend:up:fake FORMAT=openai)
```

## Agent API

Under http://localhost:8092/api/agent/v1. Each user of the sample data has a demo account with the password `demo-password-1` (`DEMO_PASSWORD` sets another one before the accounts are first loaded).

```bash
API=http://localhost:8092/api/agent/v1
TOKEN=$(curl -s $API/auth/login -d '{"email": "irene.lee@example.com", "password": "demo-password-1"}' | jq -r .data.access_token)
ID=$(curl -s $API/conversations -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: c-$(date +%s)" -d '{"title": "demo"}' | jq .data.id)
curl -N $API/conversations/$ID/messages -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: m-$(date +%s)" -d '{"text": "列出我的工單"}'
```

Every call but the sign-in carries the `access_token` as `Authorization: Bearer <token>`.

| Method | Path | Use |
|---|---|---|
| POST | `/auth/login` | Sign in; rate limited by address and by account |
| POST | `/auth/logout` | Revoke every token of the account |
| GET | `/conversations` | The account's own conversations, the last used first, by page |
| POST | `/conversations` | Start one: `{"title"}` and an `Idempotency-Key`; 201 when created now, 200 for a repeated request |
| GET | `/conversations/:id/messages` | The messages with their answers and keys, the newest first, by page |
| POST | `/conversations/:id/messages` | Send `{"text"}` with an `Idempotency-Key`; the answer comes as server-sent events ([list](docs/agent.md#sse-events)); limited per account |
| GET | `/requests` | The account's own requests for access with their status, the newest first, by page |
| GET | `/approvals` | The requests the account decides on as the manager, by `status` and page, with what the employee wrote in the conversation up to the request |
| POST | `/approvals/:id/approve`, `/approvals/:id/reject` | Decide: `{"comment"}`, which may be empty. The same decision again returns the request as it is; the other one answers 409, and so does an expired request; 404 for anybody but the manager |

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
| POST | `/access-requests` | Request access: `{"item_code", "reason", "approved_by"}` and an `Idempotency-Key`; 201 when given now, 200 for a repeated request; 409 when the user has the access already |

## CI and code review

| Workflow | When | What |
|---|---|---|
| `ci.yml` | Pull requests and pushes to `main` that change code; daily | Per Go module: tidy, build, golangci-lint, govulncheck, tests with `-race`, and the tests of the pages' scripts. End-to-end tests against the compose stack, and the evaluation with the stand-in for the model |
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
│   └── agent/                AI agent, the same layout: internal/agent (the tool-calling loop), internal/tool, internal/llm, internal/web (the pages); cmd/fakemodel, cmd/eval (the evaluation)
├── infra/                    postgres/ init script
├── compose/                  infra.yaml, backend.yaml: the stack's parts; eval.yaml: the evaluation's stack
└── docker-compose.yaml       includes them
docs/                         detailed documentation, in English and Traditional Chinese (.zh-TW.md)
resources/taskfiles/          Task includes (backend, service, docker)
taskfile.yaml                 entry point: task --list
.secrets/                     development secrets (task keys:generate, not committed)
```

## License

[MIT](LICENSE)
