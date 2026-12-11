# 雾海诸邦：SLG 经营闭环原型

当前按 **Spec-Driven Development（规范驱动开发）** 推进，正在审查玩法并逐模块细化设计。已有后端是经营测试切片；世界日历、四季、4/10 月年度收入与 Vue 前端尚未实现。正式时间 1:1 和收入月份已确认，其余未确定规则保留 TBD。

文档入口：[需求与 SDD 流程](docs/README.md) · [设计审查](docs/reviews/2026-12-11-spec-review.md) · [架构与目录](docs/architecture/OVERVIEW.md) · [MVP 计划](docs/DEVELOPMENT_PLAN.md) · [任务清单](docs/planning/TASKS.md) · [当前进度](docs/planning/PROGRESS.md)。

Go 模块化单体，参考本机 `digital-cash` 的 **Gin + GORM/MySQL + YAML** 后端框架与目录分层。只参考工程结构；代码不依赖原项目、内部 SDK、Redis、Pulsar 或公司账号。

已实现：128×128 世界、两阵营测试配置、玩家加入并原子建立首都、五资源惰性结算、建筑建造/升级、BUILD 串行队列、数据库持久化事件、指令幂等及资源流水。尚未实现前端、训练、军事、联盟、正式鉴权和运营部署。

## 开发环境

本轮验证使用 Windows、Go 1.25.12；用户开发库为 MySQL 8.4.11，独立便携测试实例为 MySQL 8.4.7。`go.mod` 固定依赖版本。运行命令时工作目录为仓库根目录。

### 当前已接入的开发库

`127.0.0.1:3308/my_clan_wars`，账号 `root`。连接信息保存在 Git 忽略的 `.local/env.ps1`，开发 token 自动生成并保存在 `.local/dev-token.txt`；密码不写进仓库配置或文档。

新克隆仓库时，先创建 `.local` 目录，将 `env/local/env.example.ps1` 复制为 `.local/env.ps1`，填写本机数据库密码，并确保 `my_clan_wars` 空库已创建，再执行下列命令。

```powershell
. .\.local\env.ps1
go run . -action migrate
go run . -action init
go run . -action serve -player-id 1
```

该数据库已执行迁移并初始化开发世界；`world_id=1`、`player_id=1`、`faction_id=1`、`city_id=1`。伐木场已通过建造和进程重启恢复验证，当前为 1 级。上面的 migrate/init 命令可以重复执行。每次打开新终端先加载 `.local/env.ps1`，再调用后文 API，即可使用同一个开发 token。

在这个 MySQL 实例上运行隔离的集成测试（不会清空 `my_clan_wars`）：

```powershell
. .\.local\env.ps1
$env:SLG_TEST_DSN=$env:SLG_DSN -replace '/my_clan_wars$', '/'
go test ./... -count=1
```

### 备用独立测试实例

```powershell
# 下载并启动仅属于本项目的便携 MySQL，不安装系统服务。
.\scripts\local-mysql.ps1 -Action Start

# 创建独立的本地开发空库；已有数据库时不要再次执行 CREATE。
& .\.local\mysql\mysql-8.4.7-winx64\bin\mysql.exe --no-defaults --protocol=TCP --host=127.0.0.1 --port=13316 -u root --execute="CREATE DATABASE slg_mvp_dev CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
$env:SLG_DSN='root@tcp(127.0.0.1:13316)/slg_mvp_dev'
go run . -action migrate
go run . -action init
```

初始化输出 `world_id`、`player_id`、`faction_id`（字符串 ID）。重复运行 `init` 不重复创建同名测试世界或同 UID 账号；世界地图种子固定为 42。`init` 只准备世界与开发账号，加入世界通过 API 完成。

本项目便携实例使用 **127.0.0.1:13316**，关闭 MySQL X Plugin；仅用于本机测试，root 空口令。工具、数据、日志位于被忽略的 `.local/`。它与 3308 开发库独立，可用 `-Action Status` 检查、`-Action Stop` 停止该便携实例；停止不删除数据。

## 运行与试玩 API

```powershell
# 加载当前本机数据库和持久化的开发 token。
. .\.local\env.ps1
go run . -action serve -player-id 1
```

把 `1` 替换为初始化输出的玩家 ID。在同一环境中的另一个终端调用（需将同一个 token 传入该终端）：

```powershell
$headers=@{Authorization="Bearer $env:SLG_DEV_TOKEN"}
$base='http://127.0.0.1:8081/api/v1/worlds/1'
$joined=Invoke-RestMethod -Method Post -Uri "$base/join" -Headers $headers -ContentType 'application/json' -Body '{"faction_id":"1","name":"我的首都"}'
$cityId=$joined.data.city_id
$city=Invoke-RestMethod -Uri "$base/cities/$cityId" -Headers $headers
$lumber=$city.data.buildings | Where-Object code -eq 'lumber'
$payload=@{building_id=$lumber.id;request_id='build-lumber-001'} | ConvertTo-Json
Invoke-RestMethod -Method Post -Uri "$base/cities/$cityId/upgrades" -Headers $headers -ContentType 'application/json' -Body $payload
Start-Sleep -Seconds 11
Invoke-RestMethod -Uri "$base/cities/$cityId" -Headers $headers
```

世界和阵营 ID 同样替换为初始化输出值。首次伐木场建造需 5 秒，完成后木材开始产出；再使用新的 `request_id` 升级，验证更高产率。相同 key、相同参数返回原始订单快照；换参数返回 409。旧响应中的 `status=0` 不会随着订单完成而变化，当前状态通过城镇查询获取。

| API | 用途 |
| --- | --- |
| `GET /healthCheck` | 数据库健康检查 |
| `POST /api/v1/worlds/:world/join` | 当前开发玩家加入世界并创建首都 |
| `GET /api/v1/worlds/:world/cities/:city` | 私有资源预估、建筑与订单 |
| `POST /api/v1/worlds/:world/cities/:city/upgrades` | 建造或升级，参数见示例 |

响应格式参考 `digital-cash`：`{code,msg,data}`，同时使用相应 HTTP 状态码。ID 和微单位金额为 JSON 字符串；1 单位资源 = 1000000 微单位。请求不能指定玩家身份，token 只绑定启动时的 `-player-id`；服务强制监听 loopback。这个机制用于本机试玩，不是正式账号系统。

`resources` 为 `estimated_at` 时刻的只读预估，不持久化余额和流水。若存在未处理的到期事件，预估最多到世界队头事件时间，并返回 `pending_events=true`，等待 Worker 或新命令先补算。每次查询不会扫描或更新所有城镇。

## 测试与构建

```powershell
# 单元与 HTTP 边界测试；MySQL 测试明确跳过。
.\scripts\test.ps1

# 启动项目本地 MySQL，每个测试创建自己的 slg_test_<随机值> 空库，结束后删除该临时库。
.\scripts\test.ps1 -Integration

# 也可自行指定本机测试 MySQL；DSN 不能带库名。
$env:SLG_TEST_DSN='root@tcp(127.0.0.1:13316)/'
go test ./... -count=1
go vet ./...
go build ./...
```

脚本报告实际通过/失败/跳过数，JSON 原始结果写 `.local/test-results.jsonl`。测试不使用 SQLite。MySQL 测试包含事务故障注入、并发指令/Worker、首都唯一、跨世界、幂等冲突、离线分段产出、封顶流水、持久化恢复、同秒优先级/ID 顺序、失败队头、退避、积压与暂停恢复。

## 目录与事务边界

| 位置 | 职责 |
| --- | --- |
| `main.go`, `config/`, `env/local/` | 启动、配置、优雅停机 |
| `controllers/`, `forms/`, `responses/` | Gin 路由、身份及输入、统一响应 |
| `services/` | 世界、经营指令、调度与业务事务 |
| `models/` | 数据结构、资源纯计算及事务内余额/流水 SQL |
| `settings/` | GORM/MySQL 连接、固定会话参数、版本迁移 |
| `migrations/` | 保留原始 DDL 的第一版迁移 |
| `scripts/` | Windows 本地数据库与检查脚本 |

GORM 初始化 MySQL 及连接池；经营事务使用这个池的 `database/sql` 显式 SQL，便于核对 `FOR UPDATE` 与原子边界。未使用 AutoMigrate。所有世界指令和事件先锁世界行；事件每个独立事务，按 `(due_at, priority, id)` 执行；命令最多同步补算 64 个事件，积压或队头退避返回可重试错误。成功命令与事件推进逻辑水位，同秒事件优先于新命令。查询采用 MySQL 一致性只读事务。

余额、资源流水、订单、完成事件及幂等响应在一个事务提交。资源生产按每次产率变化的逻辑时间分段；巨大理论产量通过安全比较封顶，保留微单位小数。生产溢出部分不记流水。当前只缓存成功命令；稳定拒绝和临时错误均不写幂等结果，允许修正或稍后重试。

事件失败先回滚业务，再单独取得世界锁记录重试元数据。退避 1 秒，连续 3 次业务处理失败后标记 `status=2`，阻塞该世界后续逻辑；不通过 `retry_after` 或 `SKIP LOCKED` 跳过队头。排查后如需修复，在停写的本地测试库中检查订单与配置，锁世界行后重置队头状态及退避，再启动 Worker；本轮不提供自动跳过/删除事件功能。

维护暂停（世界 status=2）停止命令和 Worker，墙钟继续；恢复运行后补算。`end_at` 到达拒绝新命令，运行状态世界中已经创建的建筑事件仍补算；手动将世界标记结束（status=3）则 Worker 停止。这里只定义经营切片行为，完整赛季政策待后续确认。

## 测试数值与后续范围

测试规则 `dev-economy-v1` 发布后不修改；当前初始化只支持这套规则。两个阵营、8 类建筑、最高 3 级；首都城堡 1 级，其他建筑 0 级，初始每项资源 200、容量 1000。生产建筑第 N 级产率为 `N*10000` 微单位/秒，建造用时 `N*5` 秒。仓库/粮仓容量为 `1000+N*500`，成本在 `SeedDev` 中明确生成。世界倍率只接受 1.00；地形为按种子生成的占位规则，资源加成为空。

分阶段计划见 [DEVELOPMENT_PLAN.md](docs/DEVELOPMENT_PLAN.md)，本轮实测记录见 [VALIDATION.md](docs/VALIDATION.md)。不把测试数值当作正式玩法平衡，不扩展军事、联盟或外部服务。
