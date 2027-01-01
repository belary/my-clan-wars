# 雾海诸邦：SLG 经营闭环原型

**主线基线**　`main` 已合入 W07～W09 与 G08 验收版，当前需要 MySQL 迁移 1–22。行军 M16 和[城市 Actor S1～S12](docs/plans/2026-12-27-march-settlement-implementation.md#checks)核心验收 12/12。Actor 专项已结束，原[验收记录](docs/VALIDATION.md#actor-results)保留。真实两机、网络分区和长稳列入上线前核对。

**当前游戏功能开发**　唯一活跃分支为 `feat/w07-world-features-integration`。世界通知与百科 W07～W09 已验收，整体 8/8。[站内战果提醒](docs/VALIDATION.md#battle-notifications)已完成，核心验收 4/4。新战斗在「行军与战报」旁显示我方战果或未读数，点击查看。见[试玩与接手](docs/handoffs/2026-12-27-world-features.md#w07-play)及[办公室工作树交接](docs/handoffs/2026-12-30-office.md#office-worktrees)。

**[战争决策与地图玩法](docs/DEVELOPMENT_PLAN.md#gameplay) · 6/6**　[G01 敌军来袭预警](docs/VALIDATION.md#g01)已完成。打开城镇或地图即可看到来袭队数、最近一队的来源和倒计时，点击「查看来袭」或「查看驻军」应对。[G02 新手保护与连续攻击限制](docs/VALIDATION.md#g02)已完成。建城后保护 24 小时，向其他玩家成功发兵即解除自身保护。同一攻击方需在上次交战满 2 小时后才能再次攻打同一城。[G04 中立营地与野怪](docs/plans/2026-12-28-g04-neutral-camps.md)已完成，可在保护期内单人讨伐并带战利品归队。见[独立库试玩](docs/STARTUP_AND_UPGRADE.md#g04-play)和[四项核心验收](docs/VALIDATION.md#g04)。[G03 侦察](docs/plans/2026-12-29-g03-scouting.md)已完成。每城默认 3 支侦察队和 5 支攻击队，两项[额度可独立配置](docs/STARTUP_AND_UPGRADE.md#g03-play)。

**多兵种与采集**　[G05 普通攻击与袭掠](docs/VALIDATION.md#g05)已验收 4/4，单人营地和玩家城均可从地图或侦察情报出征。见[试玩方法](docs/STARTUP_AND_UPGRADE.md#g05-play)。[G06 多兵种与克制](docs/plans/2026-12-29-g06-troop-types-and-counters.md)实施 4/4，[B1～B5 通过](docs/VALIDATION.md#g06-4)，覆盖轻骑训练、分队、克制、混合驻军战报及真实 v19 → v20 迁移。见[多兵种试玩步骤](docs/STARTUP_AND_UPGRADE.md#g06-play)。[G07 资源点与采集详细设计及实施计划](docs/plans/2026-12-30-g07-resource-points-and-gathering.md)实施 4/4，[C1～C4 通过](docs/VALIDATION.md#g07-4)。从地图选择个人资源点，派一支步兵或轻骑队，归队后从行军列表查看实收和溢出。见[采集试玩步骤](docs/STARTUP_AND_UPGRADE.md#g07-play)。[G08 雾海探索](docs/plans/2026-12-30-g08-fog-exploration.md)实施 3/3，[D1～D3 通过](docs/VALIDATION.md#g08)。从首都地图上的雾海信号发现幽灵商船，回收或离开一次。见[探索试玩步骤](docs/STARTUP_AND_UPGRADE.md#g08-play)。

**城市治理**　[G09 设计与验收](docs/plans/2026-12-30-g09-city-governance.md) · [独立库试玩](docs/STARTUP_AND_UPGRADE.md#g09-play)。商业提高建材自然产出，军事缩短新训练耗时。每城选择一项，等待 1 游戏小时后免费切换，已开放消费的世界可付 1 枚金币提前切换。

**联盟协同与战略城协防**　G16 核心验收 4/4，验收时使用 MySQL v30。盟友在联盟面板约定两波抵达，分别确认混编出征。占领战略城后可派驻协防及发送市场补给。[G16 实测](docs/VALIDATION.md#g16) · [试玩与升级](docs/STARTUP_AND_UPGRADE.md#g16-play)

**首都调兵与分城常驻**　G17 核心验收 4/4，使用 MySQL v31。首都可调步兵与轻骑到本人分城，成功入驻时切换供粮城市。[G17 实测](docs/VALIDATION.md#g17) · [升级与试玩](docs/STARTUP_AND_UPGRADE.md#g17-play)

**双城预警与联盟求援**　G18 核心验收 4/4。可在任一城看本人来袭，向盟友分享指定波次。冻结新玩法，进入个人学习和赛季试玩。 [G18 实测](docs/VALIDATION.md#g18) · [升级与求援](docs/STARTUP_AND_UPGRADE.md#g18-play)

**联盟与援军**　G10 开发版 v24，核心验收 4/4。两人结盟，全盟同时派驻一队。派出城按出发人数供粮到归队，盟友可遣返，驻防满两游戏小时自动返程。[G10 试玩](docs/STARTUP_AND_UPGRADE.md#g10-play) · [设计与验收](docs/plans/2026-12-30-g10-alliance-and-reinforcements.md)

**攻城占领**　G12 开发版 v26，核心验收 4/4。每个世界的第一座分城成为争夺城，允许多方出兵，同城按抵达顺序逐场结算。[G12 试玩](docs/STARTUP_AND_UPGRADE.md#g12-play) · [设计与验收](docs/plans/2026-12-31-g12-siege-and-world-objective.md)

**拓荒与分城**　G11 历史验收版本为 v25。首都行宫 1 级解锁，四资源各 300 派队。抵达空草地后建立分城，两城各自经营和计算派队额度。[G11 试玩](docs/STARTUP_AND_UPGRADE.md#g11-play) · [设计与验收](docs/plans/2026-12-31-g11-settlement-and-second-city.md)

**首次启动或换机**　当前功能分支使用独立 v32 库。按启动与升级手册核对试玩素材、版本和存档。原 v16、v19 存档继续使用对应构建。[启动与升级手册](docs/STARTUP_AND_UPGRADE.md)

数据库关系图随功能交付更新，按模块展示世界、城市、结算、联盟与赛季等关联。 [数据库关系图](docs/DATABASE_RELATIONSHIPS.md)

**城市读取** · [2026-12-21 方案 C 分步实施与验收](docs/plans/2026-12-21-redis-city-consistency-c.md#checks) 记录四资源城市状态与订单分页。已接入默认关闭的城市 Redis 缓存，仅供独立实例验证，原有 Worker 扫描协调开关独立。[前四项读取优化](docs/plans/2026-12-21-read-optimization.md)保留原始数据。以下交接保留当时的记录。

**2026-12-26 · [多城攻守专项](docs/plans/2026-12-25-march-concurrency.md#checks)完成 6/6。** [故障恢复](docs/plans/2026-12-26-hc05-results.md)与[关键档位复验](docs/plans/2026-12-26-hc06-results.md)通过。已测单机同秒 100 路，热点 API 仍可能返回积压。队列深度默认 8，32 仅供测试。

**优化前基线** · [多城攻防热点优化方案](docs/plans/2026-12-26-march-hotspot.md)和[实施清单](docs/plans/2026-12-26-march-hotspot-implementation.md#checks)（5/5）。[HO02 扫描协调](docs/plans/2026-12-26-ho02-results.md)通过单机候选筛选，[HO03 有限让行](docs/plans/2026-12-26-ho03-results.md)因无关城建造回退被否决。[HO04 扫描协调复验](docs/plans/2026-12-26-ho04-results.md)通过，默认配置不变。[HO05 单机复测](docs/plans/2026-12-26-ho05-results.md)通过，50 路/秒长窗仍积压。

[行军完成交接](docs/handoffs/2026-12-27-march-complete.md) · [行军方案与唯一清单](docs/plans/2026-12-23-march-combat.md#checks) · [M13 验收](docs/VALIDATION.md#m13)。行军 16/16 已[合入主线](docs/VALIDATION.md#march-merge)。可在世界地图选城或从集结点输入坐标，预览并确认出征，断线后按原号核对。新世界接单默认关闭。集结点可查[私有行军与战报](docs/VALIDATION.md#m14)。[双人首战与战后经营](docs/VALIDATION.md#m15)及[停新单与在途履约](docs/VALIDATION.md#m16)已通过，仅在隔离环境验收，见 [D 阶段计划](docs/plans/2026-12-24-march-d.md)。

[训练与驻军 D 阶段](docs/handoffs/2026-12-23-training-d.md) · [整体开发计划](docs/DEVELOPMENT_PLAN.md) · [待办](docs/TODO.md)。[2026-12-22 训练与驻军计划](docs/plans/2026-12-22-training-garrison.md)已完成 A～D 阶段（16/16）。兵营训练、集结点驻军、双阵营首局对账与关闭接单演练通过，训练发兵、持续军粮、跨节点及缓存和消息恢复已有隔离证据。接单默认关闭。

[金币联调交接](docs/handoffs/2026-12-22-gold-f.md) · [金币与立即完工](docs/DEVELOPMENT_PLAN.md#gold)已完成 A～E 及隔离试放、回退和首局对照。金币 F1 和方案 C 第 10 步的同负载验证移至上线前。

[E1 已测基线与用户截止记录](docs/E1_BASELINE.md) · [E1 交接](docs/handoffs/2026-12-20-e1.md)记录 50/5、100/10 两档各三次稳态和对账。更高档未测，不自动续跑。

[D6 分级验收与后续研发门槛](docs/plans/2026-12-20-d6-gates.md) · [D6 交接](docs/handoffs/2026-12-20-d6-gates.md)记录已验证范围内的业务门槛。生产前事项、基础设施研究及暂缓清理分别跟踪。

[扩容 D5 校验时钟](docs/plans/2026-12-19-d5.md) · [时钟排障](docs/STARTUP_AND_UPGRADE.md#扩容-d5-校验时钟) · [家中存档和素材交接](docs/handoffs/2026-12-18.md)

[扩容 D4 健康与退出](docs/plans/2026-12-17-d4.md) · [打包与复跑](docs/STARTUP_AND_UPGRADE.md#扩容-d2-打包与验证) · [D1 请求身份](docs/plans/2026-12-17-d1.md) · [12 月 16 日存档与素材交接](docs/handoffs/2026-12-16.md)

Go 模块化单体，采用 Gin、GORM/MySQL 和 YAML。API 与 Worker 可以合并运行或分别启动。默认由 Worker 扫描 MySQL，配置 Pulsar 后支持延迟投递。

当前可试玩[四资源经营与建造](docs/MIST_ECONOMY.md)。新开发试玩优先在独立库按[启动手册](docs/STARTUP_AND_UPGRADE.md#g08-play)操作。办公室原 3308 存档使用[保留的 v16 构建和配置](docs/handoffs/2026-12-30-office.md#office-worktrees)。

两套规则共用 128×128 世界、建城、惰性结算、施工队列、持久化事件、幂等与流水。四资源版使用 `mist-economy-v1`。旧版 `dev-economy-v1` 保留原五资源和升级规则。训练、出征、战报及归队均已完成隔离试玩，两者接单默认关闭。联盟和正式登录暂未开放。

在 Windows amd64 上执行 `.\scripts\package.ps1 -Version 2026.12.31-g12-dev-v26` 可生成隔离测试 ZIP。按[包内清单](deploy/START.md)用同一份 `slg.exe` 依次运行迁移、API 和 Worker。开发包程序内嵌迁移 1–26（仅独立库验证），凭据由环境注入，HTTPS 在 Nginx 入口终止。[D3 配置](docs/STARTUP_AND_UPGRADE.md#扩容-d3-数据库连接预算)限制连接池、操作期限和滚动发布预算。[D4 健康接口](docs/STARTUP_AND_UPGRADE.md#扩容-d4-健康与退出)区分存活、就绪及降级，支持限时排空退出。Worker 的监控端默认只监听回环。源码开发与试玩仍按下方步骤运行。

[系统架构](docs/CITY_DELIVERY.md#系统架构) · [消息分发图例](docs/CITY_DELIVERY.md#消息分发图例) · [延迟消息泳道图](docs/CITY_DELIVERY.md#延迟消息泳道图) · [启动与升级](docs/STARTUP_AND_UPGRADE.md)

本机 Pulsar 使用 `.\scripts\local-pulsar.ps1 -Action Start` 启动，详见[启动本机 Broker](docs/STARTUP_AND_UPGRADE.md#启动本机-broker)。当前版本运行服务前需核对数据库已应用迁移 1–24。[金币实施计划](docs/plans/2026-12-13-gold-instant-completion.md)已完成钱包、建城赠送、补发、对账和提前完工结算逻辑。发放默认关闭，详见[试玩金币操作手册](docs/STARTUP_AND_UPGRADE.md#试玩金币发放与对账)。世界金币消费须通过管理命令开启。

Worker 支持[可选 Redis 探测](docs/STARTUP_AND_UPGRADE.md#可选-redis-探测)与[城市扫描协调](docs/STARTUP_AND_UPGRADE.md#启用与关闭城市扫描协调)，两项默认关闭。启用协调后，多实例按轮次共享分页进度。Redis 协调不可用时，各实例可继续本地扫描。启用[城市 Actor 与归属围栏](docs/STARTUP_AND_UPGRADE.md#actor-switches)后，MySQL 仍负责归属校验、事件顺序和双城提交。

已有存档升级前，请先停止旧版服务并备份，再按[升级已有数据库](docs/STARTUP_AND_UPGRADE.md#升级已有数据库)执行版本校验、迁移和验收。

## 当前玩法设计评审

先读 [V0.5 世界事件与城市发展](docs/SLG_MVP_HANDOFF_v0.5.md) 和 [Codex 评审提示词](docs/CODEX_REVIEW_PROMPT.md)。第 7 节列出 10 个事件，说明民心、德望、赏赐百姓与探索雾海如何影响城市发展。下文记录现有经营原型的运行方式，V0.5 中新增的玩法仍处于设计评审阶段。

## 开发环境

12 月 17 日验证使用 Windows、Go 1.25.12。办公室开发库为 MySQL 8.4.13，独立便携测试实例为 MySQL 8.4.7。`go.mod` 固定依赖版本。运行命令时工作目录为仓库根目录。

### 旧版五资源 API 的开发库用法

`127.0.0.1:3308/my_clan_wars`，账号 `root`。以下手工配置适用于旧版接口，四资源启动脚本无需 `.local/env.ps1`。

新克隆仓库时，先创建 `.local` 目录，将 `env/local/env.example.ps1` 复制为 `.local/env.ps1`，填写本机数据库密码，并确保 `my_clan_wars` 空库已创建，再执行下列命令。

```powershell
. .\.local\env.ps1
go run . -action migrate
go run . -action init
go run . -action serve -player-id <init 输出的玩家编号>
```

世界、阵营、玩家和城市编号以当前数据库的实际响应为准。下文旧版 API 的编号仅为示例。`migrate` 和 `migrate-mist` 都会校验已有版本并迁移到最新结构。`init` 和 `init-mist` 分别初始化五资源和四资源世界。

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
| `POST /api/v1/worlds/:world/join` | 当前玩家加入世界并创建首都 |
| `GET /api/v1/worlds/:world/gold` | 本人在该世界的金币余额 |
| `GET /api/v1/worlds/:world/cities/:city/orders/:order/finish-quote` | 单独查询当前订单的金币报价，只读 |
| `POST /api/v1/worlds/:world/cities/:city/orders/:order/finish-now` | 持锁复核报价和余额，扣款与完工原子提交 |
| `GET /api/v1/worlds/:world/cities/:city/orders/:order/finish-result` | 只读核对原结果，可带 X-Request-ID 查原回执 |
| `GET /api/v1/worlds/:world/cities/:city` | 私有资源预估、建筑与订单 |
| `GET /api/v1/worlds/:world/cities/:city/guide` | 四资源城市指南与周边地图 |
| `POST /api/v1/worlds/:world/cities/:city/buildings` | 四资源建造与升级 |
| `POST /api/v1/worlds/:world/cities/:city/upgrades` | 旧版五资源建造或升级，参数见示例 |

响应使用 `{code,msg,data}` 和相应 HTTP 状态码。ID 和微单位金额为 JSON 字符串，1 单位资源 = 1000000 微单位。默认开发模式只监听回环地址，开发令牌绑定启动时的 `-player-id`。隔离测试可使用 `auth_mode: deployment` 和 `-action api`，同一进程按每个请求的 Bearer 凭据识别不同玩家。六条业务路由共用身份校验，客户端不能指定玩家编号。正式账号系统待定。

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
| `deploy/`, `scripts/package.ps1` | 隔离测试包、角色配置、Nginx 入口和启动清单 |
| `controllers/`, `forms/`, `responses/` | Gin 路由、身份及输入、统一响应 |
| `services/` | 世界、经营指令、调度与业务事务 |
| `worker/` | Pulsar 延迟投递、消息确认、补偿扫描 |
| `models/` | 数据结构、资源纯计算及事务内余额/流水 SQL |
| `settings/` | GORM/MySQL 连接、固定会话参数、版本迁移 |
| `migrations/` | 原始 DDL、四资源扩展、移除外键、城市队列和可靠投递 |
| `scripts/` | Windows 本地数据库与检查脚本 |

GORM 初始化 MySQL 及连接池；经营事务使用这个池的 `database/sql` 显式 SQL，便于核对 `FOR UPDATE` 与原子边界。未使用 AutoMigrate。四资源城市操作先共享锁定世界，再独占城市和库存。旧规则与建城保留世界排他锁。每条队列按 `(due_at, priority, id)` 独立推进。每事件一个事务，命令最多同步补算 64 个事件，积压或队头退避返回可重试错误。成功命令与事件推进逻辑水位，同秒事件优先于新命令。查询采用 MySQL 一致性只读事务。

余额、资源流水、订单、完成事件及幂等响应在一个事务提交。资源生产按每次产率变化的逻辑时间分段；巨大理论产量通过安全比较封顶，保留微单位小数。生产溢出部分不记流水。当前只缓存成功命令；稳定拒绝和临时错误均不写幂等结果，允许修正或稍后重试。

事件失败先回滚业务，再单独取得世界锁记录重试元数据。退避 1 秒，连续 3 次业务处理失败后标记 `status=2`，阻塞所属队列。结算时不通过 `retry_after` 或 `SKIP LOCKED` 跳过队头。排查后如需修复，在停写的本地测试库中检查订单与配置，锁世界行后重置队头状态及退避，再启动 Worker；本轮不提供自动跳过/删除事件功能。

维护暂停（世界 status=2）停止命令和 Worker，墙钟继续；恢复运行后补算。`end_at` 到达拒绝新命令，运行状态世界中已经创建的建筑事件仍补算；手动将世界标记结束（status=3）则 Worker 停止。这里只定义经营切片行为，完整赛季政策待后续确认。

## 测试数值与后续范围

旧测试规则 `dev-economy-v1` 发布后不修改，使用 `init` 创建。两个阵营、8 类建筑、最高 3 级；首都城堡 1 级，其他建筑 0 级，初始每项资源 200、容量 1000。生产建筑第 N 级产率为 `N*10000` 微单位/秒，建造用时 `N*5` 秒。仓库/粮仓容量为 `1000+N*500`，成本在 `SeedDev` 中明确生成。世界倍率只接受 1.00；地形为按种子生成的占位规则，资源加成为空。

分阶段计划见 [DEVELOPMENT_PLAN.md](docs/DEVELOPMENT_PLAN.md)，本轮实测记录见 [VALIDATION.md](docs/VALIDATION.md)。不把测试数值当作正式玩法平衡，不扩展军事、联盟或外部服务。
