# UpgradeServer

檢查升級系統的服務端：為 `DuilibCommon/Upgrade`（`Upgrade.dll`）提供升級清單、安裝回執與統計，後端 PostgreSQL，Go 1.25 無狀態 HTTP 服務。

## 功能

- **檢查清單** `GET /api/v1/manifest`：按 `product / channel / arch / 当前版本 / device_id` 分發升級，命中則返回帶 ECDSA P-256 簽名的 manifest，否則 `strategy:"none"`。
- **安裝回執** `POST /api/v1/report`：`(device_id, new_version)` 冪等去重，統計已升級用戶。
- **統計** `GET /api/v1/stats/summary`：走量（check → update_served → download → installed）漏斗、分版本分佈、近 N 條已升級用戶。
- **健康探針** `/healthz`（活體）+ `/readyz`（探活 Postgres）。
- **灰度 rollout**：按 `device_id|version` 的 FNV-1a 確定性哈希做百分比放量。
- **清單簽名**：ECDSA P-256，`r‖s`（各 32 字節）hex，對原始響應體簽名（`X-Upgrade-Signature` + `X-Upgrade-Key-Id`），客戶端用內置公鑰校驗，fail-closed。

## 目錄

```
cmd/upgrade-server/   服務主程序（graceful shutdown、fail-closed 簽名、memory seed）
cmd/upgrade-keygen/   生成 P-256 密鑰對（私鑰 PEM → stdout，公鑰 X/Y hex → stderr）
internal/config/      環境變量配置
internal/store/       Store 接口 + memory（stdlib）+ postgres（pgx, -tags postgres）
internal/upgrade/     版本比較 / catalog 選擇 / rollout / 簽名 / 領域類型
internal/httpapi/     端點 + 中間件（請求日志、panic 恢復、Bearer 鑑權）
migrations/           SQL 鏡像（權威副本見 internal/store/schema.sql，啟動時自動應用）
examples/             本地冒煙的 seed 示例
docs/DEPLOYMENT.md    部署方案（詳細）
```

## 快速開始

### 1. 本地無庫冒煙（純 stdlib，無需 PostgreSQL / 無需網絡）

```sh
# 生成一把臨時簽名密鑰（不落庫，只在臨時目錄）
go run ./cmd/upgrade-keygen > "$(mktemp -d)/dev.pem" 2> /dev/null   # 記下 PUB_X/PUB_Y

go build -o bin/upgrade-server.exe ./cmd/upgrade-server
STORE=memory \
  SEED_RELEASES=examples/seed-releases.json \
  ECDSA_KEY_FILE=<上一步的 dev.pem> \
  ADMIN_TOKEN=test-token \
  ./bin/upgrade-server.exe

curl "http://127.0.0.1:8080/api/v1/manifest?channel=stable&v=1.0.0.0&arch=x64&did=dev-1&product=IDPhoto" \
     -H "User-Agent: Upgrade/IDPhoto/1.0"
```

### 2. Docker Compose（PostgreSQL）

```sh
go run ./cmd/upgrade-keygen > keys/dev-ecdsa.pem      # 密鑰不入庫（gitignored）
export ECDSA_KEY_FILE=/keys/dev-ecdsa.pem
docker compose up --build
```

## 配置（環境變量）

| 變量 | 必填 | 默認 | 說明 |
|---|---|---|---|
| `LISTEN_ADDR` | 否 | `:8080` | 監聽地址 |
| `STORE` | 否 | `postgres` | `postgres` / `memory`（冒煙用） |
| `DATABASE_URL` | 是（postgres） | — | pgx 連接串 |
| `ADMIN_TOKEN` | 否 | 空 | 保護 `/api/v1/stats/*`（空 = 端點禁用） |
| `ECDSA_KEY_FILE` | 是 | — | P-256 私鑰 PEM，**缺失即拒絕啟動（fail-closed）** |
| `ECDSA_KEY_ID` | 否 | `upgrade-signing-2026` | 告訴客戶端用哪把公鑰 |
| `SEED_RELEASES` | 否 | — | 僅 memory：啟動時加載 `[]Release` JSON |

## API

| 方法/路徑 | 用途 | 訪問 |
|---|---|---|
| `GET /healthz` | 活體探針 | 公開 |
| `GET /readyz` | 就緒探針（探活 PG） | 公開 |
| `GET /api/v1/manifest` | 檢查升級 | 公開 |
| `POST /api/v1/report` | 安裝/下載回執 | 公開 |
| `GET /api/v1/stats/summary` | 統計 | Bearer token |

## 統一協議（與客戶端對齊）

```text
GET /api/v1/manifest?channel=stable&v=<current>&arch=x64&did=<device_id>&product=IDPhoto
    User-Agent: Upgrade/{client}/1.0
→ 200 {"version":"2.0.0.0","strategy":"force","url":"...","sha256":"...","size":123,
        "channel":"stable","min_version":"1.0.0.0","changelog_cn":"","changelog_en":"","notes_url":""}
    X-Upgrade-Signature: <128-hex r||s>   X-Upgrade-Key-Id: upgrade-signing-2026

POST /api/v1/report
    {"device_id":"...","product":"IDPhoto","phase":"installed","new_version":"2.0.0.0"}
→ 200 {"ok":true,"dup":false}
```

統計口徑：`check`=檢查量；`update_served`=下發量；`download`=開始下載；`installed`=已升級（按 device 去重）。詳細見 [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md)。

## 構建 `-tags postgres`

PostgreSQL 實現放在 `internal/store/postgres.go`（`//go:build postgres`），默認構建為純 stdlib，`go test ./...` 無需網絡。`go.mod` / `go.sum` 已攜帶 `github.com/jackc/pgx/v5`，啟用：

```sh
go build -tags postgres ./cmd/upgrade-server
go test ./...          # 默認構建，始終可跑
```

## License

見各依賴；本倉庫代碼可用於內部自建服務。