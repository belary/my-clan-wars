# 像素风魔幻网页 SLG — Codex Handoff

- 文档版本：V0.2（2026-12-11 最新交接）
- 整理日期：2026-12-11
- 当前阶段：产品方向、Gameplay Spec V0.1-R2、MVP 数据库 V0.1、PixiJS 独立地图原型已完成；尚未创建完整游戏工程或实现 Go 服务端与数据库联调
- 附属数据库设计：`slg_mvp_schema_v0.1.sql`（全文见附录 A，单独下载本文亦可继续开发）
- 数据库脚本 SHA-256：`e8d3b0bc1430ebfb6d5564fec51ce7fd72bb44243b44409cd89598c3aa63f9e1`
- 最新玩法规范：`SLG_GAMEPLAY_SPEC_v0.1.md`（V0.1-R2，全文快照见附录 B）
- 玩法规范 SHA-256：`94306d9ce0ff0928579071ae6617896a7c9dd691967f2220dbc9164cf18b1658`
- 前端原型：`雾海诸邦_像素地图原型.html`（独立可离线运行，需另行复制至项目仓库）

## 0. 给 Codex 的接手说明

请先完整阅读本文，尤其是第 0.1、5～9 节及附录 A、B。检查当前仓库、`AGENTS.md`、已有代码及开发环境后，再推进实现。不要假设已存在代码仓库、MySQL 实例或芒果内部账号/CMS 接口；不要自行创建生产环境、接入线上服务或上传任何公司数据。

**用户已明确的方向**：以早期异步网页战争策略游戏（如 Travian）为玩法参考，做原创西方魔幻题材、像素风、网页形式的 SLG；先定义 MVP 的数据库结构。用户具备 Java/Go/Python 后端及架构研发经验、熟悉 MySQL、Redis、Pulsar、K8s、CMS 系统，正在学习游戏开发。因此，优先复用成熟 Web 研发能力，而不是引入重型实时游戏服务器。

**本次新增的已确认玩法约束见第 0.1 节。除用户已明确的方向/规则外，文中功能范围、数值、技术选型、目录结构及排期，均为讨论阶段的建议/暂定方案，不代表正式立项决定。** 数据库 DDL V0.1 已生成并通过静态结构检查，未通过真实 MySQL 执行验证。发现设计或实现不一致时，按实际验证结果提出小范围修正并记录，不要不经说明重构全部架构。

建议第一步：检查仓库，验证并纳入数据库迁移脚本，在本地测试 MySQL 上执行建表；先实现统一世界真实时钟、自然季节计算及四季地图表现，再初始化配置及世界，逐步完成可自动化测试的资源经营闭环。不要一次性实现全部系统；4 月经济收入与 10 月粮食收入的月份已确定，但其具体计算、发放规则及数据库迁移必须等待策划规则进一步明确。

### 0.1 最新已确认决策（优先级高于旧版假设）

| 决策 | 已确认内容 | 尚待确定 |
|---|---|---|
| 玩法参考 | Travian 类型异步多人 SLG：建城、资源、造兵、行军、联盟；原创魔幻世界，不复刻现有游戏内容 | 具体兵种和数值 |
| 表现形式 | 像素风、网页游戏形式 | 正式美术与移动端细节 |
| TIME-01 | 正式世界按真实自然时间 1:1，离线持续运行，不压缩年/月/日，不加速正式世界 | 世界统一日历时区；初期暂按北京时间 |
| NAT-01 | 真实春、夏、秋、冬随自然日历变化，玩家加入或游戏赛季重置均不改变自然季节 | 精确的季节边界及季节效果 |
| ANN-01 | 每年 4 月经济收入、10 月粮食收入，依据自然日历重复 | 收入类型、具体发放日期、一次/分批、数量公式、与连续产出的关系等 |

暂定采用北半球公历气象季节，世界时间 `Asia/Shanghai`（UTC+8），UTC 持久化。真实 1:1 与四季、收入月份是已确认的；上述具体时区和月份边界属于暂定实现建议。不要擅自增加黄金/货币、移除原有自动粮食产出、绑定新手保护与收入月份或硬编码收入倍率。自然四季与游戏赛季是不同概念，30 天仅是建议的测试赛季，正式长期世界和赛季存续规则仍待确定。

### 0.2 文件及事实来源

- **附录 B** 是最新 Gameplay Spec V0.1-R2 的完整快照，描述玩法与 TBD 清单。若仓库中出现更新版本，以经用户确认的更新玩法规范为准，并同步交接记录。
- **附录 A** 是当前数据库 DDL V0.1 完整快照，定义已经存在的表与约束；尚未增加季节产率或年度收入事件相关迁移。
- **地图原型** 是独立 HTML，不是正式 Vue 工程，不连接 MySQL 或 Go 服务端；后续按现有仓库架构拆分或重做组件化。
- 如果只拿到本文，可以从附录 A、B 提取 SQL 和玩法规范原文继续开发；原型 HTML 是独立资产，不在附录中。

## 1. 项目背景与产品定位

暂定项目名：《雾海诸邦》（Realms of the Mist），仅为占位名称，未经命名/IP核查。

| 维度 | 暂定方向 |
|---|---|
| 类型 | 多人在线、异步实时制、长期经营与战争策略（SLG） |
| 世界观 | 原创西方中世纪魔幻；不复制其他作品的角色、地图、美术、文本及具体内容 |
| 平台 | PC 网页优先，后续适配手机 H5/平板 |
| 美术 | 2D 像素风（城镇、地块、兵种和建筑），现代网页 UI，轻量动画 |
| 核心循环 | 生产资源 → 城镇建设 → 招募部队 → 行军/战斗 → 扩张与联盟竞争 |
| 操作节奏 | 下达命令后离线等待，真实自然时间 1:1；资源、任务和军队在离线期间继续演进 |
| 自然日历 | 春夏秋冬按真实日期循环；4 月经济收入、10 月粮食收入 |
| 用户 | 策略游戏爱好者、工作人群，碎片化操作；实际用户需求待验证 |
| MVP 内测目标 | 100～500 名测试玩家、单独测试服、约 30 天测试赛季（待压测与玩法验证）；自然四季不依赖赛季长度 |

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
| 资源 | 木材、石料、铁矿、粮食、魔晶；4 月经济收入与 10 月粮食收入的规则待细化 | 市场、玩家贸易、持续军粮消耗/饿死；是否增设金钱或其他经济收入类型 TBD |
| 自然时间与四季 | 真实 1:1 日历、春夏秋冬的视觉切换、统一世界日期与季节显示 | 正式世界时间加速；尚未确定的资源/行军季节倍率和复杂天气规则 |
| 城镇 | 建造、升级、仓储与资源产量；空地建分城 | 拆迁、城镇占领、城镇销毁、复杂建筑自由布局 |
| 军事 | 每阵营约 6 个兵种；驻军、训练、编队、攻击/掠夺/侦察/返回/拓荒 | 援军、英雄装备、实时战斗、复杂攻城占领 |
| 联盟 | 创建、加入、退出、盟主管理及成员 | 自动匹配、公会仓库、复杂权限、正式外交系统 |
| 运营 | 规则版本、最小测试/管理能力、资源流水 | 完整运营 CMS、商业化、商城、完整赛季奖励系统 |

候选阵营：曜石王国（人族）、苍林议会（精灵族）、赤岩氏族（兽人族）、永夜王庭（亡灵族）。前两阵营作为示例可先用于测试；实际选择待确认，不要求四个阵营同时开发。

候选建筑共 12 类：城堡、伐木场、采石场、铁矿场、农田、魔晶矿、仓库、粮仓、兵营、马厩、魔法塔、城墙。每城每类型暂限一座，建筑最高等级建议 15，实际均由配置决定。

候选兵种：步兵、远程、骑兵、法师、攻城、拓荒各一类。拓荒兵种用于建立新城，不能直接占领他人城镇。具体兵种名称、属性、训练成本、前置建筑以及战斗公式尚未定稿。

建议时间尺度：建设 5 分钟～12 小时，行军 30 分钟～12 小时，均为真实等待时长；科研为后续功能。仅在隔离测试环境使用可控时钟/加速模拟验证，无权将加速模式带入正式世界。正式数值必须通过试玩校验。

## 3. 前端与美术方案

1. 城镇经营页：像素等距/俯视城镇；点击建筑打开普通 Web 面板，展示等级、资源成本、升级时间和队列。
2. 世界地图：方格 TileMap + 地形图块 + 城镇图标 + 行军路线；支持缩放与拖拽，优先显示可见区域。
3. 军事管理页：驻军数量、队列、部队选择、目标坐标、到达倒计时、历史战报。
4. 战报页：数值及兵力快照、伤亡和战利品；后续可由战报生成像素动画回放，无需实时战斗同步。
5. 自然时间 UI：世界地图和城镇共享服务器自然日期、当前自然季节和距离下季时间；通过季节纹理/配色切换表现，不改变坐标、归属或建筑状态。春新绿、夏浓绿、秋金黄、冬积雪仍是占位美术方向。

建议前端技术：TypeScript + Vue 3，像素场景使用 PixiJS；Tiled（地图编辑器）、Aseprite（美术工具）可选。建议建筑 64×64/128×128，兵种 32×32/48×48，统一像素比例、调色板、光照方向，避免混搭不同像素密度。美术素材静态分发，数据库只保存 `asset_key` 等逻辑标识，不存纹理或视频。开发初期可使用原创占位图块，先验证交互，不要求正式美术。

### 3.1 已交付的 PixiJS 地图原型 V0.1

`雾海诸邦_像素地图原型.html` 已使用 PixiJS 8.23.0/WebGL 实现 128×128 地图（16,384 地块），通过 16×16 Chunk 预烘焙成 64 张地形纹理，包含六类地形、14 个示意城镇、缩放拖拽、地块选择、缩略图、网格切换和模拟行军。HTML 内嵌 PixiJS 运行库及程序化原创像素素材，可离线打开。先前已使用 Chromium/软件 WebGL 验证核心交互与 390px 移动布局。`雾海诸邦_区域像素地图.png` 是区域地图导出预览。

注意：该原型的四个阵营及中立城镇是演示，不意味着 MVP 四阵营均可选；其示意道路不参与寻路，行军动画为加速演示，不是正式的真实时间规则。目前版本未实现四季切换或年度收入、未接后端，不应假设图中任一示例资源加成已定稿。后续应把地形生成/渲染与地图 API 数据、权威自然季节及真实任务时间分离。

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

V0.1 共 22 张表，38 个外键、25 个 CHECK 约束。DDL 未包含种子数值数据。本次保留 SQL 原文、未修改已有结构。

**最新玩法与数据库待对齐项：**

- `game_world.speed_multiplier` 既有字段在正式世界必须为 1.0；可控测试时钟应与真实运行隔离。
- 真实四季可由世界日历时区和服务端逻辑时间计算，无需逐秒写入季节字段。当前 DDL 未定义世界时区字段，优先评估服务配置、规则版本配置或后续迁移，不假定字段已存在。
- `city_resource` 当前保存五类资源的库存和连续产率。4 月经济收入的类型仍 TBD，不能在未确认前新增黄金或货币字段，也不能擅自取消持续自动产粮。
- `world_event` 目前只有建筑、训练、到达、返回四种事件类型及相应 CHECK 约束。如果收入规则确认采用持久化年度结算，需设计新的年收入事件类别、主体、幂等唯一键和流水类型；如果季节仅为视觉，则不需要持久化季节切换事件。任何新增规则先确认，再设计独立 migration，不能认为原 DDL 已支持。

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

### 6.6 真实自然时间与年度经济（新增交接约束）

| 自然季节 | 暂定公历月份 | 年度关键节点 |
|---|---|---|
| 春季 | 3–5 月 | 4 月经济收入（已确认） |
| 夏季 | 6–8 月 | 未指定其他收入节点 |
| 秋季 | 9–11 月 | 10 月粮食收入（已确认） |
| 冬季 | 12–2 月 | 储备及冬季效果 TBD |

- 正式游戏世界使用真实 1:1 时间；自然四季按世界时区计算，每年循环，不随赛季或玩家设备时间变化。暂定每季首月 1 日 00:00 切换；自然季节和测试赛季分离。昼夜表现是可选扩展。
- 第一版优先实现季节推导、日期展示及四套地形/城镇表现，未配置的季节玩法倍率为中性 1.0。具体季节资源产率、战争与通行影响未确认。已经提交的订单和在途行军暂保留原定完成时间，避免改季后无提示变更。
- 若后续启用季节性资源产率，必须把资源惰性结算按变化边界切段，先结算旧季节产率至切换时刻，再用新季节产率。跨越多个季节、服务重启或玩家长时间离线均不得漏算或用新产率覆盖历史区间。
- 每年 4 月为经济收入、10 月为粮食收入；确切的日期/时刻、一次性或分批、领主或城镇归属、计算和上限、税收或货币类型、粮食连续产出是否保留及新加入玩家补发规则全部 TBD。建议在规则确定后使用逻辑时间结算，不要求玩家在线领取。
- 若采用批次收入事件，候选幂等业务键可包含 `(world_id, recipient_id, calendar_year, income_type, batch_no)`，最终按确认的收入归属及频率调整。将余额入账、流水、事件完成同事务提交；不能简单定时器重复运行时重复加账。不要提前实现或宣称支持仍待定义的年度收入。
- 建议测试时间可通过 `Clock` 抽象注入，确保正式 `RealClock` 不受客户端时间、开发加速或测试时钟影响；年度收入结算规则先定稿，测试可跨 4 月及 10 月边界，无需现实等待一年。

## 7. 建议开发阶段与验收标准

| 阶段 | 开发内容 | 核心验收 |
|---|---|---|
| P0 | 工程初始化、迁移、真实时钟及自然四季、测试规则集、世界/地块/账号/首都 | 空库建表成功；创建 128×128 地图；重复加入不创建第二首都；同世界自然季节一致、四季图集可通过测试时间切换 |
| P1 | 资源计算、建筑配置及订单、世界 Worker | 按真实时间离线产出、仓储饱和、升级分段产出、事件按序执行、重启可恢复；自然季节变化不重置库存/任务；在详细收入规则确认后另验证年度结算 |
| P2 | 驻军、训练、征兵完成事件 | 成本只扣一次、批量训练结果只发放一次、建筑队列与征兵队列可并行 |
| P3 | 发兵、行军、战斗/侦察、战报与返程 | 不能超量派兵、相同世界事件有明确顺序、战报唯一、兵力与资源守恒（除损失/生产/仓储溢出） |
| P4 | 空地建分城、联盟、地图的浏览操作 | 空地竞争唯一赢家、同一玩家联盟唯一、不同世界完全隔离 |
| P5 | 最小运营能力、压测、安全与审计 | 流水可追踪、审计/异常修复流程、100～500 人压测并确定实际容量 |

最初建议原型团队 4～6 人、约 12 周验证；这是讨论阶段的估算，并非研发排期承诺。独立开发时按 P0/P1 可测试垂直切片优先。

### 必须优先编写的测试

- 资源：零时间差、跨小时、极限值溢出、容量饱和、旧产率/新产率分段；时间倒退拒绝。
- 自然日历：按世界统一时区跨 3/6/9/12 月边界及跨年、闰年、离线与重启；不同客户端时间不改变权威季节；季节图集切换不改变地图或城镇。若确认季节产率，再验证跨季节分段结算。
- 年度收入（待规则定稿实施）：4 月、10 月各自合法结算，非法时段不得重复到账；跨年、重复执行、服务故障、同批次并发、加入/赛季截止条件，幂等及回滚。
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
  docs/SLG_GAMEPLAY_SPEC_v0.1.md   # 最新玩法规范 V0.1-R2
  prototypes/                     # 独立地图 HTML/区域 PNG（可选）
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

建议 API 类型（并非已实现或最终协议）：创建/加入世界、查询世界地块、查询玩家城镇及资源、提交建造/升级、查询订单、训练、派兵、查询行军和战报、联盟基础管理。所有改变状态的 API 采用 POST/合适的变更方法并支持 request_id，校验登录身份、世界归属与业务授权。仅查询类 API 不应每次写库。服务端存储 UTC 逻辑时间；普通任务时间可按客户端偏好展示，但自然日期/季节/年度收入月份必须由世界统一时区权威计算；JSON 中微单位整数、BIGINT ID 要处理浏览器 JavaScript 安全整数范围（建议大整数串格式）。

## 9. 待决定问题（不要把暂定值当用户确认）

1. 游戏正式名称、两个初始阵营、具体美术资产与版权授权。
2. 兵种属性、建造/训练时间和资源成本、战斗公式、地图地形与速度、首都与分城上限、反复掠夺保护、是否允许攻击盟友。
3. 赛季胜利条件、赛季截止时在途事件处理、初始新手保护、失败与停服恢复规则。
4. 年龄分级、多人聊天/内容治理、商业化/上线合规等正式运营要求（非技术原型阶段）。
5. Go 框架、ORM 与 migration 工具、HTTP 协议格式、实际生产部署与鉴权策略。
6. 真实 MySQL 建表 validation、迁移策略、DDL 与应用字段/配置类型的一致性；现阶段没有真实数据库运行记录。数据库会话 SQL mode、时区与连接配置在实现时明确固定。
7. 世界统一日历时区与精确季节边界、四季图集、昼夜与季节经济/行军加成、正式世界存续周期。
8. 4 月经济收入的资产类型（税收、金币或现有资源）、收入归属、10 月粮食收入与自动生产的关系、对应结算日期、发放频率、计算公式及幂等事件设计。详细待办参见附录 B 的 TBD-13～15。

## 10. 当前交付状态与建议交接Prompt

- 已完成：产品方向、Gameplay Spec V0.1-R2（真实时间、四季、4/10 月年度收入月份已确认）、22 表 DDL V0.1 及静态结构检查（38 个外键、25 个 CHECK），独立 PixiJS 地图原型及核心交互测试。
- 未完成：真实 MySQL 建表执行、具体收入/季节数值策划及相关迁移、正式游戏工程、Go 服务、完整 Vue 前端、真实时间/四季地图联调、正式美术、业务测试、压测及部署验证。此前仅完成独立前端原型，尚未创建或修改任何用户 Git 仓库。
- 附录 A 保存了原 SQL 的完整 UTF-8 内容；若只有本文，可将附录 A 的 SQL 代码块复制到 `slg_mvp_schema_v0.1.sql`。附录 B 保存最新版 Gameplay Spec V0.1-R2 原文，可提取两条 HTML 注释标记之间的全部内容为 `SLG_GAMEPLAY_SPEC_v0.1.md`。两份均可按文首 SHA-256 校验。地图 HTML 需另外复制。
- 本文不授权直接操作生产数据库或外部服务；先在独立本地空的测试数据库中验证。

可直接在 Codex 中使用以下接手提示：

> 阅读最新版 `SLG_MVP_HANDOFF.md`、Gameplay Spec V0.1-R2 及 DDL V0.1。若独立文件缺失，从附录 A、B 提取。遵循当前仓库 AGENTS.md，先检查开发环境、已有代码及地图原型，验证 MySQL 8 DDL，落地迁移脚本并制定 P0/P1 实现计划。正式世界采用真实自然时间 1:1，自然春夏秋冬按世界日历循环，每年 4 月经济收入、10 月粮食收入；具体收入算法、类型、日期和四季玩法倍率尚未确定，不要擅自补齐这些规则或增加资源。优先实现统一真实时钟及自然季节、世界地图、玩家建城、资源惰性结算、建筑升级及持久化事件调度的最小可测试闭环。使用可控测试时钟验证跨季节、事务、幂等、并发和时间顺序；测试加速不能进入正式世界。若需要季节/年度收入数据库迁移，先明确待定规则和设计差异，再以独立迁移处理。不要接入线上系统，不擅自扩大 MVP。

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

---

## 附录 B：最新 Gameplay Spec V0.1-R2（完整原文快照）

以下注释标记之间是完整玩法规范，供 Codex 单独提取。

<!-- BEGIN SLG_GAMEPLAY_SPEC_v0.1.md -->
# 《雾海诸邦》Gameplay Spec V0.1（修订 2）

> 原创西方魔幻像素风 · 异步多人在线网页战争策略游戏  
> 状态：玩法草案（Draft）｜日期：2026-12-11  
> 本文用于确定玩法框架，具体数值、平衡性、赛季终局与部分规则将由策划者后续细化。

## 0. 文档说明

### 0.1 已明确的产品方向

- 参考早期网页战争策略游戏《部落战争》（Travian）的玩法类型：离线生产、长时间命令、城镇发展、兵力经营、多人战争与联盟协作。
- 自有原创世界观，采用西方中世纪魔幻题材及 2D 像素风格，通过网页游玩。
- 玩家通过策略和时间安排取得发展优势，不要求持续在线或实时操作战斗。
- 正式游戏世界采用真实自然时间（1:1），并经历真实的春、夏、秋、冬四季变化；自然四季与游戏赛季是两个独立概念。
- 年度经济节点：每年 4 月获得经济收入，每年 10 月获得粮食收入；具体结算日期、收益项目及计算规则待细化。
- 不直接复刻参考游戏的名称、角色、地图、具体内容、美术或文本；在通用玩法基础上建立自己的特色。

### 0.2 相关文档

| 文件 | 作用 |
|---|---|
| `SLG_MVP_HANDOFF.md` | 项目背景、技术架构、数据库及开发交接 |
| `slg_mvp_schema_v0.1.sql` | 已拟定的 22 张表的数据库结构 |
| `雾海诸邦_像素地图原型.html` | PixiJS 可交互世界地图概念原型 |
| 本文 | 面向产品/游戏策划的玩法规则，而非实现细节 |

### 0.3 内容标记

- **MVP**：计划纳入第一个可测试版本（尚未视为正式定稿）。
- **TBD**：待策划确认，不是已确定的数值或最终规则。
- **Later**：未来候选功能，不应直接纳入 MVP 开发。

本文不修改现有 DDL。新增玩法如需字段或数据结构，应在规则定稿后另行设计迁移。所有示例参数仅用于理解，不应用作生产默认值。

## 1. 游戏概述

| 项目 | 草案 |
|---|---|
| 项目名称 | 雾海诸邦（暂定） |
| 游戏类型 | 异步实时多人在线 SLG |
| 核心体验 | 领地经营、资源积累、部队筹划、战争与联盟 |
| 平台 | PC 网页优先，兼顾移动端 H5 |
| 视觉风格 | 像素城镇、像素战略地图、现代网页管理 UI |
| 目标时长 | 单次上线约 3～10 分钟；长时间指令可以离线完成 |
| 世界结构 | 多个彼此独立的游戏世界，每个世界拥有自己的赛季 |
| 时间机制 | 真实自然时间 1:1，正式世界不加速；离线期间继续推进 |
| 自然四季 | 春、夏、秋、冬随真实公历日期切换；同一世界统一季节 |
| MVP 地图 | 128×128 方格地图；坐标从 (0,0) 开始 |
| MVP 赛季 | 建议 30 天测试周期，正式赛季长度 TBD；与自然四季独立 |
| 初期规模 | 建议 100～500 人单世界测试，实际规模由测试验证 |

### 1.1 设计目标

1. **可规划**：玩家需要决定优先升级什么建筑、何时训练部队、是否发起远征，而不只是持续点击升级。
2. **有代价**：军事扩张消耗资源、时间和兵力；空城出征、过度掠夺及不合理的行军计划会带来风险。
3. **异步公平**：离线期间世界继续运行，但避免将半夜起床、高频刷新、自动化脚本变成必需策略。
4. **长期合作**：通过共同目标和联盟组织，使不同类型玩家都能贡献力量。
5. **可恢复**：受到攻击会蒙受损失，但 MVP 不允许玩家被摧毁最后一座城镇，保留继续发展的机会。
6. **自然演进**：真实时间和四季变化使世界具有持续性；玩家能观察季节变化，并逐步形成面向未来季节的经营规划。

## 2. 核心玩法循环

```mermaid
flowchart TD
 A[上线查看城镇状态和战报] --> B[分配已有资源]
 B --> C[升级资源与军事建筑]
 B --> D[训练及调配部队]
 C --> E[资源产能提升]
 E --> B
 D --> F[查看地图、侦察及选择目标]
 F --> G[提交攻击、掠夺或拓荒指令]
 G --> H[真实时间经过，玩家可离线]
 H --> I[到达后结算并返回]
 I --> J[伤亡、战利品、报告或新城镇]
 J --> A
 J --> K[联盟协作与下一轮策略]
 K --> B
```

玩家的主要决策矛盾：

- 经济建设 vs 军事投入；
- 提升单城产能 vs 开拓分城；
- 进攻获取收益 vs 留兵防御；
- 短距离高频行动 vs 长距离高价值行动；
- 独立发展 vs 联盟合作。

## 3. 世界观、阵营与玩家身份

### 3.1 世界观（暂定）

雾潮不断从海上侵袭大陆，古代遗迹与魔晶矿影响土地及各阵营的发展。玩家作为新兴领主，在各自的初始领地建立据点，逐步发展城镇、军队与联盟，在有限资源和不断变化的区域竞争中争取生存与优势。

### 3.2 阵营设计

| 阵营 | 特色方向（TBD） | MVP 状态 |
|---|---|---|
| 曜石王国（人族） | 均衡发展、城镇建设、重装部队 | 候选初始阵营 |
| 苍林议会（精灵族） | 森林、机动、远程与侦察 | 候选初始阵营 |
| 赤岩氏族（兽人族） | 强势进攻、部队数量、山地生存 | Later 候选 |
| 永夜王庭（亡灵族） | 魔晶、消耗战、召唤主题 | Later 候选 |

MVP 建议先选两个阵营，每个阵营约 6 类兵种。阵营差异应体现为战略取舍，而不是某一阵营全属性更高；建筑大部分共享，兵种与少量效果可不同。具体阵营选择、独特建筑和属性差异 TBD。

一个玩家账号可参与多个世界；同一世界只拥有一个领主身份。领主加入世界后选择阵营并获得一座首都、初始建筑及基础资源。该世界中阵营暂不可切换，不限制不同世界的选择；初始资源、首都分配规则、新手保护期限 TBD。

## 4. 世界地图与领地

### 4.1 地块

世界地图采用二维方格。每个地块具有唯一坐标、地形、可建城标志，以及可配置的资源倾向；有城镇的地块显示城镇及可公开的归属信息。

| 地形 | 玩法方向 | 可建城建议（TBD） |
|---|---|---|
| 平原 | 粮食、适合发展 | 是 |
| 森林 | 木材优势 | 是 |
| 丘陵 | 石料优势 | 是 |
| 山地 | 铁矿优势 | 由地图配置决定 |
| 荒地 | 魔晶倾向 | 由地图配置决定 |
| 水域 | 形成自然边界 | 否 |

地形加成最终如何计算（建城基础产率或建筑产量倍率）TBD。MVP 的水域不能作为建城或陆军行军目标；路径穿越水域、绕路与地形移动代价待细化。现有直线行军原型仅表示路线，不等于实现地形寻路。

### 4.2 地图操作

- 拖拽、缩放、坐标定位、选择地块、查看城镇；可通过缩略图导航。
- 城镇标志以像素图形显示；所有权、阵营和联盟可采用不同标识。
- 地形、植被和城镇场景按当前自然季节切换像素图集或配色；冬季雪景不改变地块坐标、基础地形和已有建筑归属。季节美术表现见第 13.2 节。
- 选择空地可发起拓荒；选择合法城镇可发起侦察、攻击或掠夺。
- 行军路线和预计抵达时间用于展示自身的进行中任务；其他玩家可见的信息遵循战争情报规则，不能默认显示所有敌方部队的详细兵力。
- 现有地图原型里的中立城镇和四个阵营标识是美术/交互示意，不代表四阵营或 NPC 城镇已纳入 MVP。

### 4.3 城镇体系

一个领主可拥有一座首都及若干分城。资源、建筑、驻军和生产队列按城镇独立管理，不能无条件共享资源或兵力。MVP 每地块最多一座城镇，不支持占领、摧毁或转让城镇；城镇上限、首都和分城资源差异、分城互通以及扩张成本 TBD。

## 5. 资源与经济系统

### 5.1 五类资源

| 资源 | 主要产出建筑 | 主要用途（示例） |
|---|---|---|
| 木材 | 伐木场 | 建筑、弓箭、普通部队 |
| 石料 | 采石场 | 城堡、仓库、城墙 |
| 铁矿 | 铁矿场 | 武器、护甲、重装部队 |
| 粮食 | 农田 | 建造及训练成本 |
| 魔晶 | 魔晶矿 | 魔法塔、法师及高阶发展 |

先不增加黄金、货币兑换、玩家市场、跨城资源运输和持续军粮消耗。MVP 食物是正常消耗资源，不会因为离线而触发士兵饿死。

### 5.2 资源规则（RES）

- **RES-01 / MVP**：资源依真实时间自动生产，玩家离线期间仍增长；产率由已生效的建筑等级、地块加成及世界规则决定。季节经济加成启用后，按自然季节生效并在季节边界分段结算（具体倍率 TBD）。
- **RES-02 / MVP**：每种资源有仓储容量，达到上限后停止增加该资源；木材、石料、铁矿分别使用相同的单项仓储上限，粮食与魔晶有独立容量。
- **RES-03 / MVP**：建造、升级、征兵或拓荒的资源成本必须在接受指令时扣除；不足则拒绝提交，不得形成负库存。拓荒若通过消耗单位体现成本，额外资源费用 TBD，不重复扣费。
- **RES-04 / MVP**：升级资源建筑完成时，产率才改变；仓储容量变化同样在升级完成后生效。
- **RES-05 / MVP**：掠夺在抵达时从守方可掠夺余额中扣除，在攻方返回城镇后实际入库；在途战利品暂不可花费。
- **RES-06 / TBD**：资源的初始量、每小时产量、保护储量、战损后恢复速度、各等级成本曲线。

示例：某城镇当前木材 500，产量每小时 100，容量 2,000。三小时内没有其他变动，木材为 800；若已达到 2,000，后续溢出产出不累计。此例不作为正式数值。

### 5.3 年度经济与粮食收入（ANN）

**已确认设定**：按照游戏世界的真实自然日历，每年设置两个关键收入月份。

| 自然月份 | 收入事件 | 玩法方向 | 待细化 |
|---|---|---|---|
| 4 月（春季） | 经济收入 | 年度财政与经济规划，可用于安排建设及军事投入 | 经济收入的具体类型（如税收、货币或已有资源）、来源、结算日、是否分批发放、计算方式及归属粒度 |
| 10 月（秋季） | 粮食收入 | 秋收与过冬储粮的重要节点 | 粮食与农田、地块、等级等的关系；结算日、是否分批发放、容量及损耗规则 |

- **ANN-01 / 已确认**：4 月为经济收入月份，10 月为粮食收入月份，以世界统一自然时区的公历日期为准；每个自然年重复，不因游戏赛季重置而改变月份。
- **ANN-02 / TBD**：上述收入是一次性年度结算、当月分批到账，还是当月产出变化；不在本次修改中假定具体日期或发放方式。粮食收入与现有平时农田自动产粮如何衔接、经济收入是否需要新增货币资源，均待确认；原有持续生产规则暂保留，不认为年度收入已经落地。
- **ANN-03 / 待细化原则**：年度收入一旦确定，所有符合条件的领主或城镇应依据规则在自然时间结算，玩家无需在线领取；应明确中途加入、分城启用时间与赛季结束等边界条件。收入结算需防止同年度同一收入批次重复发放。

## 6. 城镇建设

### 6.1 建筑清单（BLD）

| 建筑 | 功能 | 解锁/升级方向 |
|---|---|---|
| 城堡 | 城镇发展核心 | 解锁其他建筑及等级门槛 |
| 伐木场 | 木材生产 | 提高木材小时产量 |
| 采石场 | 石料生产 | 提高石料小时产量 |
| 铁矿场 | 铁矿生产 | 提高铁矿小时产量 |
| 农田 | 粮食生产 | 提高粮食小时产量 |
| 魔晶矿 | 魔晶生产 | 提高魔晶小时产量 |
| 仓库 | 木材、石料、铁矿存储 | 提高各资源容量 |
| 粮仓 | 粮食存储 | 提高粮食容量 |
| 兵营 | 步兵、远程等训练 | 解锁兵种及训练效率 |
| 马厩 | 骑兵训练 | 解锁机动兵种及训练效率 |
| 魔法塔 | 法师训练 | 解锁魔法兵种；候选魔晶容量效果 |
| 城墙 | 城镇防御 | 提高防御加成 |

魔晶存储容量由哪座建筑提供（城堡/魔法塔/独立建筑）TBD；MVP 暂按魔法塔或城堡效果配置实现，避免未经确认增加第13座建筑。所有建筑均通过规则表配置；等级上限建议 15，具体成本、时间、效果 TBD。

### 6.2 建造与升级规则

- **BLD-01 / MVP**：每城每类建筑最多一座，建筑槽位固定；0级表示未建成，后续可升级。
- **BLD-02 / MVP**：检查前置建筑等级、资源、等级上限与队列权限，通过后即扣费并创建订单。
- **BLD-03 / MVP**：同一城镇一条建筑队列，同类订单按提交顺序串行执行；与征兵队列并行。队列最大长度 TBD。
- **BLD-04 / MVP**：同一建筑存在未完成订单时，不允许再次提交升级。建筑完成前保持原有等级与效果；完成后才生效。
- **BLD-05 / MVP**：不支持取消订单、降级和拆除；后续可讨论排队取消与退款策略。

### 6.3 建筑配置模板（后续细化）

| 建筑ID | 等级 | 木材 | 石料 | 铁矿 | 粮食 | 魔晶 | 建造时长 | 前置条件 | 效果 |
|---|---:|---:|---:|---:|---:|---:|---|---|---|
| LUMBER_CAMP | 1 | TBD | TBD | TBD | TBD | TBD | TBD | TBD | 木材产量 TBD |
| LUMBER_CAMP | 2 | TBD | TBD | TBD | TBD | TBD | TBD | TBD | 木材产量 TBD |

## 7. 兵种与军队

### 7.1 兵种角色

| 兵种角色 | 定位方向 | 相对特点（待数值验证） |
|---|---|---|
| 步兵 | 基础主力、防守与消耗 | 成本较低、攻守适中 |
| 远程 | 输出与城镇防御 | 对某些近战兵种形成克制 |
| 骑兵 | 快速突袭、掠夺 | 速度、携带能力突出 |
| 法师 | 魔幻高阶战力 | 魔晶成本高、特殊克制方向 |
| 攻城兵 | 对防御工事发挥优势 | 慢速、成本较高；MVP 不破坏建筑 |
| 拓荒者 | 建立分城 | 战斗能力弱，拓荒成功时消耗 |

侦察可由具有侦察资格的既有兵种执行，是否增加专门侦察兵种 TBD。攻城兵在 MVP 仅作为战斗参数/防御克制候选，避免实现破坏城墙与城镇建筑。英雄、装备、技能、部队实时微操为 Later。

### 7.2 单位配置模板

| 参数 | 描述 |
|---|---|
| faction / troop_code | 阵营与兵种唯一编码 |
| attack / defense | 攻击、防御基础数值 |
| speed_tiles_per_hour | 每小时移动的地图单位 |
| carry_capacity | 单位携带战利品的容量 |
| resource_cost | 每个单位的五类资源成本 |
| train_seconds | 每个单位训练所需的基础时间 |
| training_building / requirements | 训练建筑及解锁条件 |

额外兵种克制、生命/伤害类别、侦察能力等规则均 TBD；如果后续增加独立字段，需评估配置结构或数据库版本的变化。

### 7.3 征兵与军队管理（TRP）

- 校验训练建筑、兵种所属阵营、资源、数量和前置条件；接受训练指令即扣费。
- 每城共享一条训练队列（兵营、马厩与魔法塔暂不分别建立队列），与建筑队列可并行。
- 训练整批完成时一次性增加可用驻军；未完成单位不能派遣。
- 出征时所选兵种与数量从驻军转为在途部队；驻军不足则不能下达命令。
- 行军中部队不能再次派遣或参与出发城镇防守；返程后存活士兵重新成为该城镇驻军。
- 暂不支持自由合并多个在途军队、兵力跨城驻防、援军与调兵；后续由联盟玩法扩展。

## 8. 军事指令与行军

### 8.1 指令类型（MRC）

| 指令 | 目标 | 主要效果 |
|---|---|---|
| ATTACK 攻击 | 符合规则的其他城镇 | 战斗结算，目的为削弱守军；是否附带掠夺 TBD |
| RAID 掠夺 | 符合规则的其他城镇 | 战斗或风险结算，存活部队可带回一定资源 |
| SCOUT 侦察 | 可侦察的其他城镇 | 生成情报报告，不默认携带掠夺资源 |
| FOUND_CITY 拓荒 | 合法空地 | 到达后校验并创建新城，成功消耗拓荒部队 |

### 8.2 行军规则

- **MRC-01 / MVP**：指令确认前显示起点、目标、出征兵力、预计到达时间、预估返回时间和风险提示。
- **MRC-02 / MVP**：建议直线距离与编队最慢兵种速度计算基础行军时间，不以客户端时间决定结果；地形修正、速度倍率和最短行军时间 TBD。
- **MRC-03 / MVP**：指令成功后部队即离城，真实时间推进，玩家离线不影响出征。
- **MRC-04 / MVP**：抵达时读取当时真实目标状态，不冻结出发时侦察结果。目标无效、进入保护等异常时执行约定的返回规则，不占用或复制兵力。
- **MRC-05 / MVP**：结算完成后若有存活部队，进入返程；返回完成后再交付士兵与战利品。全军覆没直接完成。
- **MRC-06 / TBD**：撤回与改向（第一版暂不支持）、返程速度变化、最大同时出征数、最大出征距离、目标失效的详细分类及返程规则。

```mermaid
stateDiagram-v2
 [*] --> OUTBOUND: 发起指令
 OUTBOUND --> RETURNING: 到达并结算 / 目标无效
 OUTBOUND --> COMPLETED: 全军覆没 / 成功拓荒
 RETURNING --> COMPLETED: 返程入库
 COMPLETED --> [*]
```

**示例（仅演示节奏）：** 12:00 从首都派出部队，15:00 抵达并自动结算，预计18:00返回。玩家在整个下午不需要保持浏览器开启，重新登录可以查看结果。

## 9. 战斗、情报与战报

### 9.1 战斗规则（BAT）

战斗采用服务端一次性数值结算，客户端不进行实时操作。前端可以根据战报播放短动画，但动画不能改变结算结果。

基本输入：攻方在途部队、守方当时驻军、双方兵种属性、城墙及已生效防御效果、战斗模式和规则版本。必要时使用固定随机种子。

基本输出：胜负或平局、双方损失、进攻方剩余兵力、可携带战利品、详细战报；城镇所有权不变。

- **BAT-01 / MVP**：以抵达时的已生效游戏状态计算双方战力。已派出的部队不参与守城。
- **BAT-02 / MVP**：结果应可解释、可复现；相同规则版本和输入下不允许客户端决定结果。
- **BAT-03 / MVP**：资源掠夺受守方可掠夺资源、保护储量规则及存活攻方携带容量共同限制，不能形成负库存。
- **BAT-04 / TBD**：攻击与掠夺的伤亡差异、胜负公式、类型克制、城墙加成、资源分配顺序及随机因素；不要提前固化复杂公式。
- **BAT-05 / MVP**：不破坏建筑、不占领城镇、不消灭玩家账号，不把全部防守战力自动归零。
- **BAT-06 / TBD**：是否显示来袭警告、来袭情报的详细程度及触发时间，建议 MVP 至少提供自己城镇的来袭倒计时和战后通知，以免长时间在线成为必需。

### 9.2 侦察规则（SCN）

侦察部队抵达时生成目标的部分情报，例如资源区间、可见驻军、建筑/城墙等级；详细结果由侦察和反侦察规则决定。侦察结果标明观察时间，并不保证未来仍准确。反侦察失败、损失、情报精度、守方是否收到警报均 TBD。普通世界地图不应暴露其他城镇全部私有经济数据。

### 9.3 战报与通知（RPT）

- 每次攻击/掠夺/侦察产生对应类型的不可变报告；记录逻辑发生时间、参与方、地点、结果、可见的兵力或资源变化。
- 玩家可查看属于自己的报告；向对手显示的字段根据情报与战报权限决定，不默认完全公开。
- 建筑完成、训练完成、侦察结束、战斗结果、部队归来、拓荒结果是主要通知类型。
- 战报列表、未读标识及通知方式 TBD；现有数据库可支持战斗/侦察报告，但通用通知中心属于后续设计，不在本草案中新增表。

## 10. 分城拓荒与联盟

### 10.1 分城拓荒（EXP）

达到前置条件后，领主训练拓荒部队，选择可建城的未占领地块，派出拓荒指令。到达时再检查地块可用性、城镇上限及规则要求。成功创建新城并消耗相应拓荒者；冲突时最先满足结算规则的合法指令获得地块，其余队伍返回。新城初始建筑、资源、首都等级门槛和最多城镇数量 TBD。

### 10.2 联盟（ALY）

| 功能 | MVP 规则 |
|---|---|
| 创建 | 任一满足条件的领主创建联盟，名称与简称在世界内唯一 |
| 加入 | 玩家申请或受邀加入；初版可使用简化审批流程，完整申请记录另行设计 |
| 身份 | 盟主、官员、成员三类角色，权限清单 TBD |
| 退出 | 成员可退出；盟主退出须先移交或解散（细节 TBD） |
| 人数 | 每个世界玩家同时只属于一个联盟；人数限制 TBD |
| 协作 | 共享公开领地信息与沟通，联盟共同规划进攻和发展；援军、资源共享为 Later |

盟友之间能否攻击、退盟冷却期、联盟排行榜和结盟敌对关系 TBD。联盟成员信息可通过现有 `alliance`、`alliance_member` 表保存；若增加审批、申请历史、盟战或聊天，需新增对应设计，不把这些功能默认为已实现。

## 11. 公平性、保护及赛季目标

### 11.1 新手、离线与反骚扰（SAFE）

- **MVP 建议**：先定义新手保护策略；受保护玩家的攻防是否允许、主动进攻是否提前解除保护、保护结束时对已在途指令的影响，均 TBD，需与行军和战斗规则一并确认。
- **MVP 建议**：设置适当的反复掠夺限制或最低资源保护，避免弱势玩家长期无法恢复；具体频率与规则 TBD。
- 不要求在线防御；防守方依据实际驻军及建筑自动结算，离线并不自动获得无敌，也不丢失正常的资源生产。
- 防止重复提交、资源复制、多开脚本刷资源与异常协作；正式运营的账号风控及内容治理另行制定。
- MVP 暂不提供付费战力、付费加速或抽卡；后续收入方式单独讨论。

### 11.2 赛季（SEA）

MVP 测试赛季用于验证从开荒、发展、出征到联盟协作的核心循环，不承诺完整终局奖励系统。**游戏赛季是竞争周期，自然四季是真实公历周期；赛季开始或结束均不重置自然季节。** 30 天测试赛季不一定覆盖四季，可使用隔离测试环境的可控时钟验证四季切换。若正式世界需要完整体验一年四季，需评估长期开放或至少覆盖完整年度的世界周期，正式赛季/世界存续及跨赛季继承规则 TBD。

| 阶段 | 玩家目标 |
|---|---|
| 开荒期 | 发展首都、了解地图、建立基础经济与防御 |
| 扩张期 | 训练军队、开拓分城、建立联盟、争取区域优势 |
| 竞争期 | 协同出征、资源调度、区域战略与赛季目标 |
| 赛季结束 | 停止新指令，对既定规则下的结果进行封存和总结 |

**Later 原创赛季目标候选**：雾潮侵袭会在世界中产生古代遗迹或魔晶共鸣点，各联盟需争夺并维持一定数量的关键区域，在有限时间内完成共同的防雾目标，形成战争和协作的终局体验。胜利条件、积分、占领连续时长和 PvE/PvP 比重均 TBD，不照搬参考游戏的具体终局内容。

MVP 的定期测试排行榜可以考虑按城镇发展、军事成就、拓荒和联盟贡献展示，但评分规则及最后一刻在途任务如何处理必须先定稿，暂不承诺正式赛季结算功能。

## 12. 主要游戏界面与玩家操作

| 页面 | 主要信息和操作 |
|---|---|
| 世界选择/创建领主 | 选择世界、阵营及领主名，进入首都 |
| 城镇总览 | 资源库存/产率/容量、已建建筑、驻军、队列倒计时 |
| 建筑详情 | 当前等级、下级效果、成本、前置条件、升级提交 |
| 军事管理 | 已有及在训部队、兵种属性、选择出征部队 |
| 世界地图 | 地形、城镇、坐标、当前日期与自然季节及自己的行军状态；选择目标 |
| 指令确认 | 出发地、目标、兵力、时长、成本/限制及风险 |
| 战报及事件列表 | 完成事件、战斗结果、侦察信息、返回/拓荒状态 |
| 联盟 | 联盟信息、成员与基础管理 |

所有命令应明确展示提交成功后的完成时间和当前进行中的状态。页面刷新、离开、关闭浏览器不等于取消命令。动画和倒计时仅为表现，业务完成由服务器权威状态决定。

## 13. 真实时间、自然四季与玩法一致性

### 13.1 真实自然时间（TIME）

- **TIME-01 / 已确认**：正式游戏世界时间与现实时间保持 1:1。现实经过 1 秒，游戏世界经过 1 秒；一小时行军意味着现实等待一小时。资源生产、建造、训练、行军、战斗和返程全部按真实时间推进，不采用加速游戏日或压缩自然年。
- **TIME-02 / MVP**：世界持续运行，玩家下线、关闭网页、跨设备登录均不停止时间。客户端倒计时仅用于显示，服务器时间是权威时间，不接受修改客户端时间加速任务。
- **TIME-03 / MVP 建议**：服务器以 UTC 存储时间，世界使用统一的自然日历时区，初期暂建议 `Asia/Shanghai`（UTC+8）。自然日期与季节按世界时区计算，不随玩家设备所在地或时区变化；未来多世界时区可配置，具体规则 TBD。
- **TIME-04 / MVP**：测试环境可注入可控时钟，验证未来日期及季节切换，但不得将测试加速或时间跳跃带入正式游戏世界。同一正式世界的时间倍率为 1.0。
- **TIME-05 / Later 候选**：可基于自然时间表现昼夜光照变化；日出/日落计算、时间段与玩法影响 TBD，不构成第一版必须完成的规则。

### 13.2 自然四季（NAT）

- **NAT-01 / 已确认**：世界必须有春、夏、秋、冬四季变化，并跟随现实自然时间；每年循环，不随玩家进入游戏或竞争赛季开始而重置。
- **NAT-02 / 暂定规则**：采用北半球公历气象季节划分，在世界统一时区对应月份首日 00:00 切换。是否改用天文季节、节气或其他地区日历 TBD；不引入虚构的四天/四周季节轮转。

| 自然季节 | 暂定日期范围（每年） | 像素场景表现（MVP） | 玩法影响候选（TBD） |
|---|---|---|---|
| 春季 | 3月1日—5月31日 | 新绿、花芽、河岸春草 | **4 月经济收入（已确认）**；农田恢复、森林生长、拓荒条件（TBD） |
| 夏季 | 6月1日—8月31日 | 茂密植被、明亮草地、浓绿森林 | 生长旺季、远征条件或魔晶变化 |
| 秋季 | 9月1日—11月30日 | 金黄树叶、成熟农田、暖色地形 | **10 月粮食收入（已确认）**；秋收与储备规划 |
| 冬季 | 12月1日—翌年2月末 | 积雪、枯树、寒色城镇、水域冬季表现 | 资源产出、行军条件、防御与储备压力 |

- **NAT-03 / MVP**：世界地图与城镇界面显示服务器自然日期、当前自然季节、距离下一季的时间；使用同一套地块坐标和建筑状态，按季节切换像素图集、配色及装饰。正式美术资产未完成前可使用四套占位纹理/配色验证。
- **NAT-04**：已确认每年 4 月经济收入、10 月粮食收入（见第 5.3 节）。除此之外，四季是否影响各类资源产量，以及对行军速度、战斗、防御、地形可通行性的影响，由策划另行定义（TBD）。建议先实现自然季节视觉变化和规则配置入口，不先硬编码强制经济惩罚或新增资源；未配置的季节效果使用中性值（倍率 1.0）。
- **NAT-05 / MVP**：在季节切换前已开始的建筑、训练、行军任务，默认继续按提交时确定的完成时间；季节影响新命令的规则或对在途任务的动态影响需单独确认。不得无提示更改已承诺的到达时间。
- **NAT-06 / MVP**：自然季节不改变城镇所有权、队列或驻军，不清空资源，不自动重建地图；环境表现由自然时钟驱动，所有同世界玩家看到相同季节。

### 13.3 跨季节、离线与事件结算

- 建设、训练、行军、返回等在服务端记录计划生效时间。
- 游戏结果由逻辑事件顺序决定，不按玩家刷新页面先后决定。季节边界以世界日历为准；若启用季节玩法效果，建议在该边界先按旧产率结算至切换时刻，再使新季节规则生效。其余同一秒事件优先级暂定：建筑完成 → 训练完成 → 部队返回 → 行军抵达；同类型事件再按稳定顺序。
- 例如冬季于 12月1日 00:00 开始，玩家在11月30日 23:00至12月1日01:00未上线。若粮食季节产率发生变化，则前一小时按秋季产率，后一小时按冬季产率结算，不能将冬季倍率追溯至11月30日。具体倍率 TBD。
- 同一秒的实际队列顺序可以影响防守状态。例如守军训练在敌军抵达同一秒完成，应先补充驻军再结算战斗。
- 离线或服务端延迟不改变原本应发生的逻辑事件时间；跨多次季节切换时仍应按自然日期分段处理。保护、赛季结束和世界维护策略需继续细化。
- 数据库 V0.1 暂不另建自然季节状态表；季节可从世界自然时间推导。若后续配置季节产率、任务规则或需持久化季节边界事件，再评估 `cfg_ruleset`、世界配置和事件调度的迁移，不能默认现有结构已经支持季节经济结算。4 月经济和 10 月粮食收入的准确结算机制确定后，还需评估年度收入事件、幂等键、收入流水及是否新增货币资源；本次不修改 DDL。

## 14. MVP 验收与后续任务

### 14.1 需要先完成的玩法闭环

| 优先级 | 验收场景 |
|---|---|
| P0 | 玩家可加入测试世界并得到唯一首都；地图可浏览、选择坐标，显示自然日期与当前季节；使用可控测试时间验证四套季节表现 |
| P1 | 城镇按真实时间离线产生资源，能提交建筑升级，升级后产率变化；季节切换不重置库存或订单，启用季节资源效果时验证跨季节分段结算 |
| P2 | 玩家训练兵种，批次完成后驻军增加，两类队列互不阻塞 |
| P3 | 玩家派遣驻军到其他城镇，自动战斗并生成报告，存活部队正确回城 |
| P4 | 拓荒部队占用一个合法空地创建分城；可创建、加入及退出联盟 |
| P5 | 新手保护及基本平衡策略得到验证，测试赛季可稳定运行 |

### 14.2 策划待办清单（建议按顺序细化）

| 编号 | 待细化问题 | 关联章节 | 状态 |
|---|---|---|---|
| TBD-01 | 正式游戏名称、阵营选择、阵营差异、初始资源 | 3 | 待确认 |
| TBD-02 | 地图区域、首都分布、地形与可建城规则 | 4 | 待确认 |
| TBD-03 | 资源产出、容量、成本曲线、保护储量 | 5 | 待确认 |
| TBD-04 | 建筑等级、前置关系、耗时、收益与队列上限 | 6 | 待确认 |
| TBD-05 | 两阵营兵种表、属性、成本、训练和克制关系 | 7 | 待确认 |
| TBD-06 | 行军公式、地形影响、返回规则、并发出征限制 | 8 | 待确认 |
| TBD-07 | 战斗公式、攻击 vs 掠夺、损失及战利品计算 | 9 | 待确认 |
| TBD-08 | 侦察机制、情报可见性、战报及来袭通知 | 9 | 待确认 |
| TBD-09 | 拓荒门槛、城镇数量上限、联盟规则 | 10 | 待确认 |
| TBD-10 | 新手保护、反骚扰、弱势恢复、账号公平规则 | 11 | 待确认 |
| TBD-11 | 赛季时长、胜利条件、评分、赛季结束与在途事件 | 11 | 待确认 |
| TBD-12 | 原创魔幻玩法（雾潮、遗迹、世界事件等）及上线节奏 | 11 | Later |
| TBD-13 | 世界统一时区、自然四季的精确定义、四季美术资产与昼夜表现 | 13 | 待确认（真实时间 1:1 和四季变化已确认） |
| TBD-14 | 季节经济、行军、防御及地形效果；生效边界与正式世界存续周期 | 11、13 | 待确认 |
| TBD-15 | 4 月经济收入和 10 月粮食收入的具体发放日、收入类型、发放机制、计算公式及与持续资源生产的关系 | 5、13 | 待确认（收入月份已确认） |

### 14.3 后续建议拆分的数值文档

- `BALANCE_RESOURCE.md`：资源与生产曲线。
- `BALANCE_BUILDING.md`：建筑等级、费用、时间、前置和效果。
- `BALANCE_TROOP.md`：各阵营兵种、成本、训练速度及克制关系。
- `RULES_COMBAT.md`：交战、伤亡、掠夺、侦察与战报的计算规则。
- `RULES_WORLD_SEASON.md`：地图、扩张、保护、真实自然时间、四季变化与游戏赛季终局。

以上名字为建议占位，不需要立即创建空文件。本文后续优先收敛核心经济和出征战斗规则，再完善魔幻机制与长期赛季玩法。

## 15. 版本记录

| 版本 | 日期 | 说明 |
|---|---|---|
| V0.1 | 2026-12-11 | 从前期产品方案、Handoff、数据库和地图原型整理出玩法框架；待数值策划及用户确认 |
| V0.1-R1 | 2026-12-11 | 确认正式世界按真实自然时间 1:1 运行；增加自然四季、季节美术、跨季节结算及待定规则，并明确与游戏赛季的区别 |
| V0.1-R2 | 2026-12-11 | 确认每年 4 月经济收入、10 月粮食收入，补充年度收入规则与待确认项 |
<!-- END SLG_GAMEPLAY_SPEC_v0.1.md -->
