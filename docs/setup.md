# Setup

English | [繁體中文](setup.zh-TW.md)

The tools this project needs, what they are for, and their official sources. Download them only from the addresses below.

- [What to install](#what-to-install)
- [Ollama and the models](#ollama-and-the-models)
- [Upgrading from an older version](#upgrading-from-an-older-version)
- [Using Claude Haiku instead](#using-claude-haiku-instead)
- [What you do not install yourself](#what-you-do-not-install-yourself)
- [Removing it](#removing-it)

## What to install

| Tool | Use | When | Official source |
|---|---|---|---|
| Git | Gets the code; on Windows it also brings Git Bash, which some commands use | Always | https://git-scm.com/downloads |
| Docker Desktop (on Linux, Docker Engine with Compose) | Runs the services, PostgreSQL, Redis and the integration tests | Always | https://docs.docker.com/get-started/get-docker/ |
| Go 1.27.5 or later | Creates the development keys, runs the tests, runs the services directly | Always | https://go.dev/doc/install |
| Task 3.x | Runs the `task ...` commands | Always | https://taskfile.dev/docs/installation |
| Ollama | Runs the AI models on your own machine | For the default model | https://ollama.com/download |
| Node.js 22.7 or later | Tests the pages' scripts | Only to change the pages | https://nodejs.org/en/download |

With Git and Go in place, Task can be installed like this:

```bash
go install github.com/go-task/task/v3/cmd/task@latest
```

Check the versions:

```bash
git --version
docker compose version
go version
task --version
ollama --version
```

## Ollama and the models

The models run on your own machine: free, without an account or a key, and no conversation leaves it.

1. Download and install it from https://ollama.com/download. The Windows installer is about 2 GB and needs no administrator rights.
2. When it opens for the first time, choose **locally**. No sign-up is needed: an account is for Ollama's cloud models, which this project does not use.
3. Open a new terminal and run this in the project's root directory:

   ```bash
   task ollama:setup
   ```

   It downloads `qwen3.5:4b` (about 3.3 GB) and makes the model `it-agent` from it with the [Modelfile](../resources/ollama/Modelfile). Then it downloads `qwen3-embedding:0.6b` (about 640 MB), which searches the IT documents.

4. Ollama must be running when the services start. Windows starts it when you sign in; its icon is in the system tray.

`qwen3.5:4b` is not used directly, because on most machines Ollama gives it a context of 4,096 tokens by default and drops what does not fit, without any error. `it-agent` fixes the context at 32,768, and the agent limits the length of a conversation by the same number (`MODEL_CONTEXT`): when a conversation is too long the employee is asked to start a new one, and nothing is forgotten silently.

| Item | Source | License |
|---|---|---|
| Ollama | https://github.com/ollama/ollama, [notes for Windows](https://docs.ollama.com/windows) | MIT |
| Qwen 3.5 4B (Alibaba Cloud's Qwen team) | https://ollama.com/library/qwen3.5 | Apache 2.0 |
| Qwen3 Embedding 0.6B (Alibaba Cloud's Qwen team) | https://ollama.com/library/qwen3-embedding | Apache 2.0 |
| About the context length | https://docs.ollama.com/context-length | |

On Linux, Ollama accepts only connections from the machine itself by default, so containers cannot reach it. Set the environment variable `OLLAMA_HOST` so that it also listens on Docker's network interface, and keep outsiders away with a firewall.

## Upgrading from an older version

From phase 4 on, PostgreSQL's `vector` extension is needed. With a database created before that, `agent-migrate` says `permission denied to create extension "vector"`. Run these commands once; the data is kept:

```bash
task docker:infra docker:postgres:init
task ollama:setup
task docker:up
```

## Using Claude Haiku instead

The chat then needs nothing installed, and Anthropic bills by usage. Searching the IT documents still needs Ollama with `qwen3-embedding:0.6b`, because Claude has no embedding model. Without Ollama only the document search does not work.

1. Create an API key at https://platform.claude.com/settings/keys.
2. In `.env`, comment out the four `MODEL_...` lines for Ollama, uncomment the lines for Claude Haiku, and fill in the key.
3. Restart the services: `task backend:up`.

```bash
MODEL_PROVIDER=claude
MODEL_NAME=claude-haiku-5-5
MODEL_EFFORT=medium
MODEL_CONTEXT=200000
ANTHROPIC_API_KEY=your key
```

`.env` never goes into Git. For the other providers and settings see [the agent's settings](agent.md#settings).

## What you do not install yourself

Downloaded automatically the first time:

| Item | Downloaded by | Source |
|---|---|---|
| PostgreSQL 17 with pgvector | Docker | https://hub.docker.com/r/pgvector/pgvector |
| Redis 7 | Docker | https://hub.docker.com/_/redis |
| The image that builds the Go code | Docker | https://hub.docker.com/_/golang |
| The image the services run in (distroless) | Docker | https://github.com/GoogleContainerTools/distroless |
| golangci-lint | `task backend:lint` | https://github.com/golangci/golangci-lint |
| govulncheck | `task backend:vuln` | https://go.dev/doc/security/vuln/ |
| Wire | `task backend:wire` | https://github.com/google/wire |
| Go packages | Go | each service's `go.mod` |

Without Ollama and without a key, `task backend:build backend:up:fake` starts a stand-in for the model that follows fixed rules.

## Removing it

- The services and their data: `task docker:down` stops the services. The data stays in a Docker volume, which you can delete in Docker Desktop.
- The models: `ollama rm it-agent qwen3.5:4b qwen3-embedding:0.6b`
- Ollama: Settings → Apps on Windows.
