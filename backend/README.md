# Backend（M1 第一批）

Go + Gin + GORM + MySQL 8。监听 `127.0.0.1:8080`，接口前缀 `/api/v1`。

## 快速开始

```powershell
# 1. 本地 MySQL（架构师脚本，端口 3307，不碰 3306）
pwsh ../scripts/dev-mysql.ps1 init
pwsh ../scripts/dev-mysql.ps1 start

# 2. 迁移（读 migrations/*.up.sql，schema_migrations 记录版本，可重复执行）
go run ./cmd/migrate

# 3. 启动
go run ./cmd/server
```

默认配置见 `configs/config.example.yaml`；复制为 `configs/config.yaml` 可按需覆盖（已在 `.gitignore`）。
所有字段都可用环境变量覆盖：`AILENS_SERVER_PORT`、`AILENS_DB_HOST/PORT/USER/PASSWORD/NAME`、
`AILENS_AUTH_EXTENSION_TOKEN`、`AILENS_AI_*`、`AILENS_MIGRATE_*`。

开发默认：`127.0.0.1:3307/ai_lens_dev`、`root` 空密码、令牌 `dev-token`。

## AI 配置（B2-04）

真实模型通过 OpenAI 兼容接口调用，配置项为 `ai.provider`、`ai.base_url`、`ai.model`、
`ai.api_key`、`ai.timeout`（默认 `openai_compat`、`https://api.deepseek.com`、`deepseek-chat`、`60s`）。
`api_key` 建议只在运行时通过环境变量 `DEEPSEEK_API_KEY` 注入（非空时优先于 `AILENS_AI_API_KEY`
与 yaml）；只读入内存，不打印、不写日志、不落库。

- **有 key 且配置合法**：启动时注入 A2-02 真实 Pipeline（`AllowNetwork=true`），worker 发起模型调用。
- **无 key**：继续使用 Mock（`AllowNetwork=false`），不发任何外部请求。
- **key 非空但配置格式错误或技能加载失败**：不崩溃，记录不含密钥的警告并回退 Mock，`/health/ready` 保持 `degraded`。
- **key 错误**：不影响启动；调用失败按 docs/03 重试，达到 `max_attempts` 后 job 置 `failed` 并写 D-05′ 兜底片段。
- `/health/ready` 仅在 DB 可用、迁移到期望版本、AI 真实管线生效且 `worker=running` 时返回 `ready`。

## 已实现接口（第一批）

| 编号 | 方法与路径 | 状态 |
| --- | --- | --- |
| A-01 | `GET /health` | 完成，不查库 |
| A-02 | `GET /health/ready` | 完成，查 DB + 迁移版本 + AI 配置 + worker 状态；未就绪 503/50003 |
| A-03 | `POST /api/v1/conversations/sync` | 完成：幂等、seq、hash、partial、入队 |
| A-04 | `GET /api/v1/conversations` | 完成：游标分页 + summary |
| A-05 | `GET /api/v1/conversations/{id}` | 完成：sync_error、latest_job、question_ids |
| A-06 | `GET /api/v1/conversations/{id}/messages` | 完成：after_seq / before_seq |

其余接口按 docs/03 在后续批次实现。错误码全表见 `internal/pkg/apperr/error.go`。

## 目录

```
cmd/server              启动（config → db → router）
cmd/migrate             只跑迁移并核对 12 表 + 种子
internal/config         yaml + env 覆盖 + 启动校验
internal/api             router / middleware / handler / dto / response
internal/service         sync（A-03）、conversation（A-04~06）、job（入队）
internal/repository      只有这一层写 SQL
internal/model           12 张表 GORM 映射 + 枚举（无物理外键）
internal/migrate         迁移执行器（按文件名升序、幂等、校验和）
internal/pkg             apperr / textnorm / hashx / jsonx / pagination / reqid
migrations               由系统架构师维护
```

## A-03 关键实现口径

- `content_hash = sha256(NFKC + 换行/行尾空白规范化后的正文)`，服务端计算。
- `dedupe_key`：有 `platform_message_id` 时 `pm:<id>`；否则 `h:<hash>:<同批序号>`。
- `seq_no`：锁会话行（`SELECT ... FOR UPDATE`）后从 `max_seq_no + 1` 分配，编辑/重生成不改 seq。
- 唯一键冲突：整事务重试一次，仍冲突返回 `30011`。
- `Idempotency-Key`：canonical JSON 的 sha256；24h 内同键同体重放、同键异体 `30010`、处理中 `30015`。
- 单条 >64KB：该条 `rejected + 10004`，其余正常落库，`sync_state=partial`。
- 入队：插入消息数 >0 时在同一事务写 `split_jobs`，`uk_job_range` 保证同区间幂等。

## 测试

```powershell
go build ./...
go vet ./...
go test ./...
```

仓库层的 `TestRepoCRUD` 会连 3307；库不可用时明确 skip。
