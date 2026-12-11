# UpgradeServer 部署方案

本文是升级系统服务端的完整部署与运营方案，逐部分说明设计决策、部署拓扑、数据模型、灰度与回滚、统计口径、安全与验证明细。面向对象：后端部署 / 运维 / 需要对接统计的同事。

---

## 1. 背景与目标

现有升级链路只有客户端（`DuilibCommon/Upgrade` 的 `Upgrade.dll`），且客户端契约残缺：检查请求只带 `channel/v/arch`，没有设备标识与 product；没有升级完成回执。要满足：

1. **高可用**：无状态、可水平扩展、带健康探针、优雅下线；
2. **统计升级数量**：检查量 / 下发量 / 下载量 / 已升级量的转化漏斗；
3. **记录已升级用户信息**：谁（device_id）、从哪个版本、升到哪个版本、什么时候，供后续 BI 统计；
4. **统一客户端/服务端检查升级逻辑**：一套协议、一端改动四端共享（见 `DuilibCommon/Upgrade` 方案）。

服务端负责「清单分发 + 回执 + 统计」，**二进制安装包走对象存储/CDN**，服务端不下发大文件，天然低负载、可水平扩展。

---

## 2. 总体架构

```
                        ┌────────────────────────────────────────────────┐
                        │                负载均衡 (LB/nginx)             │
                        │         /healthz /readyz 摘除不健康副本          │
                        └───────────────┬────────────────────────────────┘
                                        │ HTTP
              ┌─────────────────────────┼─────────────────────────┐
              ▼                         ▼                         ▼
   ┌──────────────────┐      ┌──────────────────┐      ┌──────────────────┐
   │ upgrade-server   │      │ upgrade-server   │      │ upgrade-server   │   ← 无状态，任意副本可服务
   │   (Go, pgxpool)  │      │   (Go, pgxpool)  │      │   (Go, pgxpool)  │
   └────────┬─────────┘      └────────┬─────────┘      └────────┬─────────┘
            └─────────────────────────┼─────────────────────────┘
                                      ▼
                        ┌──────────────────────────┐
                        │   PostgreSQL（托管/主备）    │   ← 唯一有状态组件
                        │ releases / devices / events│
                        └──────────────────────────┘
                                      ▲
                        ┌─────────────┴─────────────┐
                        │ 对象存储/CDN（安装包托管） │   ← manifest.url 直指这里
                        └───────────────────────────┘
```

- 客户端（`Upgrade.dll` 宿主：IDPhoto / MyScreenshot / LocalSearch_ / PicViewer）只请求服务端 HTTP 接口；下载安装包时直接访问 `manifest.url` 指向的 CDN，不经过服务端。
- 服务端任意副本可服务（状态全在 PG），挂一台不影响其余副本。
- LB 用 `/healthz`（活体）+ `/readyz`（PG 探活）做探针，PG 不可达时 `/readyz` 返回 503，LB 摘除该副本，避免把流量打到“活的进程、死的后端”。

---

## 3. 统一协议（服务端 ↔ 客户端权威契约）

### 3.1 检查请求

```
GET /api/v1/manifest?channel={channel}&v={current}&arch={x86|x64}&did={device_id}&product={product}
Header:
  User-Agent: Upgrade/{client}/1.0
  X-Forwarded-For / X-Real-IP: （由反向代理注入）
```

| 参数 | 必填 | 说明 |
|---|---|---|
| `channel` | 否 | 渠道，缺省 `stable`；服务端用 `channel IN (值,'*')` 匹配 |
| `v` | 否 | 当前客户端版本（来自 FILEVERSION 的 `a.b.c.d`） |
| `arch` | 否 | `x86` / `x64`，服务端用 `arch IN (值,'*')` 匹配 |
| `did` | 是（灰度需要） | 设备持久化 UUID；缺省时无更新灰度会 fail-closed（见 §7） |
| `product` | 否 | 缺省回退到 `User-Agent` 里的 client 名，再缺省 `app` |

### 3.2 Manifest 响应

```json
{
  "version":"2.0.0.0","strategy":"force",
  "url":"https://cdn.example.com/IDPhoto-setup-2.0.0.0.exe",
  "sha256":"64hex","size":123456,
  "channel":"stable","min_version":"1.0.0.0",
  "changelog_cn":"","changelog_en":"","notes_url":""
}
```

- `strategy` 取值 `none | prompt | force | silent`（注意客户端字符串是 **`force`**）。
- 无更新 → `200 + {"version":"<echo current>","strategy":"none",...}`，客户端 `Decide` 静默判 none，不告警、不重试。

### 3.3 签名（fail-closed）

签名是**强制项**（缺私钥服务端拒绝启动）。采用**分离签名**：对原始 JSON 字节做 ECDSA P-256 签名，通过响应头携带，不塞进 JSON：

```
X-Upgrade-Signature: <128-hex = r||s，各 32 字节>
X-Upgrade-Key-Id:    upgrade-signing-2026
```

- 选 `r‖s` hex 而非 DER/ASN.1，是为了让 Windows 客户端的 CNG `BCryptVerifySignature` 免序列化直接校验（P-256 签名即 64 字节 `r‖s`）。
- 签名覆盖**原始响应体字节**（客户端先取字节、再 `ParseManifest`、再验签）：跨语言没有字段排序/序列化规范问题。
- 客户端 `Decide` 前验签，缺失/失败按「无更新」处理；`key_id` 用于未来密钥轮换时选择客户端内置对应公钥。
- 公钥 X/Y（各 32 字节 hex）由 `cmd/upgrade-keygen` 打印，硬编码进 `DuilibCommon/Upgrade` 客户端（Part B）。

### 3.4 回执（幂等）

```
POST /api/v1/report
Content-Type: application/json
{"device_id":"...","product":"IDPhoto","channel":"stable","arch":"x64",
 "phase":"installed|download","old_version":"1.0.0.0","new_version":"2.0.0.0"}
```

- `phase=installed` 是权威“已升级用户”口径（版本前进后、下次启动上报）；`phase=download` 是可选漏斗指标（下载校验完成、启动安装器前）。
- `device_id` 与 `new_version` 必填，否则 400。
- 服务端对 `(device_id, new_version)` 幂等去重（DB 唯一索引 + `ON CONFLICT DO NOTHING`），重复上报返回 `{"ok":true,"dup":true}` 不重复计数。

---

## 4. 数据模型（PostgreSQL）

DDL 见 `internal/store/schema.sql`（权威副本，服务启动时自动幂等应用；`migrations/0001_init.sql` 是 `psql -f` 的镜像）。

### 4.1 `releases` —— 版本目录

```sql
releases(
  id BIGSERIAL PK,
  product, channel, arch, version,
  strategy TEXT,            -- none|prompt|force|silent
  url TEXT, sha256 TEXT, size BIGINT,
  min_version TEXT, changelog_cn TEXT, changelog_en TEXT, notes_url TEXT,
  rollout INT DEFAULT 100,  -- 灰度百分比
  active BOOL DEFAULT TRUE, -- 撤下版本 = 置 false，而非删行（可回滚）
  created_at TIMESTAMPTZ,
  UNIQUE(product, channel, arch, version)
);
```

- `active=false` 用于**回滚/下线**：保留记录、停止下发，需要时可瞬间 `active=true` 恢复。
- `arch='*'` / `channel='*'` 是通配行，可“一版多架构/多渠道”。

### 4.2 `devices` —— 设备档案

```sql
devices(
  device_id TEXT PK,       -- 客户端持久化 UUID（脱敏，不含硬件指纹）
  product, channel, arch,
  last_version TEXT,       -- 最近一次上报的版本
  ip TEXT, user_agent TEXT,
  first_seen, last_seen TIMESTAMPTZ
);
```

- 是「已升级用户信息」的主体：一台设备一行，`last_version` 追踪其版本推进轨迹。
- 只存 `device_id` 与网络元数据，**不存任何硬件指纹/IMEI/账号**，符合最小化原则。

### 4.3 `events` —— 漏斗事件

```sql
events(
  id BIGSERIAL PK,
  ts TIMESTAMPTZ,
  device_id, product, channel, arch,
  kind TEXT,               -- check|update_served|download|installed
  current_version TEXT, target_version TEXT,
  ip TEXT, user_agent TEXT
);
```

- 每个检查/下发/下载/安装各写一行，天然支持漏斗与时间序列统计。
- **幂等**：`CREATE UNIQUE INDEX ... ON events(device_id, target_version) WHERE kind='installed'` —— 同一设备同一目标版本只记一条 `installed`，保证「已升级用户数」口径精确。

索引：`events(ts)`、`events(device_id)`、`events(kind,ts)`、`releases(product,channel,arch)`。

### 4.4 统计口径

| 指标 | 定义 | 查询 |
|---|---|---|
| 检查量 `checks` | `count(*) where kind='check'` | 越宽越高频（interval 每 N 秒一次） |
| 下发量 `updates_served` | `count(*) where kind='update_served'` | 命中更新的检查 |
| 下载量 `downloads` | `count(*) where kind='download'` | 开始下载 |
| 已升级用户数 `installs` | `count(distinct device_id) where kind='installed'` | 权威「已升级人数」 |

漏斗：`check → update_served → download → installed`；分版本分布按 `target_version` 聚合。后续 BI 可直接连 PG，或走 `/api/v1/stats/summary`。

---

## 5. 代码结构（Go 包职责）

| 包 | 职责 | 备注 |
|---|---|---|
| `cmd/upgrade-server` | main：加载配置、建 store/signer、`http.Server`、SIGINT/SIGTERM 优雅下线 | 签名 fail-closed |
| `cmd/upgrade-keygen` | 生成 P-256 密钥对，打印私钥 PEM 与公钥 X/Y hex | 一次性运维工具 |
| `internal/config` | 环境变量 → 配置结构 | 纯函数、可测 |
| `internal/store` | `Store` 接口 + 两个实现 | `memory`（stdlib，测试/冒烟）、`postgres`（pgx，`-tags postgres`） |
| `internal/upgrade` | 版本比较、catalog 选择、rollout、签名、领域类型 | 纯逻辑，覆盖单元测试 |
| `internal/httpapi` | manifest/report/stats/health 端点 + 中间件 | 与 store/signer 解耦 |

`Store` 接口刻意抽象，两个实现可互换：`go test ./...` 用 memory 全程离线；生产用 postgres。默认构建（不带 tag）是纯 stdlib——这也是「本地无库、无网络即可全量自测」的关键。

---

## 6. 高可用设计

1. **无状态**：服务的全部可变状态在 PG，进程内不持有会话/内存缓存。任意副本可响应任意请求，LB 轮询/最少连接均可。
2. **连接池**：pgxpool（`MaxConns=20`、`MinConns=1`），避免每请求新建连接；池化在副本内、跨副本由 PG 自身承载。
3. **超时与取消**：所有 handler 用 `r.Context()` 传导取消；`OpenPostgres` 起连 10s 超时；`/readyz` 探活 2s 超时；`http.Server` 设 `ReadHeaderTimeout=5s`、`IdleTimeout=60s`，防慢客户端拖垮连接。
4. **优雅下线**：`SIGTERM` → `srv.Shutdown(ctx)`，10s 内 drain 在途请求再退出，滚动发布不丢请求。
5. **探针语义分离**：`/healthz` 只看进程活着（活体）；`/readyz` 还探活 PG（就绪）。LB 只把 `/readyz` 失败摘除，避免 PG 抖动时活体副本被误杀。
6. **fail-closed / fail-open 边界清晰**：
   - **签名**：fail-closed（缺私钥拒绝启动、验签失败按无更新）。
   - **统计写入**：fail-open（写事件/设备失败只记日志，不阻塞 manifest 响应——可用性优先，统计可牺牲一点）。
   - **清単查询**：PG 不可达返回 503，客户端按「无更新」处理并下一个 interval 重试。
7. **背压**：回执与统计的前置 LB 层应按来源限流（见 §11），服务本身不内置限流（无状态、水平扩展靠副本数）。

---

## 7. 灰度 rollout

- `releases.rollout` 是 0–100 的百分比；对每个 `(device_id, version)` 用 FNV-1a 哈希取 `%100`，落在 `[0, rollout)` 内的设备才会拿到该版本。
- **确定性**：同一设备同一版本，每次请求、任意副本、任意时间点都得出同一结论，直到改百分比；这是灰度稳定、可解释的前提。
- **语意**：
  - `rollout=100`：全量。
  - `rollout=0`：不发。
  - `did` 为空且 `0<rollout<100`：无法分桶 → **fail-closed（不发）**——匿名客户端拿不到灰度版本，只拿全量版本。
- 用法：发新版本置 `rollout=1 → 10 → 50 → 100` 逐步放量，观察 `events` 漏斗与错误率再放大；回滚只需 `active=false` 或 `rollout=0`。

---

## 8. 签名与密钥管理

| 步骤 | 命令/位置 |
|---|---|
| 生成 | `go run ./cmd/upgrade-keygen > keys/dev-ecdsa.pem`（打印 `PUB_X/PUB_Y`） |
| 私钥存放 | 生产进 KMS/Vault/env secret，挂载进容器；**绝不入库、绝不进镜像**（`keys/*.pem` 已 gitignore） |
| 公钥分发 | `PUB_X/PUB_Y` hex 硬编码进 `DuilibCommon/Upgrade` 客户端（Part B） |
| 轮换 | 换 `ECDSA_KEY_ID` → 客户端加白名单 → 待旧版本全部退出后再删旧公钥 |

- 私钥缺失/不可读：**拒绝启动**（fail-closed），不会静默降级为不签名。
- 算法：ECDSA P-256，SHA-256 摘要，签名 `r‖s`（`r.FillBytes(32)‖s.FillBytes(32)`）→ 128 字符 hex。

---

## 9. 部署拓扑

### 9.1 本地一键（docker-compose）

`docker-compose.yml`：`db`（postgres:16-alpine，`pgdata` 卷）+ `app`（构建本镜像，`depends_on: db healthy`，`./keys` 只读挂载）。前置：`go run ./cmd/upgrade-keygen > keys/dev-ecdsa.pem`。

### 9.2 生产（多副本 + LB + 托管 PG + CDN）

```text
nginx/gateway ──► upgrade-server ×N（Deployment，HPA 按 CPU）
                     │  DATABASE_URL=postgres://…（托管 PG / 云数据库，主备+自动故障切换）
                     │  ECDSA_KEY_FILE=/secrets/ecdsa.pem（secret 挂载）
manifffest.url ──► 对象存储 + CDN（安装包）
```

部署清单：

1. **镜像**：`docker build`，`ENTRYPOINT ["upgrade-server"]`，容器内非 root（`USER app`）。
2. **多副本**：至少 2 副本跨 AZ；`LISTEN_ADDR=:8080`。
3. **LB 探针**：`/healthz`（活体）、`/readyz`（就绪，摘除 PG 不可达副本）；优先走 HTTPS 终结。
4. **PG**：托管 PG（主备/自动切换）优于自建；`sslmode=require`；库/账号单独建，用最小权限账号。
5. **Secret**：`DATABASE_URL`、`ADMIN_TOKEN`、私钥全部走 secret 管理，不进环境清单明文提交。
6. **监控**：结构化日志（slog 文本/JSON）收集到集中日志；黄金指标：请求延迟、错误率、`/readyz` 失败、PG 连接池水位、漏斗计数。
7. **CDN**：`releases.url` 直指对象存储/CDN；安装包 `sha256` 用于客户端校验与审计。

---

## 10. 发布新版本（运营流程）

1. 上传安装包到对象存储/CDN，计算 `sha256`、`size`。
2. `INSERT INTO releases(product, channel, arch, version, strategy, url, sha256, size, min_version, changelog_cn, changelog_en, notes_url, rollout, active) VALUES (..., rollout=1, active=true)`（`strategy` 用 `prompt|force|silent`）。
3. 观察 `/api/v1/stats/summary` 的下发量、下载量，确认无误后逐步 `UPDATE releases SET rollout=10/50/100 WHERE id=...`。
4. 出问题：`UPDATE releases SET active=false WHERE id=...`（或 `rollout=0`），客户端下一轮检查即回落；修复后再抬回——**不删行**可随时恢复。

---

## 11. 统计与 BI

`/api/v1/stats/summary`（Bearer token）返回：

```json
{
  "summary": {
    "checks": 0, "updates_served": 0, "downloads": 0, "installs": 0,
    "installs_by_version": {"2.0.0.0": 0}
  },
  "recent_installs": [ {"device_id":"...","product":"IDPhoto","new_version":"2.0.0.0","first_seen":0,"last_seen":0,"ts":"..."} ]
}
```

BI 直接连 PG 使用的常用 SQL：

```sql
-- 转化漏斗
SELECT kind, count(*) FROM events GROUP BY kind;

-- 已升级用户数（精确、按设备去重）
SELECT count(DISTINCT device_id) FROM events WHERE kind='installed';

-- 分版本升级分布
SELECT target_version, count(DISTINCT device_id) FROM events WHERE kind='installed' GROUP BY target_version;

-- 某产品近 7 天升级趋势
SELECT date_trunc('day', ts), count(*) FROM events
WHERE kind='installed' AND product='IDPhoto' AND ts > now() - interval '7 days'
GROUP BY 1 ORDER BY 1;

-- 已升级用户明细（对接 CRM/后续统计）
SELECT e.device_id, e.current_version, e.target_version, e.ts, d.last_seen
FROM events e LEFT JOIN devices d USING(device_id)
WHERE e.kind='installed' ORDER BY e.ts DESC;
```

> `device_id` 是客户端生成的随机 UUID，不含硬件信息；如需与业务侧用户绑定，在宿主的接入层（Part C）做映射，避免扩展到服务端。

---

## 12. 安全清单

- **签名强制**：缺私钥拒绝启动；客户端验签 fail-closed。
- **统计端鉴权**：Bearer token；token 比较用 `subtle.ConstantTimeCompare`（防时序侧信道）；`ADMIN_TOKEN` 为空则端禁用（501）。
- **回执去重**：唯一索引防重放/重复计数；`device_id` 与 `new_version` 必填。
- **请求体上限**：回执体 `io.LimitReader` 1MB。
- **日志脱敏**：请求日志只记 `path`（不含 query），因此不会把 `did` 写进日志。
- **panic 恢复**：中间件捕获 panic 记堆栈、返回 500，不让单请求打崩进程。
- **信任边界**：`clientIP` 信任 `X-Forwarded-For`/`X-Real-IP`，**必须**只在可信反向代理后开启（否则 IP 可伪造），或改为直连 `RemoteAddr`。
- **限流**：公共接口（manifest/report）应在 LB/网关层按 IP 限流，防刷量污染统计与打满 PG。服务本身不内置（保持无状态可水平扩展）。

---

## 13. 环境变量总表

| 变量 | 必填 | 默认 | 说明 |
|---|---|---|---|
| `LISTEN_ADDR` | 否 | `:8080` | 监听地址 |
| `STORE` | 否 | `postgres` | `postgres` / `memory` |
| `DATABASE_URL` | 是（postgres） | — | pgx 连接串 |
| `ADMIN_TOKEN` | 否 | 空 | 统计端 Bearer；空 = 禁用 |
| `ECDSA_KEY_FILE` | **是** | — | P-256 私钥 PEM，缺失拒绝启动 |
| `ECDSA_KEY_ID` | 否 | `upgrade-signing-2026` | 密钥标识 |
| `SEED_RELEASES` | 否 | — | 仅 memory：启动加载 seed JSON |

---

## 14. 验证清单（本地自测证据）

已在无 PostgreSQL 环境完成（`go1.27.1 windows/amd64`）：

| 项目 | 命令 | 结果 |
|---|---|---|
| 构建 | `go build ./...` | 通过 |
| 静态检查 | `go vet ./...` | 通过 |
| Postgres 编译 | `go build -tags postgres ./...`、`go vet -tags postgres ./...`、`go test -tags postgres ./...` | 通过（pgx/v5 v5.13.0 已落库） |
| 格式化/语法 | `gofmt -l .`（含 `postgres.go`） | 全绿 |
| 单元测试 | `go test ./...` | `upgrade/store/httpapi` 全 PASS（版本比较、rollout 确定性、签名往返、回执幂等、鉴权、探针） |
| 端到端冒烟 | `STORE=memory` 起真实二进制 + curl | 见 §14.1 |

### 14.1 curl 冒烟（真实进程，非 mock）

- `GET /healthz` → `{"status":"ok"}`
- `GET /api/v1/manifest?…&v=1.0.0.0&did=dev-0001&product=IDPhoto` → 200，`strategy:"force"`，响应头含 `X-Upgrade-Signature`（128 hex）+ `X-Upgrade-Key-Id`
- 同址 `v=2.0.0.0` → 200，`strategy:"none"`
- `POST /api/v1/report`（installed）首次 → `{"ok":true,"dup":false}`；重放 → `{"dup":true}`（幂等）
- `GET /api/v1/stats/summary` 无 token → 401；带 `Bearer` → 200，`checks:2 / updates_served:1 / installs:1 / installs_by_version`
- `GET /readyz` → 200

---

## 15. 已知待办 / 风险

1. **Go 版本升至 1.25（pgx/v5）**：pgx/v5 v5.13.0 要求 `go 1.25`，`go.mod` 已相应升级，Dockerfile 基础镜像同步为 `golang:1.25-alpine`。`go.mod`/`go.sum` 已携带 pgx 及间接依赖（pgpassfile / pgservicefile / puddle/v2 / x/text / x/sync），`-tags postgres` 全量编译、vet、test 均已通过。
2. **回执 best-effort + 兜底**：客户端下次启动才上报已升级，启动即退出可能丢失；服务端已按幂等去重，必要时可从 `check` 事件的版本前进做二次推断，宁可少算不多算。
3. **VERSIONINFO 缺失**：LocalSearch_ / PicViewer 若无 VERSIONINFO 资源，`v=` 为空会拿最高版本（Part C 必补，否则误升级）。
4. **授权头前缀**：Bearer 校验已加前缀 + 恒定时比较；`ADMIN_TOKEN` 强度依赖运维（建议 ≥128bit 随机串）。
5. **灰度空 did**：匿名客户端只发全量版，灰度版不发（设计如此，见 §7）。