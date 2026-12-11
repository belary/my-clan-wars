# 像素风魔幻网页 SLG — Codex Handoff

- 文档版本：V0.1
- 整理日期：2026-12-11
- 当前阶段：产品方向与 MVP 数据库设计；尚未创建游戏工程或实现服务端代码
- 附属数据库设计：`slg_mvp_schema_v0.1.sql`（全文见附录 A，单独下载本文亦可继续开发）
- 数据库脚本 SHA-256：`e8d3b0bc1430ebfb6d5564fec51ce7fd72bb44243b44409cd89598c3aa63f9e1`

## 0. 给 Codex 的接手说明

请先完整阅读本文，尤其是第 5～9 节及附录 A。检查当前仓库、`AGENTS.md`、已有代码及开发环境后，再推进实现。不要假设已存在代码仓库、MySQL 实例或芒果内部账号/CMS 接口；不要自行创建生产环境、接入线上服务或上传任何公司数据。

**用户已明确的方向**：以早期异步网页战争策略游戏（如 Travian）为玩法参考，做原创西方魔幻题材、像素风、网页形式的 SLG；先定义 MVP 的数据库结构。用户具备 Java/Go/Python 后端及架构研发经验、熟悉 MySQL、Redis、Pulsar、K8s、CMS 系统，正在学习游戏开发。因此，优先复用成熟 Web 研发能力，而不是引入重型实时游戏服务器。

**本文中除此之外的功能范围、数值、技术选型、目录结构及排期，均为讨论阶段的建议/暂定方案，不代表正式立项决定。** 数据库 DDL V0.1 已生成并通过静态结构检查，未通过真实 MySQL 执行验证。发现设计或实现不一致时，按实际验证结果提出小范围修正并记录，不要不经说明重构全部架构。

建议第一步：检查仓库，验证并纳入数据库迁移脚本，在本地测试 MySQL 上执行建表；初始化配置及世界，完成第一个可自动化测试的资源经营闭环。不要一次性实现全部系统。

## 1. 项目背景与产品定位

暂定项目名：《雾海诸邦》（Realms of the Mist），仅为占位名称，未经命名/IP核查。

| 维度 | 暂定方向 |
|---|---|
| 类型 | 多人在线、异步实时制、长期经营与战争策略（SLG） |
| 世界观 | 原创西方中世纪魔幻；不复制其他作品的角色、地图、美术、文本及具体内容 |
| 平台 | PC 网页优先，后续适配手机 H5/平板 |
| 美术 | 2D 像素风（城镇、地块、兵种和建筑），现代网页 UI，轻量动画 |
| 核心循环 | 生产资源 → 城镇建设 → 招募部队 → 行军/战斗 → 扩张与联盟竞争 |
| 操作节奏 | 下达命令后离线等待，真实时间驱动；资源、任务和军队在离线期间继续演进 |
| 用户 | 策略游戏爱好者、工作人群，碎片化操作；实际用户需求待验证 |
| MVP 内测目标 | 100～500 名测试玩家、单独测试服、约 30 天赛季（待压测与玩法验证） |

与传统实时游戏不同，不需要每秒对世界进行物理模拟、不依赖固定 Tick 循环或持续同步军队坐标。服务端是世界状态的权威来源，客户端负责表现。

### 1.1 与芒果业务背景的潜在结合（非 MVP）

- 可复用的能力方向：账号认证、内容/CMS 配置、活动运营、数据分析、CDN、推荐入口，以及原创内容制作能力。
- 以独立游戏产品为前提，避免将核心游戏架构绑定现有视频播放系统；在有授权、可用接口和正式立项前，不对接真实公司服务或生产数据。
- 后续可通过赛季剧情、像素战报、大屏观战、原创 IP 或经授权的内容联动形成差异化。AI 叙事是后续可选增强，不是战斗结算依赖。
- 商业化建议后置；优先考虑外观和赛季内容，避免第一版直接依赖充值加速或付费数值碾压。没有正式运营/合规调研之前不承诺可商业上线。

## 2. MVP 功能边界

| 模块 | 第一版纳入 | 第一版不纳入 |
|---|---|---|
| 世界与玩家 | 多世界结构、加入世界、选择种族、初始首都 | 跨服、账号中心商业集成 |
| 地图 | 128×128 方格、地形、空地与城镇；坐标从 0 开始 | 动态寻路、可破坏地形、复杂地图生成工具 |
| 种族 | 先支持两个原创阵营；规则配置可扩展 | 四种族全部制作、深度阵营剧情 |
| 资源 | 木材、石料、铁矿、粮食、魔晶 | 黄金、市场、玩家贸易、持续军粮消耗/饿死 |
| 城镇 | 建造、升级、仓储与资源产量；空地建分城 | 拆迁、城镇占领、城镇销毁、复杂建筑自由布局 |
| 军事 | 每阵营约 6 个兵种；驻军、训练、编队、攻击/掠夺/侦察/返回/拓荒 | 援军、英雄装备、实时战斗、复杂攻城占领 |
| 联盟 | 创建、加入、退出、盟主管理及成员 | 自动匹配、公会仓库、复杂权限、正式外交系统 |
| 运营 | 规则版本、最小测试/管理能力、资源流水 | 完整运营 CMS、商业化、商城、完整赛季奖励系统 |

候选阵营：曜石王国（人族）、苍林议会（精灵族）、赤岩氏族（兽人族）、永夜王庭（亡灵族）。前两阵营作为示例可先用于测试；实际选择待确认，不要求四个阵营同时开发。

候选建筑共 12 类：城堡、伐木场、采石场、铁矿场、农田、魔晶矿、仓库、粮仓、兵营、马厩、魔法塔、城墙。每城每类型暂限一座，建筑最高等级建议 15，实际均由配置决定。

候选兵种：步兵、远程、骑兵、法师、攻城、拓荒各一类。拓荒兵种用于建立新城，不能直接占领他人城镇。具体兵种名称、属性、训练成本、前置建筑以及战斗公式尚未定稿。

建议时间尺度：建设 5 分钟～12 小时，行军 30 分钟～12 小时，科研为后续功能。开发测试可配置加速世界；正式数值必须通过试玩校验。

## 3. 前端与美术方案

1. 城镇经营页：像素等距/俯视城镇；点击建筑打开普通 Web 面板，展示等级、资源成本、升级时间和队列。
2. 世界地图：方格 TileMap + 地形图块 + 城镇图标 + 行军路线；支持缩放与拖拽，优先显示可见区域。
3. 军事管理页：驻军数量、队列、部队选择、目标坐标、到达倒计时、历史战报。
4. 战报页：数值及兵力快照、伤亡和战利品；后续可由战报生成像素动画回放，无需实时战斗同步。

建议前端技术：TypeScript + Vue 3，像素场景使用 PixiJS；Tiled（地图编辑器）、Aseprite（美术工具）可选。建议建筑 64×64/128×128，兵种 32×32/48×48，统一像素比例、调色板、光照方向，避免混搭不同像素密度。美术素材静态分发，数据库只保存 `asset_key` 等逻辑标识，不存纹理或视频。开发初期可使用原创占位图块，先验证交互，不要求正式美术。

## 4. 技术架构建议

```text
Web Client（Vue + TypeScript / PixiJS）
       │ HTTP JSON API，可选 SSE 通知
       ▼
Go 模块化单体（账号 / 世界 / 城镇 / 经济 / 军事 / 联盟）
       │
       ├── MySQL：唯一权威状态与持久化事件表
       ├── 内置 Worker 或独立 Worker：到期事件，逻辑时间结算
       └── Redis：后续可选缓存，非权威游戏状态
```

- Go 优先；HTTP REST + 可选 SSE，前后端分离。代码框架及 Go 版本按仓库现有约定决定。
- MySQL 8.0.16+、InnoDB、utf8mb4。以数据库事务提供持久化、一致性及幂等性。
- MVP 不需要 Pulsar、K8s、微服务、分布式事务、全量事件溯源；有具体规模瓶颈再引入。
- 第一版每个世界逻辑上串行执行变更，不同世界可并行。数据库行锁跨进程保证约束；不能仅用 Go 内存锁。
- 原先讨论 2 核 4GB 或 4 核 8GB 作为原型部署起点，属于待压测估算，不是承载承诺。

## 5. 数据库概览（唯一精确结构见附录 A）

V0.1 共 22 张表，38 个外键、25 个 CHECK 约束。DDL 未包含种子数值数据。

| 分类 | 表名 | 关键含义 |
|---|---|---|
| 配置 | cfg_ruleset | 规则版本及战斗公式版本 |
| 配置 | cfg_faction | 种族定义，属于规则版本 |
| 配置 | cfg_building | 建筑类型、前置条件和最高级 |
| 配置 | cfg_building_level | 等级、成本、建造时间、效果 |
| 配置 | cfg_troop | 阵营、兵种、战斗参数、成本、训练时间 |
| 基础 | player | 外部或本地开发账号标识 |
| 基础 | game_world | 世界/赛季、地图、规则版本、逻辑时间水位、写锁 |
| 基础 | world_player | 账号在具体世界的领主身份 |
| 基础 | map_tile | 地形与坐标，世界内坐标唯一 |
| 基础 | city | 城镇归属、位置、首都标识 |
| 经营 | city_resource | 五类资源余额、产量、容量、结算时间 |
| 经营 | city_building | 建筑实例及已生效等级，0 表示未建成 |
| 经营 | game_order | 建造/升级/训练订单、成本快照、开始和完成时间 |
| 军事 | city_troop | 按兵种聚合的城镇可用驻军 |
| 军事 | army_march | 本次出征、目标、到达和归还时间、途中战利品 |
| 军事 | march_troop | 出征初始数量和剩余兵力 |
| 军事 | battle_report | 一次出征最多一份不可变战斗/侦察报告 |
| 联盟 | alliance | 联盟基本信息、盟主 |
| 联盟 | alliance_member | 当前成员及角色，同世界玩家最多加入一个联盟 |
| 系统 | world_event | 持久化未来事件、处理状态及重试信息 |
| 系统 | command_request | 玩家指令幂等键、参数摘要、结果 |
| 系统 | resource_ledger | 资源实际入账/出账流水，含来源、余额、逻辑时间 |

```mermaid
erDiagram
    CFG_RULESET ||--o{ CFG_FACTION : configures
    CFG_RULESET ||--o{ GAME_WORLD : binds
    PLAYER ||--o{ WORLD_PLAYER : joins
    GAME_WORLD ||--o{ WORLD_PLAYER : contains
    GAME_WORLD ||--o{ MAP_TILE : contains
    WORLD_PLAYER ||--o{ CITY : owns
    MAP_TILE ||--o| CITY : locates
    CITY ||--|| CITY_RESOURCE : stores
    CITY ||--o{ CITY_BUILDING : builds
    CITY ||--o{ CITY_TROOP : garrisons
    CITY ||--o{ GAME_ORDER : queues
    CITY ||--o{ ARMY_MARCH : dispatches
    ARMY_MARCH ||--o{ MARCH_TROOP : carries
    ARMY_MARCH ||--o| BATTLE_REPORT : reports
    GAME_ORDER ||--o{ WORLD_EVENT : schedules
    ARMY_MARCH ||--o{ WORLD_EVENT : schedules
    WORLD_PLAYER ||--o{ COMMAND_REQUEST : issues
    CITY ||--o{ RESOURCE_LEDGER : audits
    GAME_WORLD ||--o{ ALLIANCE : contains
    ALLIANCE ||--o{ ALLIANCE_MEMBER : includes
    WORLD_PLAYER ||--o| ALLIANCE_MEMBER : joins
```

注意：图中的事件主体和流水来源为逻辑关联（多态 ID），并非全部物理外键。应用层必须验证主体存在且属于同一个世界。DQ/索引/外键以 SQL 为准。

## 6. 关键业务与一致性契约

### 6.1 资源计算

固定点整数：1 资源单位 = 1,000,000 微单位。产率以微单位/秒储存。余额必须始终在 0 和容量之间，且控制数值不超过有符号 BIGINT 的上限，便于流水差值表达。乘法和加法都要检查溢出。

`balance = min(capacity, previous_balance + elapsed_seconds * rate)`

- 查询时可以计算预估资源，不持续写库；发生扣费、入账、产率或容量改变时，先结算至该业务的逻辑时间。
- 产率变更必须分段结算。建筑原产率 100/小时，14:00 升级为 200/小时，则到 14:00 前段必须使用旧产率，不能将新产率追溯应用到之前时间。
- 已经存在但尚未处理的较早产率变更事件时，不允许把旧产率预估值作为真实新余额写库。
- `resource_ledger` 与资源余额同一事务提交；只读预估不写流水，达到容量后未入库部分不计入余额。

### 6.2 建造、训练

- 城镇有 BUILD 和 TRAIN 两类独立队列，同类串行、两类并行。`start_at = max(指令逻辑时间, 同队列末尾待完成订单 finish_at)`。
- 提交时扣费并保存成本快照、固定完成时间，创建唯一完成事件；重复提交幂等键返回相同结果。
- `game_order.status=0` 表示未完成，以 start_at 区分排队/执行中；`status=1` 已完成。取消暂不支持。
- 建筑实例只记录已生效等级；同一建筑存在未结订单时拒绝重复升级。训练以批次完成后一次性发放，不按单个单位逐步产出。
- 完成时按 `finish_at` 更新等级、产率/容量或驻军，并把事件标记完成。

### 6.3 行军与战争

- 派兵与扣驻军必须原子执行：从 `city_troop` 减少数量，写 `army_march`、`march_troop` 和 `ARMY_ARRIVED` 事件；部队不会同时存在于驻军可用数量与在途剩余数量。
- 行军速度、距离、地形是否影响路径等玩法需确定后写入服务端；MVP 可以采用直线距离和部队最慢速度，时间取整且至少 1 秒（仍待数值确认）。客户端根据时间插值显示，不是权威位置。
- 到达时按 `arrival_at` 结算。生成不可变战报；若涉及随机，固定并存储随机种子，保证同版本可复现；攻击方幸存部队和战利品转入返回状态。
- 返回时按 `return_at` 将剩余部队与战利品入城，清零途中兵力/战利品，并完成行军。不允许重复回库。
- 建城在抵达时再检查地块空闲和允许建城条件；并发争抢同地块只允许一方成功，另一方返回。成功消耗拓荒部队并原子初始化新城。
- 第一版禁止城镇占领/销毁；战报对城镇所有者的外键依赖此约束，后续支持占领时需另做迁移及历史所有者快照设计。

### 6.4 世界事件调度（最关键）

`world_event` 是持久化任务表，不需要每秒扫描所有城镇。Worker 只关注到期事件。事件状态：0 待执行、1 完成、2 终止失败（阻塞后续逻辑事件）。一次事件执行与完成标记必须在同一事务中提交。

同一世界统一顺序：`due_at ASC, priority ASC, id ASC`。

| 类型 | event_type | priority |
|---|---:|---:|
| 建筑完成 | 1 | 10 |
| 训练完成 | 2 | 20 |
| 部队返回 | 4 | 30 |
| 行军到达 | 3 | 40 |

同一秒到期事件优先于同一秒的新玩家指令。所有玩家变更命令与 Worker 必须先锁定同一条 `game_world` 数据，例如 `SELECT id FROM game_world WHERE id=? FOR UPDATE`，不能仅靠事件锁或进程锁。事务中判断是否存在更早或同秒尚未结算的到期事件；优先处理它们，不允许后到指令提前落库。事件线程间不能通过 SKIP LOCKED 或 retry_after 条件跳过世界内队头事件；失败事件阻塞后续逻辑顺序。每次事件独立事务，控制批量及锁持有时间；积压过多返回可重试业务错误，再继续后台处理。

逻辑生效时间与实际执行时间分开：服务器宕机导致 15:00 的战斗在 15:10 处理，则战斗仍在 15:00 生效。`processed_through_at` 只能前进；维护暂停停止接受/处理指令但墙钟继续，恢复后补算。赛季结束行为及结束时在途事件政策需要后续确定，第一版至少拒绝新变更指令。

### 6.5 幂等与审计

`command_request` 唯一键 `(world_player_id, request_id)`；校验规范化参数 SHA-256（包含指令类型）；重复请求返回原结果，参数不同拒绝。稳定业务拒绝允许记录结果；临时错误不要当最终结果缓存。若需提前生成流水引用 ID，同一事务内插入暂存结果，完成所有业务后更新最终结果，不能提交半成品。

每一个事件有唯一主体键；战报按 march_id 唯一。资金、兵力、订单、战报及下一事件必须在同一事务提交。禁止靠 ACK 成功与否代替数据库原子性。所有状态迁移均验证当前状态与业务归属。

## 7. 建议开发阶段与验收标准

| 阶段 | 开发内容 | 核心验收 |
|---|---|---|
| P0 | 工程初始化、迁移、测试规则集、世界/地块/账号/首都 | 空库建表成功；创建 128×128 地图；玩家重复加入不会创建第二首都 |
| P1 | 资源计算、建筑配置及订单、世界 Worker | 断线及离线产出正确、仓储饱和、升级分段产出、队列事件按序执行、重启可恢复 |
| P2 | 驻军、训练、征兵完成事件 | 成本只扣一次、批量训练结果只发放一次、建筑队列与征兵队列可并行 |
| P3 | 发兵、行军、战斗/侦察、战报与返程 | 不能超量派兵、相同世界事件有明确顺序、战报唯一、兵力与资源守恒（除损失/生产/仓储溢出） |
| P4 | 空地建分城、联盟、地图的浏览操作 | 空地竞争唯一赢家、同一玩家联盟唯一、不同世界完全隔离 |
| P5 | 最小运营能力、压测、安全与审计 | 流水可追踪、审计/异常修复流程、100～500 人压测并确定实际容量 |

最初建议原型团队 4～6 人、约 12 周验证；这是讨论阶段的估算，并非研发排期承诺。独立开发时按 P0/P1 可测试垂直切片优先。

### 必须优先编写的测试

- 资源：零时间差、跨小时、极限值溢出、容量饱和、旧产率/新产率分段；时间倒退拒绝。
- 幂等：并发相同 request_id 一次扣费；相同 ID 不同 payload 被拒绝；失败回滚不影响后续重试。
- 事件：数据库事务失败后重试；进程在提交前/后崩溃；重复事件、同秒优先级、宕机后补算与队头错误。
- 并发：两条派兵命令竞争同一驻军；两城在同一秒到达同一空地；跨世界伪造 ID 被拒绝。
- 军事：出征兵力和库存、回归入库、伤亡、掠夺上限及仓储溢出；重复返程不重复入库。
- 隔离：玩家不能查询/操作非授权城镇或他人私有战报，世界内规则版本一致性。

先用 Go 单元测试覆盖纯计算函数（资源、时长、战斗等）；数据库事务、外键、锁和幂等使用 MySQL 集成测试，不使用 SQLite 结果替代 MySQL 行为验证。

## 8. 建议工程布局与 API（仅供 Codex 参考）

用户未指定现有项目仓库及框架。若从空仓库开始，可采用以下最小布局；如已有工程，遵循原有组织方式，不必强制迁移。

```text
<repo>/
  AGENTS.md                 # 如已有，优先遵循
  docs/SLG_MVP_HANDOFF.md
  migrations/000001_init.up.sql
  seeds/                    # 测试规则、种族、建筑、兵种
  cmd/server/
  internal/
    world/                  # 世界、地图、加入世界
    city/                   # 资源、建筑、队列
    military/               # 训练、行军、战斗报告
    alliance/
    event/                  # 持久化事件调度及结算
    persistence/           # MySQL、事务与仓储
  web/                      # 之后逐步创建
```

建议 API 类型（并非已实现或最终协议）：创建/加入世界、查询世界地块、查询玩家城镇及资源、提交建造/升级、查询订单、训练、派兵、查询行军和战报、联盟基础管理。所有改变状态的 API 采用 POST/合适的变更方法并支持 request_id，校验登录身份、世界归属与业务授权。仅查询类 API 不应每次写库。服务端 UTC 逻辑时间，前端自行本地时区展示；JSON 中微单位整数、BIGINT ID 要处理浏览器 JavaScript 安全整数范围（建议大整数串格式）。

## 9. 待决定问题（不要把暂定值当用户确认）

1. 游戏正式名称、两个初始阵营、具体美术资产与版权授权。
2. 兵种属性、建造/训练时间和资源成本、战斗公式、地图地形与速度、首都与分城上限、反复掠夺保护、是否允许攻击盟友。
3. 赛季胜利条件、赛季截止时在途事件处理、初始新手保护、失败与停服恢复规则。
4. 年龄分级、多人聊天/内容治理、商业化/上线合规等正式运营要求（非技术原型阶段）。
5. Go 框架、ORM 与 migration 工具、HTTP 协议格式、实际生产部署与鉴权策略。
6. 真实 MySQL 建表 validation、迁移策略、DDL 与应用字段/配置类型的一致性；现阶段没有真实数据库运行记录。数据库会话 SQL mode、时区与连接配置在实现时明确固定。

## 10. 当前交付状态与建议交接Prompt

- 已完成：产品方向讨论、MVP 需求建议、22 表 DDL V0.1、静态结构检查（38 个外键引用类型及目标唯一键、25 个 CHECK、约束名唯一性）。
- 未完成：真实 MySQL 建表执行、数值与规则初始化、游戏工程、Go 服务、Web 前端、正式美术、业务测试、压测、部署验证。尚未创建或修改任何用户 Git 仓库。
- 附录 A 保存了原 SQL 的完整 UTF-8 内容。若同时获得独立 SQL 文件，优先用其；若只有本文，可把附录 A 的 SQL 代码块完整复制到 `slg_mvp_schema_v0.1.sql`，并按文首 SHA-256 校验。
- 本文不授权直接操作生产数据库或外部服务；先在独立本地空的测试数据库中验证。

可直接在 Codex 中使用以下接手提示：

> 阅读 `SLG_MVP_HANDOFF.md` 以及 `slg_mvp_schema_v0.1.sql`（如果没有独立 SQL，从文档附录提取）。遵循当前仓库的 AGENTS.md，先检查开发环境和现有代码，进行 MySQL 8 DDL 实测、迁移脚本落地及 MVP P0/P1 的最小实现规划。优先完成世界初始化、玩家加入并建城、资源惰性结算、建筑升级与持久化事件调度的可测试闭环。通过自动化测试验证幂等、事务、并发与时间顺序；不擅自扩大功能范围或接入生产系统。对 DDL 或方案有疑问时说明原因、建议与验证方式，保持改动可审查和可回滚。

---

## 附录 A：MySQL DDL V0.1（完整原文）

```sql
-- 像素风魔幻 SLG / MVP 数据库结构 v0.1
-- MySQL 8.0.16+ / InnoDB / utf8mb4
-- 执行前选定一个空的测试数据库；本脚本不创建、删除数据库，不删除既有数据。
-- 示例: mysql -u YOUR_USER -p slg_mvp < slg_mvp_schema_v0.1.sql
-- 全部业务时间为 UTC；游戏事件精度为秒，审计时间精度为毫秒。
-- 资源库存、容量、成本、生产率统一为定点整数：1资源单位=1,000,000微单位。
-- 生产率为微单位/秒；配置每小时产量时，在发布配置阶段统一换算。
-- 所有 BIGINT UNSIGNED 主键由数据库自增；生产环境可另选应用侧ID策略。
-- 所有世界变更必须由同一逻辑写入者执行，见文末事务契约。
SET NAMES utf8mb4;
SET time_zone = '+00:00';

-- ===== 1. 配置定义（已发布、已被世界引用的规则版本不可修改） =====
CREATE TABLE cfg_ruleset (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    code VARCHAR(64) NOT NULL COMMENT '规则版本唯一标识',
    name VARCHAR(128) NOT NULL,
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0草稿 1已发布 2已归档',
    combat_formula_version VARCHAR(64) NOT NULL COMMENT '战斗引擎算法版本',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    published_at DATETIME(3) NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_ruleset_code (code),
    CONSTRAINT ck_ruleset_status CHECK (status IN (0,1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='游戏规则版本';

CREATE TABLE cfg_faction (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(32) NOT NULL,
    name VARCHAR(64) NOT NULL,
    description VARCHAR(512) NOT NULL DEFAULT '',
    asset_key VARCHAR(128) NOT NULL DEFAULT '' COMMENT '美术资源逻辑键，非文件内容',
    PRIMARY KEY (id),
    UNIQUE KEY uk_faction_code (ruleset_id, code),
    UNIQUE KEY uk_faction_ruleset_id (ruleset_id, id),
    CONSTRAINT fk_faction_ruleset FOREIGN KEY (ruleset_id) REFERENCES cfg_ruleset(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='种族定义';

CREATE TABLE cfg_building (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    faction_id BIGINT UNSIGNED NULL COMMENT 'NULL代表公共建筑',
    code VARCHAR(32) NOT NULL,
    name VARCHAR(64) NOT NULL,
    max_level SMALLINT UNSIGNED NOT NULL,
    requirements JSON NOT NULL COMMENT '前置建筑与等级，应用层校验',
    asset_key VARCHAR(128) NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY uk_building_code (ruleset_id, code),
    CONSTRAINT fk_building_ruleset FOREIGN KEY (ruleset_id) REFERENCES cfg_ruleset(id),
    CONSTRAINT fk_building_faction FOREIGN KEY (ruleset_id, faction_id) REFERENCES cfg_faction(ruleset_id, id),
    CONSTRAINT ck_building_max_level CHECK (max_level > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='建筑类型';

CREATE TABLE cfg_building_level (
    building_type_id BIGINT UNSIGNED NOT NULL,
    level SMALLINT UNSIGNED NOT NULL,
    cost JSON NOT NULL COMMENT '五类资源成本，微单位整数',
    duration_seconds INT UNSIGNED NOT NULL,
    effects JSON NOT NULL COMMENT '产量/容量/防御等等级效果；以绝对值配置',
    PRIMARY KEY (building_type_id, level),
    CONSTRAINT fk_building_level_type FOREIGN KEY (building_type_id) REFERENCES cfg_building(id),
    CONSTRAINT ck_building_level CHECK (level > 0 AND duration_seconds > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='建筑等级数值';

CREATE TABLE cfg_troop (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    faction_id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(32) NOT NULL,
    name VARCHAR(64) NOT NULL,
    unit_class TINYINT UNSIGNED NOT NULL COMMENT '1步兵 2远程 3骑兵 4法师 5攻城 6拓荒',
    attack INT UNSIGNED NOT NULL,
    defense INT UNSIGNED NOT NULL,
    speed_tiles_per_hour DECIMAL(10,3) NOT NULL,
    carry_capacity BIGINT UNSIGNED NOT NULL COMMENT '微单位',
    cost JSON NOT NULL COMMENT '单个单位的五类资源成本，微单位整数',
    train_seconds INT UNSIGNED NOT NULL COMMENT '单个单位基础训练时长，秒',
    training_building_type_id BIGINT UNSIGNED NOT NULL,
    requirements JSON NOT NULL,
    asset_key VARCHAR(128) NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY uk_troop_code (ruleset_id, code),
    CONSTRAINT fk_troop_ruleset FOREIGN KEY (ruleset_id) REFERENCES cfg_ruleset(id),
    CONSTRAINT fk_troop_faction FOREIGN KEY (ruleset_id, faction_id) REFERENCES cfg_faction(ruleset_id, id),
    CONSTRAINT fk_troop_training_building FOREIGN KEY (training_building_type_id) REFERENCES cfg_building(id),
    CONSTRAINT ck_troop_params CHECK (unit_class BETWEEN 1 AND 6 AND speed_tiles_per_hour > 0 AND train_seconds > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='兵种定义';

-- ===== 2. 账号、世界与地图 =====
CREATE TABLE player (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    external_uid VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT '账号系统唯一标识',
    nickname VARCHAR(64) NOT NULL,
    avatar_url VARCHAR(512) NOT NULL DEFAULT '',
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1正常 2禁用',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_player_external_uid (external_uid),
    CONSTRAINT ck_player_status CHECK (status IN (1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='账号';

CREATE TABLE game_world (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(64) NOT NULL,
    map_width SMALLINT UNSIGNED NOT NULL DEFAULT 128,
    map_height SMALLINT UNSIGNED NOT NULL DEFAULT 128,
    map_seed BIGINT NOT NULL DEFAULT 0,
    speed_multiplier DECIMAL(6,2) NOT NULL DEFAULT 1.00,
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0筹备 1运行 2维护暂停 3结束',
    start_at DATETIME NOT NULL,
    end_at DATETIME NULL,
    processed_through_at DATETIME NULL COMMENT '最后成功处理的游戏逻辑时间；非实际时间',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_world_ruleset_id (id, ruleset_id),
    CONSTRAINT fk_world_ruleset FOREIGN KEY (ruleset_id) REFERENCES cfg_ruleset(id),
    CONSTRAINT ck_world_params CHECK (map_width > 0 AND map_height > 0 AND speed_multiplier > 0 AND status IN (0,1,2,3)),
    CONSTRAINT ck_world_dates CHECK (end_at IS NULL OR end_at > start_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='游戏世界/赛季，亦作为MVP写入锁';

CREATE TABLE world_player (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    player_id BIGINT UNSIGNED NOT NULL,
    faction_id BIGINT UNSIGNED NOT NULL,
    lord_name VARCHAR(64) NOT NULL,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1活跃 2禁用',
    joined_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_world_player (world_id, player_id),
    UNIQUE KEY uk_world_player_id (world_id, id),
    UNIQUE KEY uk_world_lord (world_id, lord_name),
    CONSTRAINT fk_wp_world FOREIGN KEY (world_id, ruleset_id) REFERENCES game_world(id, ruleset_id),
    CONSTRAINT fk_wp_player FOREIGN KEY (player_id) REFERENCES player(id),
    CONSTRAINT fk_wp_faction FOREIGN KEY (ruleset_id, faction_id) REFERENCES cfg_faction(ruleset_id, id),
    CONSTRAINT ck_wp_status CHECK (status IN (1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='玩家在独立世界中的领主身份';

CREATE TABLE map_tile (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    x SMALLINT UNSIGNED NOT NULL,
    y SMALLINT UNSIGNED NOT NULL,
    terrain_type TINYINT UNSIGNED NOT NULL COMMENT '1平原 2森林 3丘陵 4山地 5河流 6荒地',
    can_found_city BOOLEAN NOT NULL DEFAULT FALSE,
    resource_bonus JSON NOT NULL COMMENT '地块资源加成，由应用校验',
    PRIMARY KEY (id),
    UNIQUE KEY uk_tile_coord (world_id, x, y),
    UNIQUE KEY uk_world_tile_id (world_id, id),
    CONSTRAINT fk_tile_world FOREIGN KEY (world_id) REFERENCES game_world(id),
    CONSTRAINT ck_terrain CHECK (terrain_type BETWEEN 1 AND 6 AND can_found_city IN (0,1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='静态地块，坐标从0开始';

CREATE TABLE city (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    tile_id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(64) NOT NULL,
    is_capital BOOLEAN NOT NULL DEFAULT FALSE,
    capital_owner_id BIGINT UNSIGNED GENERATED ALWAYS AS (CASE WHEN is_capital = 1 THEN world_player_id ELSE NULL END) STORED,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1正常 2冻结；MVP不销毁城镇',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_city_tile (tile_id),
    UNIQUE KEY uk_city_world_id (world_id, id),
    UNIQUE KEY uk_city_world_tile_id (world_id, tile_id, id),
    UNIQUE KEY uk_city_world_owner_id (world_id, world_player_id, id),
    UNIQUE KEY uk_city_capital (capital_owner_id),
    KEY idx_city_owner (world_id, world_player_id),
    CONSTRAINT fk_city_owner FOREIGN KEY (world_id, world_player_id) REFERENCES world_player(world_id, id),
    CONSTRAINT fk_city_tile FOREIGN KEY (world_id, tile_id) REFERENCES map_tile(world_id, id),
    CONSTRAINT ck_city_flags CHECK (is_capital IN (0,1) AND status IN (1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='城镇；地块占用以本表为唯一事实来源';

-- ===== 3. 城镇经营、驻军与异步生产订单 =====
CREATE TABLE city_resource (
    city_id BIGINT UNSIGNED NOT NULL,
    wood BIGINT UNSIGNED NOT NULL DEFAULT 0,
    stone BIGINT UNSIGNED NOT NULL DEFAULT 0,
    iron BIGINT UNSIGNED NOT NULL DEFAULT 0,
    food BIGINT UNSIGNED NOT NULL DEFAULT 0,
    crystal BIGINT UNSIGNED NOT NULL DEFAULT 0,
    wood_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    stone_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    iron_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    food_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    crystal_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    warehouse_capacity BIGINT UNSIGNED NOT NULL COMMENT '木材、石料、铁矿分别适用此单项上限',
    granary_capacity BIGINT UNSIGNED NOT NULL,
    crystal_capacity BIGINT UNSIGNED NOT NULL,
    settled_at DATETIME NOT NULL COMMENT '资源上次逻辑结算时间，UTC',
    PRIMARY KEY (city_id),
    CONSTRAINT fk_resource_city FOREIGN KEY (city_id) REFERENCES city(id),
    CONSTRAINT ck_resource_capacity CHECK (wood <= warehouse_capacity AND stone <= warehouse_capacity AND iron <= warehouse_capacity AND food <= granary_capacity AND crystal <= crystal_capacity)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='资源余额与当前生产率，按时间差惰性计算';

CREATE TABLE city_building (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    city_id BIGINT UNSIGNED NOT NULL,
    building_type_id BIGINT UNSIGNED NOT NULL,
    slot_no SMALLINT UNSIGNED NOT NULL,
    level SMALLINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0未建成，1以上为已生效等级',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_building_slot (city_id, slot_no),
    UNIQUE KEY uk_city_building_type (city_id, building_type_id) COMMENT 'MVP同类型建筑仅一座',
    UNIQUE KEY uk_city_building_id (city_id, id),
    CONSTRAINT fk_cb_city FOREIGN KEY (city_id) REFERENCES city(id),
    CONSTRAINT fk_cb_type FOREIGN KEY (building_type_id) REFERENCES cfg_building(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='建筑实例，仅保存已生效等级';

CREATE TABLE city_troop (
    city_id BIGINT UNSIGNED NOT NULL,
    troop_type_id BIGINT UNSIGNED NOT NULL,
    quantity BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '城镇可用驻军，不包含已派出部队',
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (city_id, troop_type_id),
    CONSTRAINT fk_ct_city FOREIGN KEY (city_id) REFERENCES city(id),
    CONSTRAINT fk_ct_type FOREIGN KEY (troop_type_id) REFERENCES cfg_troop(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='按兵种聚合的驻军';

CREATE TABLE game_order (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    city_id BIGINT UNSIGNED NOT NULL,
    queue_type TINYINT UNSIGNED NOT NULL COMMENT '1建筑队列 2训练队列',
    order_type TINYINT UNSIGNED NOT NULL COMMENT '1建造 2升级 3训练',
    building_id BIGINT UNSIGNED NULL COMMENT '建造/升级目标实例',
    troop_type_id BIGINT UNSIGNED NULL COMMENT '训练兵种',
    expected_level SMALLINT UNSIGNED NULL COMMENT '建筑完成前预期等级',
    target_level SMALLINT UNSIGNED NULL,
    quantity BIGINT UNSIGNED NULL COMMENT '训练数量，一次性在批次完成后入库',
    cost_snapshot JSON NOT NULL COMMENT '提交时已扣除的五类资源成本',
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0待完成（由start_at区分排队与执行中） 1完成',
    start_at DATETIME NOT NULL,
    finish_at DATETIME NOT NULL,
    completed_at DATETIME NULL COMMENT '游戏生效时间，应等于finish_at',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_order_queue (city_id, queue_type, status, finish_at, id),
    KEY idx_order_world (world_id, status, finish_at),
    CONSTRAINT fk_order_city FOREIGN KEY (world_id, city_id) REFERENCES city(world_id, id),
    CONSTRAINT fk_order_building FOREIGN KEY (city_id, building_id) REFERENCES city_building(city_id, id),
    CONSTRAINT fk_order_troop FOREIGN KEY (troop_type_id) REFERENCES cfg_troop(id),
    CONSTRAINT ck_order_time CHECK (finish_at > start_at AND status IN (0,1) AND ((status = 0 AND completed_at IS NULL) OR (status = 1 AND completed_at IS NOT NULL AND completed_at = finish_at))),
    CONSTRAINT ck_order_shape CHECK (
      (queue_type = 1 AND order_type IN (1,2) AND building_id IS NOT NULL AND troop_type_id IS NULL
        AND expected_level IS NOT NULL AND target_level IS NOT NULL AND target_level = expected_level + 1
        AND ((order_type = 1 AND expected_level = 0) OR (order_type = 2 AND expected_level > 0)) AND quantity IS NULL)
      OR
      (queue_type = 2 AND order_type = 3 AND building_id IS NULL AND troop_type_id IS NOT NULL
        AND expected_level IS NULL AND target_level IS NULL AND quantity IS NOT NULL AND quantity > 0)
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='建筑与训练订单；MVP不取消，入队即扣费';

-- ===== 4. 行军与战斗 =====
CREATE TABLE army_march (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    source_city_id BIGINT UNSIGNED NOT NULL,
    target_tile_id BIGINT UNSIGNED NOT NULL,
    target_city_id BIGINT UNSIGNED NULL COMMENT '目的地已有城镇时填写',
    march_type TINYINT UNSIGNED NOT NULL COMMENT '1攻击 2掠夺 3侦察 4建城',
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0出征 1返回中 2完成',
    departure_at DATETIME NOT NULL,
    arrival_at DATETIME NOT NULL,
    return_at DATETIME NULL,
    completed_at DATETIME NULL,
    loot_wood BIGINT UNSIGNED NOT NULL DEFAULT 0,
    loot_stone BIGINT UNSIGNED NOT NULL DEFAULT 0,
    loot_iron BIGINT UNSIGNED NOT NULL DEFAULT 0,
    loot_food BIGINT UNSIGNED NOT NULL DEFAULT 0,
    loot_crystal BIGINT UNSIGNED NOT NULL DEFAULT 0,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_march_world_id (world_id, id),
    KEY idx_march_player (world_id, world_player_id, status, arrival_at),
    KEY idx_march_target (world_id, target_tile_id, status, arrival_at),
    CONSTRAINT fk_march_owner FOREIGN KEY (world_id, world_player_id) REFERENCES world_player(world_id, id),
    CONSTRAINT fk_march_source FOREIGN KEY (world_id, world_player_id, source_city_id) REFERENCES city(world_id, world_player_id, id),
    CONSTRAINT fk_march_tile FOREIGN KEY (world_id, target_tile_id) REFERENCES map_tile(world_id, id),
    CONSTRAINT fk_march_target FOREIGN KEY (world_id, target_tile_id, target_city_id) REFERENCES city(world_id, tile_id, id),
    CONSTRAINT ck_march_params CHECK (march_type IN (1,2,3,4) AND status IN (0,1,2) AND arrival_at > departure_at AND (return_at IS NULL OR return_at > arrival_at)),
    CONSTRAINT ck_march_state CHECK ((status = 0 AND completed_at IS NULL AND return_at IS NULL) OR (status = 1 AND return_at IS NOT NULL AND completed_at IS NULL) OR (status = 2 AND completed_at IS NOT NULL)),
    CONSTRAINT ck_march_target_type CHECK ((march_type = 4 AND target_city_id IS NULL) OR (march_type IN (1,2,3) AND target_city_id IS NOT NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='部队出征与返回，途中战利品作为真实库存';

CREATE TABLE march_troop (
    march_id BIGINT UNSIGNED NOT NULL,
    troop_type_id BIGINT UNSIGNED NOT NULL,
    initial_quantity BIGINT UNSIGNED NOT NULL,
    quantity BIGINT UNSIGNED NOT NULL COMMENT '当前存活/尚未返回的兵力，完成后清零',
    PRIMARY KEY (march_id, troop_type_id),
    CONSTRAINT fk_mt_march FOREIGN KEY (march_id) REFERENCES army_march(id),
    CONSTRAINT fk_mt_troop FOREIGN KEY (troop_type_id) REFERENCES cfg_troop(id),
    CONSTRAINT ck_mt_quantity CHECK (initial_quantity > 0 AND quantity <= initial_quantity)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='行军兵力明细';

CREATE TABLE battle_report (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    march_id BIGINT UNSIGNED NOT NULL,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    attacker_id BIGINT UNSIGNED NOT NULL COMMENT '世界玩家ID',
    defender_id BIGINT UNSIGNED NOT NULL COMMENT '世界玩家ID',
    attacker_city_id BIGINT UNSIGNED NOT NULL,
    defender_city_id BIGINT UNSIGNED NOT NULL,
    report_type TINYINT UNSIGNED NOT NULL COMMENT '1攻击 2掠夺 3侦察',
    result TINYINT UNSIGNED NOT NULL COMMENT '1进攻方胜 2防守方胜 3平局 4侦察成功 5侦察失败',
    attacker_snapshot JSON NOT NULL,
    defender_snapshot JSON NOT NULL,
    casualties JSON NOT NULL,
    loot JSON NOT NULL,
    combat_log JSON NOT NULL COMMENT '确定性战斗回放数据，不存视频',
    random_seed BIGINT UNSIGNED NOT NULL COMMENT '若算法含随机，则按此种子复现',
    battle_at DATETIME NOT NULL COMMENT '逻辑到达时间',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_report_march (march_id),
    KEY idx_report_attacker (world_id, attacker_id, battle_at, id),
    KEY idx_report_defender (world_id, defender_id, battle_at, id),
    CONSTRAINT fk_report_world FOREIGN KEY (world_id, ruleset_id) REFERENCES game_world(id, ruleset_id),
    CONSTRAINT fk_report_march FOREIGN KEY (world_id, march_id) REFERENCES army_march(world_id, id),
    CONSTRAINT fk_report_attack_city FOREIGN KEY (world_id, attacker_id, attacker_city_id) REFERENCES city(world_id, world_player_id, id),
    CONSTRAINT fk_report_defend_city FOREIGN KEY (world_id, defender_id, defender_city_id) REFERENCES city(world_id, world_player_id, id),
    CONSTRAINT ck_report_result CHECK ((report_type IN (1,2) AND result IN (1,2,3)) OR (report_type = 3 AND result IN (4,5)))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='不可变战报快照；无城镇占领，历史所有者关系稳定';

-- ===== 5. 联盟 =====
CREATE TABLE alliance (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(64) NOT NULL,
    tag VARCHAR(16) NOT NULL,
    leader_id BIGINT UNSIGNED NOT NULL,
    description VARCHAR(1024) NOT NULL DEFAULT '',
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1有效 2解散',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_alliance_world_id (world_id, id),
    UNIQUE KEY uk_alliance_name (world_id, name),
    UNIQUE KEY uk_alliance_tag (world_id, tag),
    CONSTRAINT fk_alliance_leader FOREIGN KEY (world_id, leader_id) REFERENCES world_player(world_id, id),
    CONSTRAINT ck_alliance_status CHECK (status IN (1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='联盟；盟主成员一致性由事务维护';

CREATE TABLE alliance_member (
    world_id BIGINT UNSIGNED NOT NULL,
    alliance_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    role TINYINT UNSIGNED NOT NULL COMMENT '1盟主 2官员 3普通成员',
    joined_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (alliance_id, world_player_id),
    UNIQUE KEY uk_alliance_member_player (world_player_id),
    CONSTRAINT fk_am_alliance FOREIGN KEY (world_id, alliance_id) REFERENCES alliance(world_id, id),
    CONSTRAINT fk_am_player FOREIGN KEY (world_id, world_player_id) REFERENCES world_player(world_id, id),
    CONSTRAINT ck_am_role CHECK (role IN (1,2,3))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='当前联盟成员；一人同一世界只能加入一个联盟';

-- ===== 6. 全局事件、指令幂等、资源审计 =====
CREATE TABLE world_event (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    event_type SMALLINT UNSIGNED NOT NULL COMMENT '1建筑完成 2训练完成 3行军到达 4返回到达',
    subject_type TINYINT UNSIGNED NOT NULL COMMENT '1 game_order 2 army_march',
    subject_id BIGINT UNSIGNED NOT NULL,
    due_at DATETIME NOT NULL COMMENT '游戏逻辑生效时间，不因重试而改变',
    priority SMALLINT UNSIGNED NOT NULL COMMENT '同秒先建筑、再训练、再返回、再行军到达；数值越小越优先',
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0待执行 1完成 2终止失败（阻塞该世界后续逻辑事件）',
    retry_count INT UNSIGNED NOT NULL DEFAULT 0,
    retry_after DATETIME(3) NULL,
    last_error VARCHAR(1024) NOT NULL DEFAULT '',
    processed_at DATETIME(3) NULL COMMENT '实际提交完成的时间',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_event_subject (event_type, subject_type, subject_id),
    KEY idx_event_due (world_id, status, due_at, priority, id),
    CONSTRAINT fk_event_world FOREIGN KEY (world_id) REFERENCES game_world(id),
    CONSTRAINT ck_event_type CHECK ((subject_type = 1 AND event_type IN (1,2)) OR (subject_type = 2 AND event_type IN (3,4))),
    CONSTRAINT ck_event_priority CHECK ((event_type = 1 AND priority = 10) OR (event_type = 2 AND priority = 20) OR (event_type = 4 AND priority = 30) OR (event_type = 3 AND priority = 40)),
    CONSTRAINT ck_event_status CHECK (status IN (0,1,2) AND ((status = 1 AND processed_at IS NOT NULL) OR (status <> 1 AND processed_at IS NULL)))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='持久化未来事件；多态关联由服务端检查世界一致性';

CREATE TABLE command_request (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    command_type SMALLINT UNSIGNED NOT NULL,
    payload_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '含指令类型的规范化参数SHA-256',
    effective_at DATETIME NOT NULL COMMENT '指令游戏逻辑时间',
    result JSON NOT NULL COMMENT '成功响应或稳定业务拒绝响应',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_command_request (world_player_id, request_id),
    KEY idx_command_world (world_id, effective_at, id),
    CONSTRAINT fk_command_player FOREIGN KEY (world_id, world_player_id) REFERENCES world_player(world_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='玩家变更指令幂等记录，与业务状态原子提交';

CREATE TABLE resource_ledger (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    city_id BIGINT UNSIGNED NOT NULL,
    resource_type TINYINT UNSIGNED NOT NULL COMMENT '1木材 2石料 3铁矿 4粮食 5魔晶',
    source_type TINYINT UNSIGNED NOT NULL COMMENT '1玩家指令 2世界事件 3城镇初始化',
    source_id BIGINT UNSIGNED NOT NULL COMMENT '对应command_request.id、world_event.id或city.id',
    line_no SMALLINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '同一来源同资源多次变动的序号',
    reason TINYINT UNSIGNED NOT NULL COMMENT '1产出结算 2订单扣费 3被掠夺 4战利品入库 5建城初始化',
    delta BIGINT NOT NULL COMMENT '实际入账变化，微单位；正负均可',
    balance_before BIGINT UNSIGNED NOT NULL,
    balance_after BIGINT UNSIGNED NOT NULL,
    effective_at DATETIME NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_ledger_source (city_id, source_type, source_id, resource_type, line_no),
    KEY idx_ledger_city (world_id, city_id, effective_at, id),
    CONSTRAINT fk_ledger_city FOREIGN KEY (world_id, city_id) REFERENCES city(world_id, id),
    CONSTRAINT ck_ledger_params CHECK (resource_type BETWEEN 1 AND 5 AND source_type IN (1,2,3) AND reason BETWEEN 1 AND 5 AND line_no > 0 AND delta <> 0),
    CONSTRAINT ck_ledger_balance CHECK (CAST(balance_after AS DECIMAL(21,0)) - CAST(balance_before AS DECIMAL(21,0)) = delta)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='资源实际变动流水，与余额同事务；只读预览不落流水';

-- ===== 7. 必须在 Go 服务中实现的跨表约束 / 事务契约 =====
-- A. 地块坐标与世界边界、可建城地形、配置所属规则集/阵营、建筑前置条件与最大等级在应用层校验。
-- B. 任何写入世界的指令/Worker：事务内先 SELECT id FROM game_world WHERE id=? FOR UPDATE。
--    指令时间只能取服务端时间（秒），且不得早于已结算逻辑时间。
--    查询未完成事件按 (due_at, priority, id) 选择最早一个；同秒事件优先于同秒的新玩家指令。
--    若有提前或同秒到期事件，先结算它们，再接受后续变更指令；大量积压时返回可重试错误。
--    不能用 retry_after 过滤或跳过队头：早期事件失败时阻塞该世界后续写入，重试/修复后恢复。
--    所有状态变更、战报、资源流水、后续事件创建、幂等结果均与当前事件完成标记在单事务提交。
--    成功的世界变更同时推进processed_through_at（事件时间或指令时间），不得回退。
--    status=2 的事件属于未完成状态；即使查询走 status=0 索引，也必须检查失败事件，禁止越过逻辑时间。
--    维护暂停表示停止接受/处理指令，不冻结墙钟；恢复时按逻辑时间补算；赛季结束拒绝新指令。
-- C. 资源计算：new=min(cap, old + elapsed_seconds * rate)，使用溢出安全运算。
--    所有余额上限控制在 signed BIGINT 最大值以内，以确保流水delta可表示。
--    修改产量/容量前结算至事件逻辑时间；写入余额时更新 settled_at；只读查询不写数据库。
--    如果存在未处理的更早产量变化事件，读取结果只能标记为预估值或先触发结算；不可提前落库。
--    粮食暂不按军队持续消耗，固定点资源小数部分必须保留。溢出资源不计入最终实际入账。
-- D. 建造/升级/训练：提交时扣费；每城两条串行队列，队列之间并行。
--    start=max(指令时间, 同队列上一待完成订单finish_at)，finish=start+已固定时长。
--    同建筑未完成订单存在时拒绝再次提交；第一版训练整批完成，不按单个士兵逐步发放，不支持取消。
--    game_order 成功完成必须设置 completed_at=finish_at，并更新世界事件。
-- E. 派兵：事务内扣减驻军并新增 march_troop，计算到达时间、建立出征事件；途中不更新坐标。
--    第一版出征只以实际驻军防守，不做援军、攻城占领或城镇销毁。
--    战斗结算用 arrival_at；生成唯一战报，扣减双方兵力/守方资源，战利品进入行军库存。
--    返程在逻辑 return_at 结算剩余兵力及战利品；清零未返回兵力与战利品，状态变为完成。
--    建城需一支拓荒部队且目标地块可建，抵达时再次检查空地；建城成功消耗拓荒队并初始化城镇；失败返回。
-- F. 为避免双重归属，一个地块只允许一座城镇，一个世界玩家至多一个首都；注册世界时原子创建首都。
--    地块占用通过 city.tile_id 查询，不在 map_tile 中重复写入 occupant_id。
-- G. JSON仅用于配置、成本/战报/响应快照，写入前验证固定键集合和数值类型；核心实时库存、兵力使用类型化字段。
-- H. command_request 幂等键冲突需核对 hash；重复请求返回原结果，不再执行。
--    如流水需要引用新指令ID，在同一事务先插入暂存result={}取得ID，再更新最终result；不得提交暂存结果。
--    加入世界依靠uk_world_player幂等，并在同一事务初始化首都及其资源，可使用source_type=3记初始化流水。
--    transient error 不作为稳定业务拒绝写入幂等表；稳定拒绝只写结果，不提交部分业务变更。
-- I. world_event 多态subject需校验目标存在且同属world；完成事件不物理删除，便于重放与排查。
-- J. 所有数值、资源产量倍率、事件优先级、战斗算法由规则版本与服务端实现共同约束；本DDL不包含数值初始化。
```
