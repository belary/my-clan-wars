# 世界通知与游戏百科接手 · 2026-12-27

**进度 7/8，W08 已验收。** 当前集成分支为 `feat/w07-world-features-integration`，以 `c5fd184`（Actor 12/12、M16、MySQL v16）为基线，包含 `3c0ba40` 的独立模块。[实施清单](../plans/2026-12-27-world-features-implementation.md#checks) · [W07 验收](../VALIDATION.md#w07) · [W08 验收](../VALIDATION.md#w08)。

<a id="w07-play"></a>

## 试玩世界动态与游戏百科

在 W07 集成工作树根目录启动，复用 [启动手册](../STARTUP_AND_UPGRADE.md#手动启动) 的独立 v16 四资源试玩库、世界和开发玩家。空库先按手册迁移并运行 `init-mist`，保留返回的 `world_id`、`faction_id` 和 `player_id`。试玩所需的 `island.js`、`world.js`、`village.js` 和 `cc0/` 放在工作树的 `.local/field-draft/`。

在本地 PowerShell 已设置独立库的 `SLG_DSN` 后执行以下命令。示例使用空闲回环端口 18077。开启世界动态的实例共用同一个独立密钥。

```powershell
$playerId = [long](Read-Host '输入观察玩家的 player_id')
@'
addr: 127.0.0.1:18077
worker: true
world_notices_enabled: true
encyclopedia_enabled: true
'@ | Set-Content .local/w07-play.yaml -Encoding utf8
$env:SLG_DEV_TOKEN = [guid]::NewGuid().ToString('N')
$env:SLG_WORLD_NOTICE_KEY = [Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
Write-Host "本次开发令牌 $env:SLG_DEV_TOKEN"
go run . -config .local/w07-play.yaml -action serve -player-id $playerId
```

1. 打开 [本机试玩页面](http://127.0.0.1:18077/play/)，填写世界编号、阵营编号、村名和开发令牌。已有城镇可用 `/play/?world=<world_id>&city=<city_id>` 返回。
2. 点顶部 **世界动态**。首次进入时静默载入本人入场后最近 20 条历史。保持页面在前台，让另一个新玩家加入同一世界，约 30 秒内可看到横幅与角标。要在同机模拟第二个身份，在另一个终端用同一独立库、同一测试世界名及不同的 `-player` 名运行 `go run . -action init-mist -world <世界名> -player w07-newcomer`。为返回的 `player_id` 用另一个回环端口、独立开发令牌和默认关闭的功能配置启动 `-action api`，再从该端口的试玩页建首都。
3. 点顶部 **游戏百科**。搜索「伐木场」并切换等级，查看相邻两级成本、工期和产量。选「兵种」，点当前阵营的兵种查看战斗参数和训练条件，点前置建筑跳到对应等级。

两个 YAML 开关可单独设置，默认均为 `false`。修改后重启同版 HTTP 进程并刷新页面。

## W07 接手点

- [配置与启动](../../config/config.go)、[认证路由](../../controllers/url.go)和[静态白名单](../../controllers/play.go)接入两项功能。试玩页从服务端接收开关，两个生产模块独立加载。
- [试玩入口](../../web/play/online.js)复用已有前台刷新节奏、真实 guide 和本城训练选项。通知处理和百科补充读取均沿用 W01 契约。

<a id="w08-replay"></a>

## W08 验证与复跑

W08 通过。新增 MySQL 语句分段统计、混合读写与小规模同秒跨页验证，以及 Chrome 前后台、掉线、单项 503 和换身份验证。开关配置与试玩步骤沿用 W07。实测数据、单轮波动和范围见 [W08 验收](../VALIDATION.md#w08)。

复跑使用单独的回环 MySQL 8.4.7，设置不含库名的 `SLG_TEST_DSN`。测试按用例创建和清理 `slg_test_*` 库。仅在该隔离实例上启用 Performance Schema 的 `events_statements_history_long`。浏览器用例需 Chrome、Playwright 和试玩资源，按 W07 的 `NODE_PATH` 与素材准备方式运行。

```sql
UPDATE performance_schema.setup_consumers
SET ENABLED='YES'
WHERE NAME='events_statements_history_long';
```

```powershell
$env:SLG_W08 = '1'
go test -p 1 -count=1 -v ./services ./internal/baseline -run '^TestWorldFeatures(SettlementIsolation|ReadCost|MixedCost)$'
$env:SLG_TEST_BROWSER = '1'
go test -count=1 -timeout 4m -v ./controllers -run '^TestMySQLWorldFeaturesPlay$'
```

原版比较用 `git archive c5fd184` 的副本与集成分支交替运行 `TestCityReadCost`。W09 从本分支开始分项关闭、全关、恢复与原构建回退演练。以下保留 v13 独立模块验收的历史现场。


**进度 5/8，W01、W03～W06 已验收。** [唯一清单](../plans/2026-12-27-world-features-implementation.md#checks)按项验收，每通过一项立即勾选并同步总数。W02 取消。W07 等待集成，W08、W09 未开始。此交接不计作 W09。

## 工作现场

在 D:/projects/my-clan-wars/backend-world-features 操作。分支 feat/world-features-20261227，基线 bc8b2c8。本次以独立功能分支本地提交保存 5/8 进度，未推送。只拉 main 或设计分支拿不到新增文件。接手先核对 git worktree list、git status -sb -uall、git log -1，避免丢弃未跟踪文件。

用户告知 M16 在另一任务执行。工作树隔离文件，Git 引用和机器资源仍共享。不得切换其他工作树分支、接入或清理其服务、数据库和日志。先确认长测和正式性能采样窗口已结束，再安排编译、浏览器或独立真库。未改 main、行军工作树、配置、迁移、生产路由、试玩入口、世界时间或业务数据。禁止复用 3308、6379 和既有测试实例。

## 已有成果与证据

| 项目 | 位置与实测 | 未完成部分 |
|---|---|---|
| W01 | [接口契约](../plans/2026-12-27-world-contract.md)、[固定样本](../../web/play/world-features/contract.test.json)。核对服务字段，Node 断言跨世界过滤、同秒顺序、跨年和闰日通过 | W07 接入开关，当前无线上入口 |
| W03 | [只读查询](../../services/world_brief.go)、[HTTP 适配](../../controllers/world_features.go)。双实例轮换、倍率前后、分页、在途对账及执行计划通过 | 已新增[双 HTTP 实例](../../controllers/world_features_integration_test.go)与[分页和在途对账](../../services/world_brief_test.go)，后续补部署身份文件联验 |
| W04 | [动态组件](../../web/play/world-features/notices.mjs)。固定响应 Node 测试 7/7，含 10 秒超时后重试、三页让出、坏页保位、重连、403、重置上限、退避、销毁后迟到响应 | [双 API 浏览器测试](../../scripts/check-notice-api.js)通过。W07 在原页面传入真实 blocked 和 openMap 回调。切换身份必须 dispose |
| W05 | [百科抽屉](../../web/play/world-features/encyclopedia.mjs)。Node 测试 2/2。按配置 CSV 比对 25 个代码、375 个等级、7500 个工期及费用、人口。另测微单位、搜索、缺项和重复码 | [两阵营真库夹具](../../services/world_features_browser_test.go)已对接[浏览器脚本](../../scripts/check-world-features.js)，已核验两阵营已发布 guide、前置链和键盘操作。原页面回归留 W07 |
| W06 | [只读补充](../../services/mist_encyclopedia.go)和[真库测试](../../services/mist_encyclopedia_test.go)通过，Node 补充测试 3/3。实际效果与两种兵种投影通过浏览器核对 | W07 挂载时按身份与城市创建实例，退出或换版销毁，传入 readSupplement。无资料仍可读基本条目 |

[独立预览页](../../web/play/world-features/preview.html)只使用内置模拟响应和刻意缺项的目录，需在隔离静态测试环境加载 ES 模块。不要将预览页、测试文件或 JSON 夹具加入生产静态白名单。浏览器通过测试进程拦截加载。未保留截图，未做正式性能采样。

## 恢复顺序

1. 在本工作树运行以下轻量前端检查。空闲窗口再执行 Go 单测，确保环境未继承其他任务的服务地址。

```powershell
node --test web/play/world-features/notices.test.mjs web/play/world-features/encyclopedia.test.mjs
go test -count=1 ./services ./controllers -run '^TestNotice(Contract|HTTP)$'
```

2. 新建专用回环 MySQL，核对版本、UUID、独立数据目录、端口和绑定地址。只在子测试进程设置 SLG_TEST_DSN，无库名。internal/testdb 为每个用例随机建库。浏览器另需 SLG_TEST_BROWSER=1、本机 Chrome、Node 和可解析 playwright 的 NODE_PATH。遇 SKIP 不算通过。

```powershell
go test -p 1 -count=1 -timeout 120s -v ./controllers ./services -run '^Test(Notice.*|MySQL(WorldBrief.*|NoticeAPIs|WorldFeaturesBrowser|Encyclopedia.*))$'
```

3. [本轮验证记录](../plans/2026-12-27-world-verification.md)保留环境、失败原因、复测和限制。默认 Go 缓存曾拒绝访问，本轮在当前工作树设置 GOCACHE 为 .local/go-cache。浏览器测试只使用静态文件白名单和回环测试入口。
4. 本地 main 已通过 bfc73a3 合入 M16 的 6bc0f37，交接提交为 89401df。当前按用户安排优先在 main 进行 S 专项，W07 另开集成窗口。差异涉及 controllers/play.go、web/play/island.html、web/play/online.js。不能拿未提交行军代码覆盖本分支。恢复 W07 时先复核最新共享改动，按计划在独立集成分支接入。保留身份解析和严格参数白名单，两种模式都检查 after，通知与百科开关分别默认关闭。原静态页需显式允许 .mjs 模块和正确 MIME，禁止提供预览页和测试夹具。
5. 先测开关四组合、鉴权、出征确认及原回执恢复，再按 W08 独立做性能对照。W09 最后演练回退并补截图。当前功能未挂载，不需要改库、重启或操作其他工作树。
