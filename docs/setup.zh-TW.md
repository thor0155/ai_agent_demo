# 安裝說明

[English](setup.md) | 繁體中文

這裡列出執行這個專案要安裝的工具、用途與官方出處。請只從下列官方網址下載。

- [要安裝什麼](#要安裝什麼)
- [Ollama 與模型](#ollama-與模型)
- [從舊版本升級](#從舊版本升級)
- [改用 Claude Haiku](#改用-claude-haiku)
- [不需要自己安裝的部分](#不需要自己安裝的部分)
- [移除](#移除)

## 要安裝什麼

| 工具 | 用途 | 何時需要 | 官方出處 |
|---|---|---|---|
| Git | 取得程式碼；在 Windows 上也提供部分指令用到的 Git Bash | 一定要 | https://git-scm.com/downloads |
| Docker Desktop（Linux 可用 Docker Engine 加 Compose） | 執行服務、PostgreSQL、Redis 與整合測試 | 一定要 | https://docs.docker.com/get-started/get-docker/ |
| Go 1.27.5 以上 | 產生開發用的金鑰、測試、直接執行服務 | 一定要 | https://go.dev/doc/install |
| Task 3.x | 執行 `task ...` 指令 | 一定要 | https://taskfile.dev/docs/installation |
| Ollama | 在自己的電腦上執行 AI 模型 | 使用預設模型時 | https://ollama.com/download |
| Node.js 22.7 以上 | 測試網頁的腳本 | 只有修改網頁時 | https://nodejs.org/en/download |

裝好 Git、Go 之後，Task 可以直接這樣裝：

```bash
go install github.com/go-task/task/v3/cmd/task@latest
```

確認版本：

```bash
git --version
docker compose version
go version
task --version
ollama --version
```

## Ollama 與模型

模型在自己的電腦上執行：免費、不需要帳號或金鑰，對話也不會送到外面。

1. 從 https://ollama.com/download 下載並安裝。Windows 安裝檔約 2 GB，不需要系統管理員權限。
2. 第一次開啟時選 **locally**，不需要註冊。註冊是為了使用 Ollama 的雲端模型，這個專案用不到。
3. 重新開啟終端機，在專案根目錄執行：

   ```bash
   task ollama:setup
   ```

   這會下載 `qwen3.5:4b`（約 3.3 GB），再依 [Modelfile](../resources/ollama/Modelfile) 建立名為 `it-agent` 的模型。接著下載 `qwen3-embedding:0.6b`（約 640 MB），用來搜尋 IT 文件。

4. 啟動服務時 Ollama 必須正在執行。Windows 會在登入時自動啟動它，圖示在右下角的系統列。

不直接使用 `qwen3.5:4b`，是因為 Ollama 在多數電腦上預設只給 4,096 個 token 的上下文，超過的部分會被捨棄，而且沒有任何錯誤訊息。`it-agent` 把它固定為 32,768，agent 也依這個數字（`MODEL_CONTEXT`）限制對話長度：對話太長時會請員工開新對話，不會默默忘記前文。

| 項目 | 出處 | 授權 |
|---|---|---|
| Ollama | https://github.com/ollama/ollama ，[Windows 說明](https://docs.ollama.com/windows) | MIT |
| Qwen 3.5 4B（阿里雲 Qwen 團隊） | https://ollama.com/library/qwen3.5 | Apache 2.0 |
| Qwen3 Embedding 0.6B（阿里雲 Qwen 團隊） | https://ollama.com/library/qwen3-embedding | Apache 2.0 |
| 上下文長度的說明 | https://docs.ollama.com/context-length | |

在 Linux 上，Ollama 預設只接受本機的連線，容器連不到。要用環境變數 `OLLAMA_HOST` 讓它也在 Docker 的網路介面上接受連線，並用防火牆擋住外部。

## 從舊版本升級

第 4 步開始需要 PostgreSQL 的 `vector` 擴充套件。如果資料庫是更早之前建立的，`agent-migrate` 會顯示 `permission denied to create extension "vector"`。執行一次下面的指令就好，原本的資料會保留：

```bash
task docker:infra docker:postgres:init
task ollama:setup
task docker:up
```

## 改用 Claude Haiku

對話不需要安裝任何東西，費用由 Anthropic 依用量計算。搜尋 IT 文件仍然需要 Ollama 與 `qwen3-embedding:0.6b`，因為 Claude 沒有提供向量模型。沒有 Ollama 時，只有文件搜尋不能用。

1. 在 https://platform.claude.com/settings/keys 建立 API key。
2. 在 `.env` 中，把 Ollama 的四行 `MODEL_...` 加上註解，取消 Claude Haiku 那幾行的註解，並填入 key。
3. 重新啟動服務：`task backend:up`。

```bash
MODEL_PROVIDER=claude
MODEL_NAME=claude-haiku-5-5
MODEL_EFFORT=medium
MODEL_CONTEXT=200000
ANTHROPIC_API_KEY=你的 key
```

`.env` 不會進入 Git。其他供應商與設定見 [Agent 的設定](agent.zh-TW.md#設定)。

## 不需要自己安裝的部分

第一次執行時會自動下載：

| 項目 | 由誰下載 | 出處 |
|---|---|---|
| PostgreSQL 17 加 pgvector | Docker | https://hub.docker.com/r/pgvector/pgvector |
| Redis 7 | Docker | https://hub.docker.com/_/redis |
| Go 的建置映像 | Docker | https://hub.docker.com/_/golang |
| 服務的執行映像（distroless） | Docker | https://github.com/GoogleContainerTools/distroless |
| golangci-lint | `task backend:lint` | https://github.com/golangci/golangci-lint |
| govulncheck | `task backend:vuln` | https://go.dev/doc/security/vuln/ |
| Wire | `task backend:wire` | https://github.com/google/wire |
| Go 套件 | Go | 各服務的 `go.mod` |

如果不想安裝 Ollama，也沒有金鑰，可以用 `task backend:build backend:up:fake` 啟動固定規則的假模型。

## 移除

- 服務與資料：`task docker:down` 停止服務。資料留在 Docker 的 volume，可以在 Docker Desktop 中刪除。
- 模型：`ollama rm it-agent qwen3.5:4b qwen3-embedding:0.6b`
- Ollama：Windows 的「設定 → 應用程式」。
