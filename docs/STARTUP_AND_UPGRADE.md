# 雾海诸邦 · 启动与升级手册

适用于 Windows 本地开发、试玩和隔离环境打包。功能分支的 API、Worker、合并服务和金币管理命令要求迁移 **32**。日常功能开发从 `dev` 运行源码命令。 [包内启动清单](../deploy/START.md) · [办公室历史存档与构建](handoffs/2026-12-30-office.md#office-worktrees)

<a id="g18-play"></a>

## G18 开发库升级与求援

v32 增加一张求援表。升级已有 v31 库时先备份并停止使用该库的进程，在隔离副本用 v32 构建执行 `-action migrate`，然后用同一构建运行服务。首都与战略分城遭袭时，从预警选择一波求援。盟友在任一城查看求援，切首都预览援军并确认，战后分别核对援军和守城战报。 [G18 实测](VALIDATION.md#g18)

<a id="season-play"></a>

## 从首城开始的独立赛季

在 `dev` 运行 `.\scripts\play-season.ps1 -Action Start`。使用已有的便携 MySQL 8.4.7 程序和试玩素材。游戏监听本机 18018～18021，独立 MySQL 监听 13319，存档在 `.local/season-play/mysql-data`。A 的进程兼任 Worker，其他三个进程提供各自的试玩入口。

同一世界预备 A、B、C、D 四个本地账号，各按 `.local/season-play/accounts.json` 中的地址和令牌进入。首位玩家首次建城时，开始 168 游戏小时的赛季。四人均走正常开局，自己经营、建军和结盟。可安排 A–B 与 C–D 两盟，记录前期开工与军粮、第一座战略城、第一次协防和封榜结果。令牌只从本地文件查看。

首次启用共享倍速与金币时，先用 `.\scripts\play-season.ps1 -Action Stop` 停止这个独立环境，再用 `.\scripts\play-season.ps1 -Action Start -EnableSpeedAndGold` 接续同一存档。已有领主一次性补发 100 金币，新领主首次建城到账。金币可按原规则消费。已发放的批次通过流水识别，重跑初始化命令也只会发放一次。

首次启用从 1× 接续。可在城镇顶部「世界速度」选择 1、2、5、10、30、60×。四个入口共用同一倍率，赛季计时也随它推进。之后用普通 `-Action Start` 恢复，沿用四个账号、已选倍率和金币余额。 `-Action Status` 查看进程。关闭浏览器或停服期间，游戏时间仍按保存的倍率推进。 [玩法与数值笔记](LEARN_GAMEPLAY.md)

<a id="g17-play"></a>

## G17 开发库升级与调兵试玩

备份目标 v30 库，停止该库的 API 和 Worker，或停止合并服务。用 v31 构建在目标库执行 `-action migrate`，以同一构建启动游戏服务。v31 增加调兵表及事件约束，已有 G16 援军继续归队。优先使用独立试玩库。

拥有分城后，在首都打开「驻军总览 → 调兵到分城」。选兵并预览行程与粮力，再确认出发。分城的驻军总览可打开「从首都调兵」或「查看调兵记录」。调兵预计与敌军同秒时应争取提前抵达。入驻后对照两城驻军与净产。目标易主或接收粮力不足时，原队在记录里显示返程原因及预计时间。[G17 设计](plans/2027-01-01-g17-capital-to-branch-troop-transfer.md)

<a id="g16-play"></a>

## G16 开发库升级与试玩

备份目标 v29 库并停止旧 API、Worker 或合并服务。用 v30 构建迁移，再以同版启动。旧首都援军与无计划行军继续履约。使用 `-action init-mist -season-hours 72` 创建隔离赛季世界。两位同阵营玩家结盟，A 和对手 C 依次拓荒港口和要塞，B 留出分城名额。在联盟面板用坐标或战略城下拉框选目标，设定两波抵达时刻。双方各自预览编制并按建议时间确认。夺城后从计划卡片打开援军和市场，等反攻结算后核对兵力、到货及积分。见 [G16 设计](plans/2027-01-01-g16-alliance-operations-and-strategic-defense.md)。

<a id="g15-play"></a>

## G15 混编出征试玩

在独立 v29 世界登录，训练本阵营步兵和轻骑，并建成一级集结点。由地图或集结点打开普通攻击、袭掠或攻城，在两行填写人数。预览显示每类留守、队伍速度、负重、耗粮和时刻。确认后占一个攻击位。到期打开「行军与战报」查看双方伤亡，再点「查看本队去向」核对归队兵力、实收与溢出。建议用营地先做一趟，再用两会话比较玩家城攻守。见 [G15 算例](plans/2027-01-01-g15-mixed-marches-and-counters.md#3-可复算的同城对照)。

从早期 v29 切换时，先备份目标库，再停止使用该库的旧 API、Worker 或合并进程。用同一 G15 构建启动各角色。已有去程与返程继续履约。只要库里已经受理 v3 行军，就需要用能处理 v3 的构建继续结算和查报。见 [G15 验收](VALIDATION.md#g15)。

## G14 市场与商队试玩

为 G14 准备独立 v29 世界。v28 增加市场报价和商队表，v29 增加运输事件与资源流水约束。由 v27 或 v28 升级时先停目标 API 和 Worker，备份并在独立副本运行迁移。迁移后核对城市库存、结算水位和事件数量，再用 v29 构建运行同一库。原试玩服和存档继续配对原版本。

登录后打开「市场与商队」。市场完工后可向本人另一城混装发货，跨玩家补给需同盟且双方已脱离保护。交易页可挂牌、取消开放报价、预览并确认双向换货。运输记录区分去程、空返和归队，并列出每项实收和溢出。玩法数值、易主规则和四人试玩步骤见 [G14 设计](plans/2026-12-31-g14-market-and-caravans.md)。

## G13 赛季世界开局

在独立 v29 开发库使用 `-action init-mist -season-hours 72 -world mist-season -player player-a`。赛季时长默认建议 168 游戏小时，试玩可用 72 小时。用 `-season-harbor-vp`、`-season-fortress-vp`、`-season-temple-vp` 调整产率，省略时为 10、12、16。需要创建同一世界的其他开发玩家时，沿用同一世界名及配置，再替换 `-player`。首位玩家入场后开始倒计时。普通世界沿用不带赛季参数的命令。赛季世界推荐四人两盟，前三人各建一座战略城，第四人留出分城名额。保护解除后从世界地图发起攻城，赛季到期后在同一面板查看最终排名。四身份入口和试玩步骤见 [G13 验收流程](plans/2026-12-31-g13-strategic-cities-and-season-victory.md#6-地图与真实试玩)。

<a id="g12-play"></a>

## G12 攻城占领试玩

1. 用独立 v26 开发库启动同版 API 与 Worker。由 v25 升级时先停止旧进程并备份，迁移后核对原城市、在途队伍和战报。
2. 在同一测试世界中用三个玩家会话登录。甲先建分城，乙、丙在各自首都建好 1 级行宫和集结点，训练士兵并保留分城空位。
3. 等待占领保护结束。在地图的「世界目标」定位争夺城，分别预览并确认攻城。查看守方来袭。两支队伍可以同时在途，抵达才逐场结算。先到者攻下后，剩余队伍抵达会返回，原城主通过首都查看战报。
4. 按[验收清单](plans/2026-12-31-g12-siege-and-world-objective.md#6-验收清单)检查城主、城单、队伍和订单，再试一次夺回。集成复跑用 `TestMySQLSiege`、`TestG12Browser` 和 `TestG12Broker`，见 [G12 实测](VALIDATION.md#g12)。

<a id="g11-play"></a>

## G11 拓荒与分城试玩

1. 历史 G11 验收使用独立 v25 开发库和同版 API、Worker。由 v24 升级时先停旧进程并备份，迁移后核对版本、原城市与未结清事件。
2. 在首都升级主楼至 5 级，建造 1 级行宫。积攒木、泥、铁、粮各 300，在地图上选「可拓荒」草地，预览并确认。
3. 打开「行宫 · 拓荒」查看队伍进度。建成后点「前往分城」，用页面顶部的城镇选框切回首都。若地块已不可建，等队伍归队后查看实收和溢出，再选空地。
4. 在两城分别升级资源田。验证派队时开启试玩世界训练与行军接单，在两城各建集结点和训练设施，选择不同的合法目标。

验收复跑使用脚本创建的临时 MySQL 库。Chrome 需要 `SLG_TEST_BROWSER=1`、本地试玩素材和可解析的 Playwright。Pulsar 专项需要回环 `SLG_TEST_PULSAR_URL`。用例为 `TestMySQLSettlement` 系列、`TestG11Browser` 和 `TestG11Broker`。[实测记录](VALIDATION.md#g11)

<a id="g10-play"></a>

## G10 联盟与援军试玩

1. 在独立 v24 测试库准备三个相邻首都。A 与 B 使用同阵营，C 为进攻方。三人过新手保护期。打开该测试世界的行军接单，A 与 C 准备一级集结点和兵力。
2. 打开 A 的「联盟」，填盟名、简称与 B 的坐标，核对城名后建盟邀请。切到 B 的独立登录会话接受。A 预览并派出 3 名岩盾卫。两城相距 2 格时，走 20 游戏分钟到达，预计驻防 2 游戏小时后返程。A 按原来 3 人供粮，B 的可用兵上限及耗粮保持原数。
3. 若 B 有 3 名岩盾卫且没有城墙加成，让 C 的 5 名岩盾卫在驻防期间抵达。B 的战报显示本城损 2、援军损 1，A 的联盟面板显示本队余 2。
4. 在 A 点「撤回」或 B 点「遣返」，回程需再走 20 游戏分钟。A 归队 2 人后，每小时供粮从 3 降到 2。无人操作按原定时间离城和归队。刷新联盟面板可查看归队状态。

在 v23 独立库先停旧进程、备份、迁移到 v24，再以同版本 API 与 Worker 启动。日常试玩也可使用独立的新库。[验收记录](VALIDATION.md#g10)

<a id="g09-play"></a>

## G09 城市治理试玩

1. 用 v23 构建和独立库进入首都，打开「城市治理」。选择商业，核对资源栏每游戏小时的木材、黏土和铁产量。重登仍显示已选方针。
2. 满 1 游戏小时后免费切到军事。若该隔离世界已开放金币消费且余额充足，等待期间可用「花 1 金币立即切换」。确认回执后核对实际扣款与下次免费时间。
3. 进入一级兵营，将 3 人报价与普通方针的 900 游戏秒对比。军事报价为 810 秒。切回商业后再看已接订单，完工时间仍采用受理时的时间。

升级独立 v22 库前先停止旧 API 和 Worker。迁移到 v23 后用同版进程启动，核对原城市及在训批次。金币开放步骤见[试玩金币操作手册](#试玩金币发放与对账)，验证结果见 [G09 实测](VALIDATION.md#g09)。

<a id="g08-play"></a>

## G08 雾海探索试玩

1. 使用 v22 构建和独立测试库，登录首都。打开「世界地图」，用右上角「雾」按钮定位，再从雾海信号点「前往探索」。探索使用独立名额，每位玩家在每个世界可以完成一次。
2. 等 30 游戏分钟后打开原处，查看幽灵商船。如果在独立合并服使用 60× 开发时钟，等待约为现实 30 秒。可退出后重登继续。
3. 点「回收补给」获得最多 40 木材和 30 粮食，核对实收与溢出。也可以点「离开」，结束后仍可查看选择结果。[实测和对账](VALIDATION.md#g08)

<a id="g07-play"></a>

**G07 个人资源点试玩**　原验收使用 v21，当前 v29 独立库也可按以下路线试玩。迁移前先停止旧进程，迁移后使用同版 API 和 Worker。G06.4 复现仍需使用 `14b1558` 的 v20 构建。

1. 使用开启行军的独立开发世界，登录首都，确保集结点 1 级且有驻军。训练和建筑沿用 G06，也可直接派步兵。单机合并服可用开发时钟 60×。
2. 打开「世界地图」，点击绿底「铁」标记，选「采集铁矿」。选 2 名轻骑或 4 名步兵，点击「预览行军」，核对留守人数、预计带回 96 铁、余仓和归队时间。
3. 点击「确认采集」。返回资源田，打开「行军与战报 → 出征与来袭」，查看去程和返程货物。采集占一个攻击名额，同城一次一支，侦察独立。
4. 归队后点击「查看最近一次采集实收」，按木、黏土、铁、粮顺序查看实收和溢出。回到地图看恢复倒计时。同类从抵达起 4 游戏小时恢复，归队后可先换采其他资源。

<a id="g06-play"></a>

## G06 多兵种试玩

[G06.4 整体验收](VALIDATION.md#g06-4)在历史提交 `14b1558` 的 v20 独立库完成。日常开发试玩使用 v29 构建和对应 v29 的新库。复现 v19 → v20 迁移时，从两个隔离工作树分别构建 `baadb00` 和 `14b1558`，在新建 v19 库正常接单，停止旧合并服后再迁移启动 v20。新行军使用 `mist-battle-v2`，早期 v20 API/Worker 无法处理这一快照，切换前先停止旧进程。

1. 按[手动启动](#手动启动)准备新数据库和单世界本地合并服，确认 DSN 指向新库，开启该世界的训练和行军。可按[单世界本地调速](#单世界本地调速)使用 60×，浏览器登录首都。
2. 在村庄中心将主楼升至 3 级、集结点升至 1 级，在空地的「军事与防御」中建兵营 1 级、马厩 1 级。升级农场以维持净粮。按曜石路线先从「兵营训练」练 6 名岩盾卫，再从「马厩训练」练 2 名岩地轻骑。看「核对费用」和在训预留，完工后打开「驻军总览」核对两类兵。苍林路线的对应兵种为枝矛手、林径轻骑。
3. 打开「世界地图」，选一处盗匪据点，派 1 步兵侦察。情报抵达后从「行军与战报 → 战报」看「松散守军 · 轻骑攻击 +25%」，点「准备袭掠」，选择 2 轻骑。核对留守、负重和预计归队后确认。再从另一处哥布林营地派 3 步兵讨伐，可追加步兵侦察。在「出征与来袭」查看各队时间与独立额度。
4. 两支攻击队回来后，从各自战报点「查看本队去向」，查看携带、实收和溢出。验收路线在有仓容时，轻骑袭掠实收 112，步兵讨伐实收 72。双账户试玩可在保护期结束后点玩家城，先从侦察看驻军和资源档位，再分别看守方来袭与交战后的逐兵种战报。

下文的 G05/G03 历史试玩路线使用对应 v19 工作树。升级前先核对实际实例、库名与版本。

[办公室接手](handoffs/2026-12-28-office.md)只需先核对仓库与工具。以下迁移操作仅用于明确要升级的目标库。

<a id="actor-switches"></a>
<a id="城市事件推进开关v13"></a>

## 城市事件推进开关（v16）

[实施记录](plans/2026-12-27-march-settlement-implementation.md#checks)将功能验收与容量结论分开。四项均默认为 false，随进程启动读取，不改变世界的行军、训练或金币开关。

| YAML 顶层字段 | 进程 | 开启后的范围 |
|---|---|---|
| `city_actors` | API 和 Worker 分别设置 | 同城命令和事件串行，事务内校验版本，提交后复用建筑、驻军及订单。Worker 非 direct_consume 模式还按消息城市键轮转 |
| `actor_fencing` | API 和 Worker，依赖 `city_actors` | MySQL 两城一并领取，写入校验 owner、epoch、租期。异主城市让出并回查，API 可返回 503 queue_backlog，按原请求号重试 |
| `scan_burst` | Worker | 满页成功后最多连续处理 3 页，2 秒后停止开启新页，协调模式逐页确认，并按已提交的下一战时间提前唤醒 |
| `scan_dynamic` | Worker | 同一页按空闲槽领取城市，不改变 scan_workers、scan_events 和数据库连接数 |

先在隔离环境按需启用。[API](../deploy/api.yaml)和 [Worker](../deploy/worker.yaml) 使用同版程序。Redis 的 `redis.scan_enabled` 独立控制扫描协调。即使不启用 Actor，v16 写入也要核对有效归属，Redis 租约不能替代 MySQL 校验。

**撤回开关。** 停接新请求，停止领取新票，排空所有写入进程。等未结束的事务完成且旧票在数据库过期（租期 750 ms）。先关闭 `actor_fencing`，再按需关闭 `city_actors`、`scan_dynamic`、`scan_burst`，用与数据库 Schema 匹配的程序重启，检查旧队伍到达、返程和原号重放。保留数据库、订阅、事件与游标，不清空票表，不降级到 v13 二进制。关闭 Actor 不会切换世界的 Redis 缓存模式。

<a id="startup-checks"></a>

## 2026-12-24 · 启动前核对

1. 进入包含 `go.mod` 的 backend 仓库。用 `git status -sb` 和 `git rev-parse HEAD` 记录本机版本。切换电脑后分别确认存档所在实例、库名和玩家编号。Git 只同步已提交文件。
2. 只想检查已有服务时，使用[启动后验收](#启动后验收)的只读探测。快捷脚本会写库，默认的 13316 也可能已有存档。不要把 3308、预览库或历史测试端口当成空库。
3. 试玩前核对以下文件。前三个脚本和 cc0 图片在本机单独保存，缺失时从已知可用的同版素材副本补齐。不要复制整个 .local 目录或覆盖本机数据库。API 和 Worker 独立运行无需试玩素材。

```powershell
foreach ($file in 'island.js','village.js','world.js') {
    if (-not (Test-Path -LiteralPath ".local/field-draft/$file" -PathType Leaf)) { throw "缺少 $file" }
}
if (-not (Get-ChildItem .local/field-draft/cc0 -Filter *.png -File -ErrorAction Stop)) { throw '缺少 cc0 图片' }
Get-Item web/play/island.html,web/play/online.js,web/play/gold.js,web/play/training.js -ErrorAction Stop
```

**行军 C 阶段（5/5 已通过）。** v13 预检历史行军表和行军事件，支持已完成 ALTER 后重入。M08～M10 已在独立 DB_ONLY 实例验收到达、战报、返程与跨进程恢复。接单开关默认关闭；M11 已在专用 Redis 验证双城失效、格式 3 与重启恢复，真实 Pulsar 专项通过，不得据此启用行军、GUARDED 试玩或滚动混用缓存格式。见[数据库 v13](DATABASE_SCHEMA.md#march-proposal)。

**行军 D 阶段已通过。** [D 阶段详细实施计划](plans/2026-12-24-march-d.md)要求新建独立实例并核对归属。下文日常试玩命令会复用存档，不能用于开通行军。[M13](VALIDATION.md#m13) 已支持地图选择目标和集结点坐标出征，[M14](VALIDATION.md#m14) 可在集结点打开“行军与战报”，从攻方战报查看本队归还详情。用支持 Web Locks 和本地存储的 Chrome 从同一回环地址及端口进入。确认前检查留守、耗粮和往返时刻。断线时不要清站点数据，回原账号原城先查原号，查不到再主动按原号重试。[M15 实测](plans/2026-12-27-m15-results.md)已完成。日常首战回归默认跳到事件时点，只有独立长测才为单次测试进程设置 SLG_M15_REALTIME=1。不可在试玩库运行。

**[G02 玩家对战](VALIDATION.md#g02)。** 无新增迁移或开关。更新处理出征的所有 API 或合并服务，原有行军继续履约。建城后 24 小时内不能被攻击，向其他玩家成功发兵会立即解除自己的保护。预览时会提示这一后果。同一攻击方对同一城从上次交战起冷却 2 小时，归队不重置。正式世界按 1× 时间计算，本地 60× 试玩下分别约为现实 24 分钟和 2 分钟。旧存档沿用原建城与战斗记录，更新不会重新开始保护期。历史 M15 时间记录早于 G02，当前首战测试需要等保护期结束，日常使用测试时钟。

**私有分页。** api 和 serve 未配置 SLG_MARCH_CURSOR_KEY 时使用进程随机密钥。多实例或重启后需要继续翻页时，通过保密环境变量向同一组实例注入相同的 32 字节随机密钥（64 个十六进制字符），不要写入仓库或日志。非空格式错误会阻止启动。轮换或实例密钥不同会使旧游标失效，页面从首页重新同步一次。授权始终由数据库复核。

**训练 A～D 阶段验证环境。** v12 增加训练投影、回执及默认关闭的接单开关。当前只在独立测试实例使用该开关。已发布的 v11 规则升级后仍保留原配置，训练测试使用全新规则数据库。训练自然完工、驻军耗粮、缓存与消息故障恢复已通过隔离验证，兵营和集结点页面、在线及离线首局、实际 API 重启后的关停完工与重放已在 D 阶段验收。迁移预检、中断恢复及验证证据见[数据库文档](DATABASE_SCHEMA.md#training-proposal)和[接手文档](handoffs/2026-12-23-training-d.md)。

### 单世界本地调速

适用于只含一个四资源世界的本地开发库。要求 DB_ONLY、`game_world.end_at` 为空，使用本版 `serve`，关闭 Pulsar。启动 Worker 的进程和其余本地入口共同读取同一时钟，独立赛季的截止时间由赛季表管理。[本地时钟脚本](../scripts/local-play-clock.sql)在选定库停写后执行一次。独立赛季通过启动脚本启用。本机 3308 的历史 `my_clan_wars` 已在 2026-12-24 单独启用，使用该存档对应的构建。 [独立赛季启动](#season-play)

进入村庄后在顶部「世界速度」使用减号、下拉框或加号。支持 1、2、5、10、30、60 倍。库存增长和事件按游戏时间推进，页面耗时换算为现实时间，产率以游戏小时计。调速不重写存量订单及事件的逻辑时刻。开发库通过 dev_play_clock 持久化现实时间、游戏时间及倍率，game_world.speed_multiplier 保留 1.00。退出页面或停服期间仍按最后倍率推进，回到 1 倍也不会倒退。避免用不识别该时钟的旧程序、分离角色或带 Broker 的启动器连接此库。

### 训练接单与回退

训练开关为 `game_world.training_enabled`，新世界默认 0。`GameService.SetTrainingIntake(ctx, worldID, enabled)` 是受信任的内部管理服务，目前没有玩家 HTTP 路由、环境变量开关或交付 CLI。不要把方法名当成可运行命令，也不要通过手改规则、兵力或订单来开放。后续若需要实际开放另行安排管理入口和权限，本轮只在独立测试中调用。

开放前核对目标实例与世界、迁移已到 19、规则发布状态、两阵营首兵和 60 个倍率，再由管理服务切换。它独占世界维护锁，下单共享同一锁，以数据库取得锁的先后划分是否接新单。options 直接读权威开关，不依赖城市缓存；即使页面尚未刷新，锁内也会拒绝关闭后的新号。

关闭只禁止新训练，不取消旧单。保持 Worker 或现有扫描能力运行，检查旧单事件、驻军及粮速，对原编号查询并重放应返回原收据。城市缓存仍按已验证的一致性协议运行。确认正常后才可评估重开；不能用旧程序、清空驻军或删除事件做回退。独立进程演练与复验命令见[本轮交接](handoffs/2026-12-23-training-d.md)。

| 现在要做什么 | 从哪里开始 |
|---|---|
| 查看 E1 已测基线及截止后的现场 | [E1 报告](E1_BASELINE.md) · [最新交接](handoffs/2026-12-20-e1.md)；不自动续跑 |
| 继续玩办公室 3308 的 v16 存档 | [办公室历史构建与配置](handoffs/2026-12-30-office.md#office-worktrees) |
| 第一次试玩，希望与已有数据库隔离 | [快捷启动](#快捷启动)，使用便携 MySQL |
| 拉取了新代码，已有存档需要保留 | [升级已有数据库](#升级已有数据库)，先停服备份 |
| 需要自己指定玩家、分开启动 API 和 Worker | [手动启动](#手动启动) |
| 验证同一 API 接收多个玩家、跨进程重试或撤销 | [扩容 D1 隔离测试身份](#扩容-d1-隔离测试身份) |
| 构建同一程序并分别启动迁移、API、Worker | [扩容 D2 打包与验证](#扩容-d2-打包与验证) |
| D6 后续研发准入与生产前待验如何区分 | [四类清单与当前实测](plans/2026-12-20-d6-gates.md) · [最新交接](handoffs/2026-12-20-d6-gates.md) |
| 持久化 Broker 积压与 ACK 恢复边界 | [消息恢复通过与 ACK 强条件失败](D6_BROKER_BACKLOG.md) · [最新交接](handoffs/2026-12-20-d6-broker-backlog.md) |
| D6.5 只读对账、保留回归与归档 | [D6.5 结果与复查命令](D6_CLOSURE.md) · [当时交接](handoffs/2026-12-20-d6-closure.md) |
| D6.4 滚动、回退及本机重启恢复 | [D6.4 结果与新持久化依赖](D6_ROLLING.md) · [当时交接](handoffs/2026-12-20.md) |
| D6.3 故障、消息窗口与时钟保护 | [D6.3 记录与测试构建操作](D6_FAULTS.md) |
| D6.2 混合负载与批量对账 | [D6.2 操作与结果](D6_MIXED_LOAD.md) |
| 双上游与健康摘流 | [D6 入口操作手册](D6_NGINX_ENTRY.md) |
| D6.1 本机准备与复验 | [本机检查脚本](#d61-本机准备与复验) |
| 排查时钟偏差和暂停结算 | [扩容 D5 校验时钟](#扩容-d5-校验时钟) |
| 检查存活、就绪、降级或退出 | [扩容 D4 健康与退出](#扩容-d4-健康与退出) |
| 需要验证多 Worker 延迟投递 | [启用 Pulsar](#启用-pulsar) |
| 需要验证 Redis 连通、降级与恢复 | [可选 Redis 探测](#可选-redis-探测) |
| 多实例只需一位 Worker 扫描到期城市 | [启用与关闭城市扫描协调](#启用与关闭城市扫描协调) |
| 启动失败、看不到原村庄或订单未完工 | [故障排查](#故障排查) |

<a id="g05-play"></a>

## G05 普通攻击与袭掠试玩

### 单人营地 · 60 倍速

从含 G05.4 的工作树执行 `.\scripts\play-mist.ps1 -Camps`，用终端打印的链接和令牌登录，在城镇页「世界速度」选 60×。脚本复用专用 v19 库。切换版本时先停止占用 8081 的旧试玩进程。

1. 建 1 级集结点和兵营，训练至少 3 名岩盾卫。在世界地图选择哥布林营地，分别试「讨伐营地」和「袭掠营地」。也可先侦察，从私人情报点「准备讨伐」或「准备袭掠」。
2. 比较预览中的兵力、负重和时间。两种打法都保留新手保护，共用攻击队名额。
3. 从「行军与战报」点「查看本队去向」，核对携带量、回城实收及溢出。仓容足够时，3 名岩盾卫讨伐哥布林营地实收 72 单位，袭掠实收 36 单位。
4. 对同一营地换打法时，等胜利后的 4 个游戏小时恢复期结束。60× 下约 4 分钟。也可以先打同类的另一处营地。

### 双账户玩家城

1. 使用有两个开发身份的独立 v19 世界，启用训练和行军。首次准备时按[手动启动](#首次准备空库)迁移专用库，用同一个 `-world` 和两个不同的 `-player` 运行两次 `init-mist`。两端使用各自的开发令牌和 `player_id`。两个终端连接该库，在不同回环端口分别启动 `serve` 和 `api`，保留一个后台扫描者。
2. 两个浏览器会话分别登录。让攻方训练士兵，守方留驻军和库存，可建城墙及山洞。选中其他玩家城市，点「选择出征目标」或「袭掠城镇」。用保护期内的目标验证拒绝，用脱保目标正式交战。
3. 守方从来袭栏核对来源和时间，在战报看伤亡及库存扣减。攻方打开自己的战报，通过「查看本队去向」核对携带量和回城实收。
4. 对同一玩家城，普通攻击和袭掠共用交战后 2 个游戏小时冷却。手动环境按正常游戏时间推进。也可直接用[双账户浏览器验收命令](VALIDATION.md#g05)在临时库推进游戏时间，复现双方流程。

<a id="g03-play"></a>

## G03 单人侦察与多队出征

在功能分支根目录运行。使用下方 `-Camps` 专用试玩库，保留 main v16 的办公室存档。已有 v18 试玩库先停服并备份。以下命令会将这个世界设置为默认额度。

```powershell
.\scripts\play-mist.ps1 -Camps -ScoutLimit 3 -AttackLimit 5
```

- 两个参数分别控制每座出发城的侦察队和攻击队上限，可取 1～255。只传一个参数时，另一个保持原值。重启时仅使用 `-Camps` 会沿用上次设置。下调不取消正在行军或返程的队伍。
- 按下方步骤建城、修建集结点和兵营，训练 6 名岩盾卫。分别选中三个营地，点「侦察 → 预览行军 → 确认侦察」。每队派 1 人，在「行军与战报」查看到达和归队时间。保护期内可侦察营地。
- 第一份情报送达后，查看守军、防御和库存，点「准备讨伐」用剩余驻军另行出发。侦察队还在返程也可出兵。若要同时讨伐五处营地，先提升粮食产量并备足兵力，每处各派一支攻击队。
- 侦察玩家城需要双方均已脱保。情报只显示抵达时的驻军和可掠夺资源档位。对方看不到来袭或报告。

<a id="g04-play"></a>

## G04 单人讨伐试玩

在功能分支的工作树中，确认已准备 `.local/field-draft/` 中的地图素材后执行以下命令。

```powershell
.\scripts\play-mist.ps1 -Camps
```

脚本在回环 MySQL `127.0.0.1:13316/slg_mist_camps` 迁移至 v19，初始化或复用 `mist-camps` 世界和开发账号。它只在这个试玩世界启用训练、行军和本地调速，以合并服务运行 API 和 MySQL 扫描。办公室原试玩按 main v16 步骤启动。

1. 打开终端打印的链接，输入该窗口的开发令牌并建城。顶部「世界速度」可选择 60×。关闭页面后游戏时间仍推进。
2. 将主城建筑升到 3 级，建 1 级集结点和 1 级兵营，训练至少 3 名岩盾卫。
3. 打开世界地图，选择一个哥布林营地旗标，点「讨伐营地」。派 3 人、预览并确认。回到资源田或村庄，从战果提醒打开战报，点「查看本队去向」。首次胜利通常带回木 30、黏土 10、铁 8、粮 24，实际入库受仓容约束。
4. 派 1 名岩盾卫到盗匪据点可体验失败。兵力损失，无战利品，补兵后可以再次尝试。胜过的营地按各自交战时间恢复，4 个游戏小时在 60× 下约为现实 4 分钟。
5. 退出时按 Ctrl+C。下次运行同一命令会继续原独立试玩进度，并打印新的开发令牌。

## 快捷启动

**[试玩脚本](../scripts/play-mist.ps1)每次都会编译、迁移数据库、初始化或复用世界及玩家，然后启动合并服务。** 若使用新版本打开旧存档，先走[升级流程](#升级已有数据库)。仅想检查服务是否在运行时，直接访问 [健康检查](http://127.0.0.1:8081/healthCheck)。

准备 Go 1.25 或兼容工具链、PowerShell 和本地 MySQL 8.4。首次构建需要下载缺少的 Go 依赖。默认 HTTP 端口为 8081。

```powershell
Set-Location D:\projects\github\my-clan-wars\backend
go version
Get-NetTCPConnection -State Listen -LocalPort 8081,3308,13316 -ErrorAction SilentlyContinue |
    Select-Object LocalAddress,LocalPort,OwningProcess
```

**以下两种方式选一种。** 两个数据库各自保存世界、玩家、订单与进度，切换端口不会同步存档。

**使用本机开发库**　先确认 MySQL 已监听 `127.0.0.1:3308` 且已创建 `my_clan_wars`。按提示输入本机 root 密码。

```powershell
.\scripts\play-mist.ps1 -Local3308
```

**使用独立试玩库**　脚本首次运行会准备便携 MySQL，监听 `127.0.0.1:13316`，自动创建或复用 `slg_mist_play`。首次下载需要联网。该实例限本机使用。

```powershell
.\scripts\play-mist.ps1
```

1. 保留运行窗口。打开终端打印的完整 `/play/?world=…&faction=…` 地址，输入同一窗口显示的开发令牌。链接打印后若服务尚未就绪，等到出现 `development server started` 再刷新。
2. 首次进入时确认村名。后续使用同一库、`mist-play` 世界和 `mist-player` 账号会回到原首都。刷新页面需重新输入令牌，脚本每次重启都会生成新令牌。
3. 退出时在运行窗口按 **Ctrl+C** 并等待进程结束。关闭浏览器不会停服。下次使用相同命令即可继续。若要关闭便携数据库，先确认没有其他试玩或测试进程在使用它。

```powershell
.\scripts\local-mysql.ps1 -Action Status
.\scripts\local-mysql.ps1 -Action Stop
```

上述停止命令只针对项目的便携实例，保留其数据。直接打开 `island.html` 进入的是离线画稿。在线试玩入口与资源说明见[四资源试玩](MIST_ECONOMY.md)。

## 手动启动

以下为源码开发模式，适合复用已有玩家或分别管理 API 与 Worker。默认配置来自 [env/local/config.yaml](../env/local/config.yaml)，可用 `-config` 指定另一个 YAML 文件。开发模式从磁盘读取 `migrations/`、`docs/design/` 和 `.local/field-draft/`。D2 发布程序使用内嵌迁移，禁用开发初始化和试玩页面。

### 设置当前终端的数据库

在每个要启动进程的终端中设置同一个 `SLG_DSN`。下面的示例使用 3308，通过提示输入密码，不把密码写入命令历史。不要打印连接串或将令牌放入 URL。

```powershell
$password = Read-Host '本机 MySQL root 密码' -AsSecureString
try {
    $env:SLG_DSN = 'root:' + [System.Net.NetworkCredential]::new('', $password).Password + '@tcp(127.0.0.1:3308)/my_clan_wars'
} finally {
    $password.Dispose()
}
```

如果要连接已创建的独立试玩库，改用以下命令。

```powershell
.\scripts\local-mysql.ps1 -Action Start
$env:SLG_DSN = 'root@tcp(127.0.0.1:13316)/slg_mist_play'
```

### 首次准备空库

手动模式要求目标数据库已经存在。仅在首次创建四资源世界时执行以下整段。已知玩家编号且库已升级时直接跳到启动服务。

```powershell
go run . -action migrate
if ($LASTEXITCODE -ne 0) { throw '迁移失败，请先检查数据库' }
$result = go run . -action init-mist -world mist-play -player mist-player
if ($LASTEXITCODE -ne 0) { throw '初始化失败，请检查规则配置与数据库' }
$ids = $result | ConvertFrom-Json
$ids
"http://127.0.0.1:8081/play/?world=$($ids.world_id)&faction=$($ids.faction_id)"
```

保存返回的 `world_id`、`player_id`、`faction_id`。启动服务使用 **player_id**，首次进入页面使用世界与阵营编号，建城后也可通过 `/play/?world=世界编号&city=城市编号` 返回。初始化只准备世界和开发账号，建城发生在加入世界时。

| 操作 | 影响 |
|---|---|
| `migrate` 或 `migrate-mist` | 两者使用同一条迁移链，校验已有版本并补齐缺失版本，不创建游戏世界 |
| `init-mist -world mist-play -player mist-player` | 创建或复用四资源世界。首次发布 `mist-economy-v1` 时校验两份 CSV 并写入 MySQL，已有规则集沿用库中配置 |
| `init` | 准备旧版五资源 `dev-economy-v1`，保留原玩法。调用方式见 [README](../README.md#旧版五资源-api-的开发库用法) |

### 找回已有村庄的编号

如果原来一直用快捷脚本，手动启动时可以在对应的 MySQL 库中只读查询已加入的村庄。以下使用脚本默认的世界名和开发账号，自定义世界请替换这两个值。

```sql
SELECT w.id AS world_id, p.id AS player_id, wp.faction_id, c.id AS city_id
FROM player p
JOIN world_player wp ON wp.player_id = p.id
JOIN game_world w ON w.id = wp.world_id AND w.ruleset_id = wp.ruleset_id
JOIN cfg_ruleset r ON r.id = w.ruleset_id
JOIN city c ON c.world_player_id = wp.id AND c.world_id = w.id
WHERE r.code = 'mist-economy-v1' AND w.name = 'mist-play' AND p.external_uid = 'mist-player';
```

尚未建城时没有这条记录。先确认连接了正确的库，再使用初始化返回的世界和阵营编号加入。

### 启动服务

在提供 HTTP 的终端准备令牌和玩家编号。令牌至少 24 个字符，开发服务只监听回环地址，每个进程绑定一名开发玩家。

```powershell
$playerId = [long](Read-Host '输入上一步的 player_id')
$env:SLG_DEV_TOKEN = [guid]::NewGuid().ToString('N')
Write-Host "本次开发令牌（仅供本机使用） $env:SLG_DEV_TOKEN"
```

**合并运行**　默认 `worker: true`，日常开发只需一个进程。

```powershell
go run . -action serve -player-id $playerId
```

**分开运行**　改用两个终端。终端 A 使用上面准备好的玩家和令牌，终端 B 只需配置相同的数据库。需要 Pulsar 时先在终端 B 设置下一节的环境变量。

```powershell
# 终端 A
go run . -action api -player-id $playerId
```

```powershell
# 终端 B
go run . -action worker
```

`api` 不启动后台扫描。`worker` 不监听 HTTP，也不需要玩家令牌。可在更多终端运行同一版本的 Worker。使用独立 Worker 时，避免同时启动默认的 `serve`，否则会多出一个扫描者。开发模式默认每进程最多 12 条连接。发布配置使用各角色独立上限，见[数据库连接预算](#扩容-d3-数据库连接预算)。

## 扩容 D1 隔离测试身份

默认 `auth_mode: development` 保留上述本机玩法。要复现两名玩家通过两个 API 下单和重试，在项目根目录运行以下命令。测试自动创建和清理独立数据库、测试玩家、临时名单和两个回环 API 进程。无需填写办公室存档的密码或开发令牌。

```powershell
.\scripts\local-mysql.ps1 -Action Start
$env:SLG_TEST_DSN = 'root@tcp(127.0.0.1:13316)/'
go test ./internal/baseline -run '^TestDeploymentIdentity$' -count=1 -v
```

### 手工配置测试 API

仅用于已经准备好目标 Schema 版本和测试玩家的隔离库。两个进程用相同的测试库和名单，分别指定不同端口。将以下内容写入 `.local/d1.yaml`。部署模式只允许明确的回环或私网 IP，本轮仅在回环验证。HTTP 服务本身没有启用 TLS。

```yaml
auth_mode: deployment
addr: 127.0.0.1:18081
worker: false
```

在独立的 PowerShell 7 终端将 `SLG_DSN` 指向该测试库。下面的命令生成一份新名单，令牌只保留在当前终端变量中。每行由摘要、该库中的 `player.id` 和 UTC 过期秒组成。用实际测试玩家编号，勿填 `world_player.id` 或城市编号。

```powershell
Remove-Item Env:SLG_DEV_TOKEN -ErrorAction SilentlyContinue
$testPlayer = [long](Read-Host '测试库 player.id')
$testToken = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
$digest = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::ASCII.GetBytes($testToken))).ToLowerInvariant()
$expires = [DateTimeOffset]::UtcNow.AddHours(1).ToUnixTimeSeconds()
$env:SLG_TEST_IDENTITIES_FILE = Join-Path (Resolve-Path .local) ("d1-" + [guid]::NewGuid() + ".txt")
"$digest $testPlayer $expires" | Set-Content -LiteralPath $env:SLG_TEST_IDENTITIES_FILE -Encoding ascii
go run . -config .local/d1.yaml -action api
```

客户端使用单个 `Authorization: Bearer <令牌>` 请求头。部署 API 不接收查询串、`X-Player-ID`、`X-World-Player-ID` 或 JSON 中的身份字段。只保留六条业务路由和数据库探活 `/healthCheck`。启动时混用开发令牌、固定玩家或缺少有效名单会退出。部署模式禁止 `serve`、`init`、`init-mist`。

### 撤销和恢复

名单最多 64 KiB，每个摘要只能出现一次。增加玩家、换发或撤销时，在同一目录写好完整的新文件，再原子替换原路径。删除对应行即可撤销，清空全部行后所有凭据都失效，重新启动前需至少一条未过期记录。已通过认证的请求仍可能完成。更换测试库时重新生成名单。

| 现象 | 处理 |
|---|---|
| 401 | 核对令牌、失效时间、名单和玩家启用状态。重新认证后确认仍是原玩家再重试 |
| 403 | 核对世界与城市归属 |
| 503 identity_unavailable | 检查名单可读性、格式和数据库。修复后保留原请求号与参数重试。探活成功只表示数据库可连接 |

回到试玩时停止测试 API，另开终端按[快捷启动](#快捷启动)操作。无需迁移或恢复数据。详细边界见 [D1 设计](plans/2026-12-17-d1.md)。

## 扩容 D2 打包与验证

在 Windows amd64、PowerShell 和 Go 环境中执行[打包脚本](../scripts/package.ps1)。版本号由构建者指定，最长 64 位，首位为字母或数字，后续可含点、横线和下划线。每次打包创建独立的 `.local/releases/<随机目录>/`，输出 ZIP 路径和 SHA-256。复制到其他机器时一并传递校验值，秘密通过目标环境提供。

```powershell
$build = .\scripts\package.ps1 -Version '2026.12.23-march-b'
$build | Format-List
$dir = Join-Path (Split-Path -Parent $build.Archive) 'verify'
Expand-Archive -LiteralPath $build.Archive -DestinationPath $dir
& (Join-Path $dir 'slg.exe') -version
```

按 [START.md](../deploy/START.md) 核对清单、备份、准备凭据和 TLS 证书。三份 YAML 中的 role 必须匹配 action，SLG_INSTANCE_ID 由环境注入。每个进程的启动日志会给出版本、实例、角色和实际资源预算。不要将上一节的开发配置直接传给发布程序。

| 配置 | 运行行为 |
|---|---|
| [migrate.yaml](../deploy/migrate.yaml) | 先执行一次，校验版本 1–26。成功退出后才能启动服务 |
| [api.yaml](../deploy/api.yaml) | 只提供内部 HTTP，默认 127.0.0.1:18081。[Nginx 样例](../deploy/nginx.conf) 在 127.0.0.1:18443 终止 TLS |
| [worker.yaml](../deploy/worker.yaml) | 独立进程处理到期事件，不提供 HTTP。Redis 与扫描协调均关闭，未提供 Broker 时用 MySQL 扫描 |

要验证实际 ZIP，先在当前终端按上文解压。在下方填入本机支持 TLS 的 Nginx 可执行文件路径。测试自动创建一次性证书和独立前缀目录，使用随机回环端口，不改已有 Nginx 配置或系统信任库。

```powershell
.\scripts\local-mysql.ps1 -Action Start
$env:SLG_TEST_DSN = 'root@tcp(127.0.0.1:13316)/'
$env:SLG_TEST_RELEASE_DIR = $dir
$env:SLG_TEST_NGINX = (Get-Command nginx.exe -CommandType Application).Source
go test ./internal/baseline -run '^TestReleaseRoles$' -count=1 -v
```

若本机 Nginx 不在 PATH，直接将 `SLG_TEST_NGINX` 设为其绝对路径。未指定发布目录时跳过 TestReleaseRoles，未指定 Nginx 时只跳过其 https 子测试。修改程序或包内配置后须重新打包，测试只验证传入的目录。完整集成回归也会使用这两个环境变量。

## 扩容 D3 数据库连接预算

发布包的三份 YAML 配置使用相同的 connection_budget，声明实际副本数量及滚动时额外副本。每个角色的 database.max_open 必须匹配预算中的 api_max、worker_max 或 migration_max，不能只改一份配置。

| 配置项 | API | Worker | 迁移 |
|---|---|---|---|
| max_open / max_idle | 6 / 3 | 12 / 6 | 2 / 1 |
| max_lifetime / max_idle_time | 3m / 1m | 3m / 1m | 3m / 1m |
| timeout | 5s | 15s | 60s |

timeout 包含等待连接和执行数据库操作的时间，超时回滚事务。API 对整次请求设期限，Worker 对数据库服务操作设期限。更短的调用方期限优先。API api_concurrency 为 6，超过该值直接返回可重试 503 database_busy。Worker 的投递、消费和扫描并发合计加上旧队列与余量 2，不得超过池上限。

样例稳定运行两个 API、两个 Worker，滚动时各增加一个。连接总额为 `3×6 + 3×12 + 2 + 10 = 66`，包含一次迁移任务及 10 条监控应急预留，限额为 80。启动先验证计算结果，再验证限额不超过 MySQL max_connections。超额时应降低副本、池或并发。配置预算不会自动统计实际启动的进程数量，部署前需按实际拓扑同步三份配置。共享数据库的其他项目必须计入预留。

按[D2 打包步骤](#扩容-d2-打包与验证)改用版本 `2026.12.17-d3` 重新构建并解压，再执行发布包用例。单独复验饱和、取消和恢复可运行以下命令。

```powershell
$env:SLG_TEST_DSN = 'root@tcp(127.0.0.1:13316)/'
go test ./config ./controllers -count=1
go test ./internal/baseline -run '^TestDatabaseSaturation$' -count=1 -v
```

完整设计和逐项验收见 [D3 设计](plans/2026-12-17-d3.md)。数据库等待或连接超时不能修改原请求编号。恢复后重新认证并用原参数重试。

## 扩容 D4 健康与退出

12 月 18 日续作使用发布包 2026.12.18-d4。API 的诊断接口与内部 API 共用端口。Worker 样例通过 health_addr 单独监听 127.0.0.1:18082，提供诊断和控制。它不提供游戏接口，同机增加 Worker 时须改为不同端口。所有这些路径都不经 Nginx 对外代理。

| 路径 | 含义 |
|---|---|
| GET /livez | 进程能响应即为 200，不访问数据库 |
| GET /readyz | 未退出、数据库可用、服务器两种只读标记均关闭、版本记录数量和最大版本均为 17，时钟检查通过。否则 503 |
| GET /status | 返回 ready、degraded、unready 或 draining。启用 Broker 且会话未建立或 TCP 不可达，但扫描可用时为 degraded，仍返回 200 |
| GET /healthCheck | API 保留旧数据库连接探活。此项无法替代 /readyz，Worker 监控端不提供旧探活 |
| POST /internal/drain | 仅回环且正确提供 SLG_CONTROL_TOKEN 才触发与系统停止信号相同的流程，成功为 202，其余为 404 |

就绪检查设置 500 毫秒期限。API 新业务在并发准入后复查就绪。诊断路径使用独立准入，不占用业务槽位。Worker 在开始事件事务和领取投递任务前复查数据库，不会因超时累计业务终止失败。Broker 状态综合会话建立状态和 TCP 可达性，无法证明任意特定消息已经持久化。

配置 shutdown_timeout 默认为 10 秒。API 收到停止指令后标记 draining 并关闭监听入口，等待已进入的请求。新连接可能直接失败，在入口尚存时也会被拒绝。超时关闭剩余连接。Worker 停止接收和领取，当前扫描事务、已领取投递及收到的消息使用独立上下文限时排空，提交后确认。消息订阅在排空后才关闭。

在启动前注入至少 24 字节的随机控制令牌，再在回环终端执行[包内退出步骤](../deploy/START.md)。令牌不写入 YAML。信号与控制入口均可用于优雅退出。进程管理器应在 10 秒外预留清理时间，Worker 的监控关闭另预留 1 秒。Broker 建连阶段受客户端已有的 3 秒连接、6 秒操作期限限制。强杀后，事务由 MySQL 回滚或保留已提交结果，未确认消息由 Broker 重投，投递租约及扫描负责接管。

按 D2 步骤构建并解压当前版本包，设置 SLG_TEST_RELEASE_DIR、SLG_TEST_NGINX、SLG_TEST_DSN 和本机 Broker 后可运行以下测试。所有写入都在随机测试库，不修改服务器全局只读设置。

```powershell
go test ./internal/health ./config -count=1
go test ./worker -run '^TestDispatch' -count=1
go test ./internal/baseline -run '^Test(HealthDatabase|APIGracefulDrain|WorkerGracefulDrain|WorkerDrainTimeout|BrokerGracefulDrain|BrokerCrash|WorkerHealthControl)$' -count=1 -v
```

只读检查通过探测器测试注入失败，真实 MySQL 验证版本不兼容和恢复。未验证运行中任意授权变更或实际负载均衡摘流传播。详细验收见 [D4 计划](plans/2026-12-17-d4.md)。

## 扩容 D5 校验时钟

API、Worker 和合并服务默认启用。无需迁移。先确保系统与 MySQL、Pulsar 所在主机正常授时。启用 Pulsar 时，Worker 直连同主机 HTTP 8080 的 `/admin/v2/brokers/health`。端口或协议不同时在启动前设置 `SLG_BROKER_CLOCK_URL` 为对应的完整直连 URL。不要使用网关、缓存、带凭据的地址或重定向。管理端不必向公网开放。

检查内部 /status 的 node_vs_db 和启用消息时的 broker_vs_db。offset_ms 为相对 MySQL 的有符号偏差，正数表示快，uncertainty_ms 为误差预算。以未取整值判断，绝对偏差加预算超过 2 秒时为 skew。节点采样往返超过 500 ms、检测到回拨或数据库探测失败时拒绝准入。数据库使用下次合格探测恢复。Broker 每 5 秒取样，缺失 Date 或 15 秒无新样本时显示 unknown，未确认超限时降级并保留扫描。broker_clock_blocked 为真时必须等到合格样本才能恢复该进程。

遇到 503 先摘流并核对时钟、数据库延迟和管理端 Date。恢复后确认 ready、队头进度和库存。命令遇到 clock_unavailable 或 clock_regression 时保留原请求号，等待校时或水位追平后再试。切勿回写 settled_at。需要回退时先排空，校时后换回已验证可处理当前库结构和事件的版本。详见[设计及验证范围](plans/2026-12-19-d5.md)。

## D6.1 本机准备与复验

已部署入口使用独立 Nginx 前缀和回环 18443。查看状态、人工摘流与复验命令见 [D6 入口手册](D6_NGINX_ENTRY.md)。

已部署环境的接手顺序和运行边界见 [12 月 19 日 Hyper-V 交接](handoffs/2026-12-19.md)。

宿主机加虚拟节点的实际准备、Hyper-V 创建脚本及重启后操作见 [Hyper-V 搭建记录](D6_HYPERV_SETUP.md)。

第二台主机的软件清单、发布包检查、私网配置、启动及排空步骤见 [D6 第二台主机操作手册](D6_SECOND_HOST_SETUP.md)。

在 backend 目录操作。需要 Windows amd64、Go、PowerShell、带 TLS 的 Nginx 和项目本地 MySQL。先设置 SLG_TEST_NGINX 指向本机 nginx.exe，确保 Worker 监控端口 18082 空闲。不要与另一轮发布角色测试同时使用该端口。

```powershell
$pkg = .\scripts\package.ps1 -Version 2026.12.19-d6-local
.\scripts\local-pulsar.ps1 -Action Start
.\scripts\d6-local.ps1 -Archive $pkg.Archive -SHA256 $pkg.SHA256 -Nginx $env:SLG_TEST_NGINX -WithLocalBroker
```

[脚本](../scripts/d6-local.ps1)只接收受信任的本机发布包。校验 ZIP 与包内摘要、版本后解压至新的 .local/d6 轮次目录，保留 release 和不含连接串的 result.json。若跨机搬运，先从独立可信渠道取得原始摘要。脚本固定调用 local-mysql.ps1，所有测试仅在回环 13316 由 internal/testdb 随机建库。不会接收存档库名、目标目录或远程地址。32 城样本只在测试期间存在。

省略 -WithLocalBroker 可只执行数据库、身份、对账及 HTTPS 检查。启用时额外要求项目回环 Broker 6650 和管理端 8080，使用随机独立主题。确认结果中 cleaned 为 true，全部必需测试通过。该字段只复核 D6 随机账号和对应库，其他用例由各自清理流程负责。脚本结束后 MySQL 保持可用，便于继续集成回归。若本轮自行启动了依赖，最后分别执行 `scripts/local-pulsar.ps1 -Action Stop` 与 `scripts/local-mysql.ps1 -Action Stop`。不要停止其他会话预先启动的服务。

完整回归仍按原流程配置 SLG_TEST_RELEASE_DIR、Nginx、Pulsar、Redis、浏览器并运行 `scripts/test.ps1 -Integration`。本机结果与[双机验收](plans/2026-12-19-d6.md)分开记录。

## 可选 Redis 探测

默认无需 Redis。启用时在本地 YAML 副本保留原有配置，再追加以下内容。地址和可选凭据通过进程环境传入。仅合并服务中启用的 Worker 或独立 Worker 建立连接。

```yaml
redis:
  enabled: true
  scan_enabled: false
  environment: local
  pool_size: 2
  acquire_timeout: 200ms
  dial_timeout: 100ms
  io_timeout: 100ms
```

在已设置本机 `SLG_DSN` 的终端运行，配置副本路径以实际值为准。

```powershell
$env:SLG_REDIS_ADDR = '127.0.0.1:6379'
go run . -config .local/redis-worker.yaml -action worker
```

可选 `SLG_REDIS_PASSWORD` 和 ACL 用户名 `SLG_REDIS_USERNAME` 只通过环境变量传入。两个开关默认关闭。上例仅探测连通性，各 Worker 仍独立扫描。移除整个 Redis 段并重启 Worker 可关闭全部 Redis 请求。

上例池大小和超时均为默认值，省略或填 0 使用默认。每个 Worker 进程最多 2 条连接，1、2、4 个进程的总预算分别为 2、4、8，另计其他工具。池大小可设 1–16。获取连接共用 200 ms，包含排队、拨号和认证，拨号最多 100 ms。读写各 100 ms，单次探测总预算 400 ms，失败不在本轮重试。各超时可设 1 ms 至 1 s，拨号不能超过获取预算。

扫描键前缀为 `my-clan-wars:<环境>:<数据库标识>:scan:v1:`。标识取 MySQL 网络类型、地址和库名的 SHA-256 前 16 字节，同库实例需使用一致的地址写法。凭据不参与计算。当前 PING 不读写业务键。

启动后立即探测一次，随后每 5 秒一次。首次、状态变化及每 12 次探测输出 `redis health`。查看 `degraded`、`result`、单次耗时、累计超时、连接池等待与争用、降级和恢复次数。若出现 `server_rejection`，先核对认证及 PING 权限。连接错误检查地址和监听端口。超时时检查服务响应及连接池使用。恢复后下一次成功探测自动清除降级，无需重启。故障检测周期与单次调用预算分别计算，城市扫描不等待探测结果。

### R2 租约验证

租约组件按本机[单页实测](VALIDATION.md)暂用下列参数。它们是代码内的测试基线，尚无 YAML 开关用于更改租期。

| 项目 | 当前值 |
|---|---|
| 所有者键 | 前缀加 `{mist}:owner`，租期 2 秒 |
| 续租 | 每秒一次，最多两次。本地从首次申请起最多派发 4 秒 |
| 游标和完成标记 | 前缀加 `{mist}:progress`，写入后保留 300 秒，缺失时允许重扫 |

运行专项测试无需改动服务 YAML。使用回环 Redis 和独立测试库。重启用例只操作自己启动的临时子进程，使用随机端口和独立数据目录。未指定本机 Redis 可执行文件时会明确跳过该用例。只运行项目专用测试环境，不清库。

```powershell
.\scripts\local-mysql.ps1 -Action Start
$env:SLG_TEST_DSN = 'root@tcp(127.0.0.1:13316)/'
$env:SLG_TEST_REDIS_ADDR = '127.0.0.1:6379'
$env:SLG_TEST_REDIS_SERVER = 'D:\tools\phpts2\apps\redis\phpts-redis-server.exe'
go test ./worker ./internal/baseline -run '^TestLease' -count=1 -v
```

### 启用与关闭城市扫描协调

1. 在所有参与同一测试库的 Worker 配置副本上同时设 `redis.enabled: true` 和 `redis.scan_enabled: true`。沿用上例嵌套 YAML。单独开启扫描会在配置校验阶段失败。需填写含库名的 `SLG_DSN`，统一 Redis 地址、环境名、MySQL 地址写法和 Pulsar 模式。不同测试批次使用不同环境名。
2. 先确认 Redis 账号可在指定前缀执行带过期的 SET 和 Lua 脚本，允许脚本使用 TIME、GET、HMGET、HSET、EXPIRE、PEXPIRE、DEL。PING 成功只代表探测正常。重启测试 Worker，检查是否出现 `scan coordination unavailable`。该警告表示协调请求失败，未派发页面时会错峰转入本地扫描。恢复后检查 `scan coordination recovered`。
3. 初始扫描立即竞争。无 Pulsar 时每秒一页，配置 Pulsar 后每 30 秒一页，默认每页最多 64 城、2 个并发城市、每城最多 64 个事件。旧世界队列仍由各实例每秒独立扫描。Redis 故障时额外错峰不足 250 ms，扫描保持原页大小与并发上限。故障中允许重扫。
4. 若发现持续积压、漏单或对账异常，在所有实例将 `scan_enabled` 改回 `false`，重启 Worker。若也要关闭探测，再关闭 `enabled`。各实例从本地空游标开始，无需清理共享进度、重写事件或回滚迁移。检查待办能继续完工且余额、等级、订单、事件一致。混合开关期间可能有额外扫描。

见[故障演练和对照数据](VALIDATION.md)。此功能只协调四资源城市的到期扫描，不影响旧队列、命令前补算和 Pulsar 收发。

## 启用 Pulsar

不设置 `SLG_PULSAR_URL` 时，Worker 直接分页扫描 MySQL。启用 Redis 探测不改变扫描间隔。

### 启动本机 Broker

仓库已提供 [Windows 启动脚本](../scripts/local-pulsar.ps1)，使用本机 `.local/apache-pulsar-4.0.14/` 和 `.local/jdk-21.0.13.1+2-jre/`。这些安装文件不在 Git 中，脚本会检查是否存在，不自动下载安装。当前机器系统默认 Java 为 8，脚本直接调用项目目录中的 Java 21。若启动时报文件缺失，先准备对应版本到上述路径。

在仓库根目录运行以下命令。Start 在后台启动并等待 HTTP 健康检查通过，重复执行时复用本脚本已启动的进程。

```powershell
.\scripts\local-pulsar.ps1 -Action Start
.\scripts\local-pulsar.ps1 -Action Status
Invoke-RestMethod -Uri 'http://127.0.0.1:8080/admin/v2/brokers/health' -TimeoutSec 5
```

就绪时显示 `Pulsar ready at pulsar://127.0.0.1:6650`。Broker 和管理接口分别监听 `127.0.0.1:6650`、`127.0.0.1:8080`，BookKeeper 使用额外的本机随机端口。脚本确认端口归属并调用 Broker 健康接口，不只判断端口是否打开。若 6650 或 8080 被其他进程占用，先检查端口和进程。

该启动方式用于本机开发和故障演练，采用内存元数据，每次新建进程使用独立的数据子目录。**重启不保留 Topic、订阅和待投递消息的可靠恢复能力**。游戏订单保存在 MySQL，重新启动 Worker 后由扫描补偿结算。需要验证 Broker 消息持久化或部署时，应另行配置持久化元数据环境。

出现启动错误时检查以下本地日志。首次启动可能需要数十秒，启动器最多等待 45 秒。超时后先执行 Status，避免反复新建进程。

```powershell
Get-Content .\.local\mist-pulsar.stdout.log -Tail 30
Get-Content .\.local\mist-pulsar.stderr.log -Tail 30
```

### 启动 Worker 连接 Broker

Broker 就绪后，在**每个运行 Worker 的终端**先设置以下变量，再按前文设置 `SLG_DSN` 并启动 Worker。

```powershell
$env:SLG_PULSAR_URL = 'pulsar://127.0.0.1:6650'
$env:SLG_PULSAR_TOPIC = 'persistent://public/default/mist-city-event-v1'
$env:SLG_PULSAR_SUBSCRIPTION = 'mist-city-worker-v1'
go run . -action worker
```

同一数据库的实例共用 Topic 和订阅。不同数据库要使用不同 Topic，并隔离订阅和凭据。若此前已启用 Pulsar，沿用原配置。需要认证时通过环境注入 `SLG_PULSAR_TOKEN`。日志出现 `city delivery connected` 表示订阅与生产者已建立。

| 模式 | 四资源城市补偿 | 旧世界队列 |
|---|---|---|
| 纯 MySQL | 启动时扫描，随后每秒一页 | 启动时扫描，随后每秒一页 |
| Pulsar | 延迟消息触发，启动时和每 30 秒另扫一页 | 启动时扫描，随后每秒一页 |

每页默认最多 64 个队列。积压多页时，30 秒不能视为全部补算完毕的期限。并发预算及调节方法见 [Worker 参数](CITY_DELIVERY.md#worker-参数与隔离)。

### 停止本机 Broker

先在 Worker 窗口按 Ctrl+C，等待处理器退出，再停止本地 Broker。

```powershell
.\scripts\local-pulsar.ps1 -Action Stop
.\scripts\local-pulsar.ps1 -Action Status
```

脚本依据记录的 PID、Java 路径和本次进程标记核对身份，只停止自己启动的实例。此处适用于临时 Broker 的进程停止，数据目录保留，重启采用新的内存元数据。

若要主动切回纯 MySQL，先停 Worker，在各启动终端清除以下变量并重启。已有订单保留在 MySQL。

```powershell
Remove-Item Env:SLG_PULSAR_URL,Env:SLG_PULSAR_TOPIC,Env:SLG_PULSAR_SUBSCRIPTION,Env:SLG_PULSAR_TOKEN -ErrorAction SilentlyContinue
```

## 升级已有数据库

**升级顺序为停写、备份、迁移、核对、恢复服务。** 首次建城事务已接入金币策略和钱包。已有库即使显示版本 19，也应使用目标代码的迁移命令核对历史文件校验值。不要用初始化命令替代升级。

第 5 版更新 24 张表的字段注释，第 6 版新增空的世界金币策略表，第 7 版新增钱包、流水和补发进度。第 8 版调整订单表的完工凭证和时间约束。包含 CHECK 或生成列的表可能发生重建和短时元数据锁等待，仍按停写备份流程操作。字段含义见[数据库表与字段说明](DATABASE_SCHEMA.md)。

MySQL 对在线 DDL 的支持取决于操作和表定义，参考 [MySQL 8.4 在线 DDL 说明](https://dev.mysql.com/doc/refman/8.4/en/innodb-online-ddl-operations.html)。

### 1. 停写并记录原状态

- 暂停新建造，记录当前代码提交、数据库地址与库名、世界及玩家编号、在建订单编号和原定完工时间。保留旧程序、配置和对应迁移文件。
- 先停止独立 API，再停止全部 Worker。合并模式停止所有 `serve` 实例。等待进程退出，保持 MySQL 运行。不要让新旧写入程序混跑。
- 在目标 MySQL 会话执行下面的只读检查。先确认库名，只有存在版本表时才执行第二段。

```sql
SELECT DATABASE() AS db_name, @@port AS mysql_port, VERSION() AS mysql_version;
SHOW TABLES LIKE 'schema_migration';
```

```sql
SELECT version, sha256, applied_at FROM schema_migration ORDER BY version;
SELECT status, COUNT(*) AS orders FROM game_order GROUP BY status;
SELECT status, COUNT(*) AS events FROM world_event GROUP BY status;
```

若库中已有业务表但缺少迁移记录，或记录版本高于当前代码支持的版本，先查明数据库来源。不要给未知结构手工补版本号。

### 2. 备份并确认可恢复

以下命令备份 **3308 的 my_clan_wars**。示例使用项目便携工具目录中的 MySQL 8.4 客户端。若本机没有该目录，将 `$dump` 改为已安装的 `mysqldump.exe` 完整路径。备份 13316 时将端口和库名同时换为实际值，便携实例默认无需 `--password`。

```powershell
$dump = '.\.local\mysql\mysql-8.4.7-winx64\bin\mysqldump.exe'
if (-not (Test-Path -LiteralPath $dump)) { throw '请指定 mysqldump.exe 的实际路径' }
$backupDir = New-Item -ItemType Directory -Force -Path .\.local\backups
$backup = Join-Path $backupDir.FullName ("my_clan_wars-{0}.sql" -f (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
& $dump --no-defaults --protocol=TCP --host=127.0.0.1 --port=3308 --user=root --password --single-transaction --no-tablespaces --set-gtid-purged=OFF "--result-file=$backup" my_clan_wars
if ($LASTEXITCODE -ne 0 -or (Get-Item -LiteralPath $backup).Length -eq 0) { throw '备份失败，停止升级' }
Get-FileHash -LiteralPath $backup -Algorithm SHA256
```

将备份和校验值另存到安全位置。用 MySQL 客户端将备份导入**独立空库**，对比版本记录、世界、城市、订单及事件数量，确认原存档能恢复。文件非空和哈希值只能帮助核对文件完整性。

### 3. 用目标代码执行迁移

切换到要运行的代码版本。在仓库根目录按[数据库设置](#设置当前终端的数据库)指向刚备份的库。选择一个终端执行一次，所有实例使用同一套代码。

```powershell
git rev-parse --short HEAD
go run . -action migrate
if ($LASTEXITCODE -ne 0) { throw '迁移未成功，保持停服并核查错误' }
```

[迁移程序](../settings/db.go)逐版获取数据库迁移锁，对已执行文件比对 SHA-256，校验一致时跳过，缺少的版本顺序执行。**MySQL DDL 可能只执行了部分语句。** 出错时先保留报错中的版本与语句序号，按下方故障表处理。

| 版本 | 对已有数据的影响 |
|---|---|
| [1](../migrations/000001_init.up.sql) | 建立初始表结构。首次迁移要求业务库为空 |
| [2](../migrations/000002_mist_economy.up.sql) | 增加四资源库存、建筑实例等结构，保留旧版五资源建筑 |
| [3](../migrations/000003_service_relations.up.sql) | 移除数据库外键，由服务层检查业务关系，保留索引、唯一键和检查约束 |
| [4](../migrations/000004_city_delivery.up.sql) | 为四资源建筑事件回填订单所属城市，待处理事件进入可投递状态。旧规则事件仍走编号为 0 的世界队列 |
| [5](../migrations/000005_schema_comments.up.sql) | 补齐或纠正 188 个字段注释及 2 个表注释，全部 233 个字段都有说明。字段类型、默认值、生成列、排序规则、索引、约束及业务数据保持原样 |
| [6](../migrations/000006_world_gold_policy.up.sql) | 新增 `world_gold_policy`，保留现有世界、规则与订单。默认无策略记录，发放和消费均关闭。升级及启动均不会发放金币或加速建筑 |
| [7](../migrations/000007_gold_wallet.up.sql) | 新增 `gold_wallet`、`gold_ledger`、`gold_backfill` 三张空表。旧世界和原订单保持不变。升级前若已通过内部测试写入版本 6 策略，先核查各世界最新配置，新建城会遵循该配置 |
| [8](../migrations/000008_gold_completion.up.sql) | `game_order` 增加可空唯一列 `gold_ledger_id` 并更新完工约束，已有订单、原定时间及开工回执保持原值。升级不会扣金币或改变工期。新旧实例不可同时处理订单 |
| [9](../migrations/000009_city_state.up.sql) | 扩展 city_mist_stock，预留派生列。全程停写，禁止启动业务进程 |
| [10](../migrations/000010_city_state_ready.up.sql) | 迁移程序分批按业务明细回填并验证，再收紧约束。完整备份后先在隔离副本验证，禁止只执行 SQL 文件跳过 Go 回填 |
| [11](../migrations/000011_city_cache.up.sql) | 新增世界缓存模式和绑定字段。所有世界默认 DB_ONLY，仅在[方案 C 的独立测试环境](plans/2026-12-21-redis-city-consistency-c.md#checks)验证按需重建 |
| [12](../migrations/000012_mist_training.up.sql) | 增加训练、驻军投影和训练接单开关。首次执行前要求 city_troop、训练订单（queue_type=2）和训练事件（event_type=2）为空 |
| [13](../migrations/000013_mist_march.up.sql) | 扩展行军、双城事件及在途投影，保留已有训练和驻军。首次执行前要求 army_march、march_troop、battle_report 为空，且无 subject_type=2 或 event_type 为 3、4 的事件 |
| [14](../migrations/000014_actor_material_revision.up.sql) | 新增建筑与目录代次，回填既有建筑并安装变更触发器 |
| [15](../migrations/000015_actor_asset_revision.up.sql) | 新增驻军、订单、行军与兵种配置代次，回填城市并安装变更触发器 |
| [16](../migrations/000016_actor_fence.up.sql) | 为现有城市建立归属行，新城随建城事务初始化。迁移不自动启用围栏 |
| [17](../migrations/000017_battle_notification.up.sql) | 新增战果提醒表，保存攻守双方各自的未读状态。无历史补发 |

**版本 17。** 排空并停止旧服务，备份后运行本分支的迁移命令，核对版本 1～17，再启动同版 API 和 Worker。若仍需用 main 的 v16 程序试玩，给本分支单独准备存档副本。W09 的同库切换记录只覆盖 v16。升级后仅新战斗产生提醒，历史战报继续可查。

**版本 14～16。** 迁移前停掉 API、Worker 和维护写入，排空并备份。迁移账号需能创建触发器。中断时保留现场，核对版本、表和触发器后在副本验证恢复。只在全部版本校验通过后启动同版进程。运行时禁止直接改代次、归属或用 DDL 绕过触发器。见[三张表的字段和职责](DATABASE_SCHEMA.md#actor-schema)。

**版本 18。** 使用功能分支的独立存档。排空并停止旧服务，备份后迁移至 1～18，再启动同版 API 和 Worker。各 ALTER 为独立 DDL。如果迁移中断，保留错误和表定义，先在备份副本复核。

**版本 19。** [侦察及多队迁移](DATABASE_SCHEMA.md#scouting)替换单队唯一约束。停写、备份并排空旧进程后再迁移，核对版本 1～19 和两个世界额度，启动同版 API、Worker。已有队伍无需清空。若 DDL 中途失败，核对各表结构和迁移记录后从备份恢复验证，避免直接重复执行已完成的 ALTER。

**版本 23。** 停止同库 API 和 Worker 并备份，迁移后使用同版进程。若中断，核对库存的三个治理字段、金币流水约束 `ck_gold_ledger_source` 和迁移登记。先在备份副本验证恢复。迁移可重入实测见 [G09 验收](VALIDATION.md#g09)。

**版本 24。** 在备份后停旧 API 与 Worker，核对联盟邀请字段、援军表及唯一索引、战报关联字段、事件约束和迁移登记，启动同版本进程前确认版本 1–24 齐全。具体差异见[数据库说明](DATABASE_SCHEMA.md#v24-联盟与援军)。

**版本 25。** 在独立测试库验证 v24 升级。确认迁移登记齐全、拓荒表和未结清队伍唯一索引存在、事件约束接收类型 7 和 8，原有城市和援军事件仍可读取。启动同版 API 与 Worker。[数据库说明](DATABASE_SCHEMA.md#v25-拓荒与分城)

**版本 26。** 先在独立 v25 副本验证。核对 `city.occupation_report_id`、行军改道与撤回字段、训练取消约束和迁移登记，检查旧战报和在途事件。迁移会刷新指向已结束拓荒事件的首都队头。切换步骤和复跑命令见 [G12 接手](handoffs/2026-12-31-g12.md)。

**版本 12～13 中断**　预检发现历史数据时保持停写，核对实例和记录来源，禁止删行绕过检查。若中断发生在 ALTER 完成后，保留错误与表定义，在升级副本用同版迁移命令复验。程序核对已完成步骤，结构不匹配时停止。禁止手工登记版本。迁移不会重发已有规则，旧规则库即使升至 v18 也可能缺少训练或战斗配置。需要演练时使用独立新库。

**版本 9～10 中断**　保持停写。若仅 v9 登记且最终 ALTER 未执行，先核对字段、订单、事件、流水和异常行，解决根因后重跑同版迁移。已回填行会重新核对。若结构已变化但对应版本未登记，保留现场，在独立库从升级前备份重新验证，禁止跳过或手改版本号。

### 4. 核对迁移结果并恢复服务

仍保持停服。重新执行第 1 步查询，确认版本记录连续到目标版本。v29 开发版应为 1 至 29。核对旧订单与事件，确认已完成拓荒不会阻塞首都的下一个指令。再执行以下只读检查。两项异常计数都应为 0。

```sql
SELECT COUNT(*) AS invalid_mist_build_events
FROM world_event e
JOIN game_world w ON w.id = e.world_id
JOIN cfg_ruleset r ON r.id = w.ruleset_id
LEFT JOIN game_order o ON o.id = e.subject_id AND o.world_id = e.world_id
WHERE r.code = 'mist-economy-v1' AND e.event_type = 1 AND e.subject_type = 1
  AND (o.id IS NULL OR e.city_id = 0 OR e.city_id <> o.city_id OR e.due_at <> o.finish_at);

SELECT COUNT(*) AS misplaced_legacy_events
FROM world_event e
JOIN game_world w ON w.id = e.world_id
JOIN cfg_ruleset r ON r.id = w.ruleset_id
WHERE r.code = 'dev-economy-v1' AND e.city_id <> 0;
```

再核对目标世界。新世界预期为 DB_ONLY、0、0。已有世界需与升级前配置比较，训练可保留原开关。发现行军已开启或已有在途事件时暂停启动并核对来源，勿手改开关、事件或兵力。

**[M16 隔离演练](plans/2026-12-27-m16-results.md)。** march_enabled 只控制新出征。停止接单后保持同版 API、Worker 与依赖运行。恢复时核对当前库、世界、两城队头和重试原因，原号同参核对回执，按到达与归还事件逐队对账。不得用世界维护、清表或降级替代停单。下列查询返回的是历史事件总量，不能据此判断仍在途。

```sql
SELECT id, name, cache_mode, training_enabled, march_enabled FROM game_world ORDER BY id;
SELECT COUNT(*) AS march_events FROM world_event WHERE subject_type=2 OR event_type IN (3,4);
```

分开运行时先启动一台新 Worker，确认积压开始消化，再启动 API 和其余 Worker。合并模式直接用原玩家编号启动 `serve`。已有世界无需再次执行 `init` 或 `init-mist`。

## 启动后验收

另开 PowerShell 窗口，使用实际 HTTP 地址。

```powershell
Invoke-RestMethod -Uri 'http://127.0.0.1:8081/healthCheck'
Invoke-RestMethod -Uri 'http://127.0.0.1:8081/readyz'
```

- [ ] `/readyz` 返回 200。若为 503，核对版本、只读标志、时钟和退出状态。
- [ ] `/healthCheck` 返回 200，`data` 为 `ok`。这个接口只检查 API 能否连通 MySQL，不能证明 Worker 或 Pulsar 正常。
- [ ] 从原世界及村庄链接进入，核对玩家、资源、建筑和在建订单。没有新建村庄或重复发放开局资源。
- [ ] 核对一笔已有到期订单。若没有待办订单，可在独立试玩库升一次 2 号农场。关闭页面，等到原定完工时间后再打开，确认扣费一次、升级一次，产率已更新。
- [ ] `game_order.completed_at` 等于 `finish_at`，事件的 `processed_at` 可以晚于 `due_at`。停机期间到期的订单仍按原定秒切换产率。
- [ ] 若启用 Pulsar，检查 Worker 连接日志和事件投递状态。单凭订单完成无法区分延迟消息与扫描补偿，验证路径见[集成测试记录](VALIDATION.md)。

## 试玩金币发放与对账

先按[手动启动](#手动启动)选定数据库，确认所有负责建城的实例已升级。仅在指定四资源世界开启。管理命令直连 MySQL，不经玩家接口。启动、迁移、重复加入都不会自动补发。首轮新老领主共用批次 `mist-welcome-v1`，每人 4 枚，发放阶段消费关闭。消费按世界另行开启。立即完工报价 `mist-finish-v1` 固定 2 枚，G09 提前切换方针固定 1 枚。

**1. 预览**　在仓库根目录执行，核对世界编号、当前版本、活跃首都人数、已发人数、待发枚数。没有配置记录时版本为 0。

```powershell
$worldId = [long](Read-Host '输入目标四资源世界 world_id')
go run . -action gold-preview -world-id $worldId
```

**2. 启用新建赠送**　下列命令会修改目标世界的策略。输入刚核对的 `revision`。已经开启时直接进入补发。变更前后各输出一行 JSON，使用最后一行的版本。

```powershell
$revision = [long](Read-Host '输入预览结果的 revision')
go run . -action gold-enable-grants -world-id $worldId -gold-revision $revision
```

**3. 补发历史首都并对账**　输入当前已开启发放的版本。每页默认 50 人，可选 1–200。输出依次为预览、各已提交页和结束统计。页内 `granted` 是本页新增人数，首尾统计的同名字段是当前符合条件者中已发人数。

```powershell
$revision = [long](Read-Host '输入已启用发放的 revision')
go run . -action gold-backfill -world-id $worldId -gold-revision $revision -page-size 50
if ($LASTEXITCODE -ne 0) { throw '补发中止，请重新预览并核对进度' }
go run . -action gold-audit -world-id $worldId
```

补发按成员编号升序扫描，进度和钱包同事务提交。中断后重新预览，确认版本再执行同一补发命令。版本变化会停止旧任务。末页将游标归零，下次可覆盖恢复有效的低编号成员。已领过的成员不会再次获赠。若遇到重复部署，先用预览和对账确认结果。

对账读取同一快照。发放开启时应满足 `pending_coins=0`、`mismatched_members=0`、`mismatched_orders=0`、`balance=credits-debits`，每个批次的 `coins` 应为 `members` 的 4 倍。停发后 `pending_coins` 仅表示若开启将补发的金额。发现账差或发放开启时仍有待发，命令返回非零退出码。发现账差时暂停发放，按 `first_mismatched_member` 核查流水，保留原记录。

**4. 按需停发**　仅在需要停止新建赠送与补发时执行。已经入账的余额和历史凭证继续保留。

```powershell
go run . -action gold-preview -world-id $worldId
$revision = [long](Read-Host '核对世界后输入最新 revision')
go run . -action gold-disable-grants -world-id $worldId -gold-revision $revision
```

**5. 开启一处试玩世界的消费**　核对程序要求的数据库迁移已完成，所有 API、Worker、扫描和对账进程均为识别提前完工的同版程序。使用无 API/Worker 角色限制的独立管理配置，直连已核准的目标主库。执行预览、对账，再输入最新版本。开启命令会检查该世界已启用发放、补发无待发和账目无差异。

```powershell
go run . -action gold-preview -world-id $worldId
go run . -action gold-audit -world-id $worldId
if ($LASTEXITCODE -ne 0) { throw '金币对账未通过' }
$revision = [long](Read-Host '确认世界编号并输入最新 revision')
go run . -action gold-enable-spend -world-id $worldId -gold-revision $revision
```

已有试玩余额、订单和流水会跨策略版本保留。验收时完成一单付费、一单自然及一次同编号重放，检查目标世界的余额、等级、原事件和回执，再对账。玩家报价和核对结果都是只读。数据库提交回包丢失时，通过原订单的 `finish-result` 和 `X-Request-ID` 核对，禁止自动换编号付款。

**6. 暂停消费与恢复**　重新预览，使用 `gold-disable-spend` 和最新 `-gold-revision`。停消费保留发放标志、已入账余额及历史文件，旧成功回执仍可重放。需要同时停发时，另用 `gold-disable-grants` 与最新版本。发放管理命令进入仅发放或全关阶段时会关消费。遇到版本冲突时重新预览，按当前状态决定。关停后定位在途请求，对账、修复后复跑失败场景，沿用原批次和报价值重新开放。禁止自动退款、手改账本或回退建筑等级。数据库中已存在付费完工后，回退应使用能理解两种完工方式的版本。

**玩家余额**　服务启动后，玩家可携带原开发令牌调用 `GET /api/v1/worlds/:world/gold`，返回本人的 `data.balance` 十进制字符串。有效成员尚未发放时返回 `"0"`。示例使用当前终端已配置的开发令牌。

```powershell
Invoke-RestMethod -Uri "http://127.0.0.1:8081/api/v1/worlds/$worldId/gold" -Headers @{Authorization = "Bearer $env:SLG_DEV_TOKEN"}
```

**迁移 7 中断**　停写并核对版本、三张新表及其内容。仅在恢复副本证实残留表是本次未登记的空表时，将其改名隔离再重跑迁移。存在业务数据时先从备份恢复到独立库核对，保留现场，禁止直接清空表或补写版本记录。

**迁移 8 中断**　保持停写，核对版本 8 记录、`game_order.gold_ledger_id`、唯一索引 `uk_order_gold_ledger` 与 `ck_order_completion`。若 ALTER 已生效但版本未登记，保留现场并在独立库恢复升级前备份，验证重跑结果。勿盲目重复 ALTER。运行 `gold-audit` 时还会检查原事件、实际生效时间和提前完工的消费回执。检查失败时先核对原记录，避免人工改写原定工期。

## 故障排查

| 现象 | 处理方式 |
|---|---|
| 8081 被占用 | 查看端口所属 PID，确认是否已有试玩服务。复用原窗口或正常停止旧服务，不要直接结束未知进程 |
| 数据库连接失败或找不到原村庄 | 确认端口、库名和玩家编号。快捷脚本按参数选库，并自行生成令牌，不沿用终端已有的 DSN 和令牌 |
| HTTP 401 或页面要求重新登录 | 输入当前服务的开发令牌。手动启动时核对 `-player-id`，切勿用世界或城市编号代替 |
| `game services require migration 18` | 核对目标库与 `schema_migration` 是否可读，再按升级流程执行迁移 |
| `migration lock unavailable` | 排查并行迁移进程，等待其结束，重新核对版本记录 |
| `checksum mismatch` | 核对原提交下迁移文件及换行符。恢复与数据库记录对应的文件，保留历史校验值 |
| `unversioned/nonempty`、重复列、重复索引或部分 DDL 失败 | 保持停服，比较版本记录、实际表结构、索引与失败语句。先在备份副本确认修复路径，避免直接重跑或删除原表 |
| 到期后仍在施工 | 检查是否只启动了 API、是否关闭了合并模式的 Worker、是否有积压。检查 `retry_after` 和 `last_error`，终止失败按[受控恢复](CITY_DELIVERY.md#终止失败的受控恢复)处理，禁止删除队头 |
| 令牌有效但页面素材缺失 | 从仓库根目录启动，按启动前检查核对 web/play 页面、脚本和本机素材 |

**需要回退时**，停止新版本全部写入，保留故障现场。仓库只提供向上迁移。若结构已经变化，将升级前备份恢复到独立库，使用与备份匹配的旧代码和独立的消息环境核验。若升级后已有新订单，先逐笔核对新增写入再决定切换，直接覆盖会丢失这些订单。
