# 研发待办 · 2027-01-01

[整体开发计划](DEVELOPMENT_PLAN.md) · [G12 最新接手](handoffs/2026-12-31-g12.md) · [12-30 办公室交接](handoffs/2026-12-30-office.md#office-worktrees) · [12-29 收尾](handoffs/2026-12-29-home.md) · [12-28 家中交接](handoffs/2026-12-28-home.md) · [12-28 办公室接手](handoffs/2026-12-28-office.md) · [行军 C 阶段交接](handoffs/2026-12-23-march-combat.md) · [扩容与可靠性任务](SCALABILITY_TASKS.md)

## [战争决策与地图玩法](DEVELOPMENT_PLAN.md#gameplay) · 首批 6/6

- [x] [G01 敌军来袭预警](VALIDATION.md#g01)。单队提示、多队合并、查看来袭与驻军、战后切换战果提醒。
- [x] [G02 新手保护与连续攻击限制](VALIDATION.md#g02)。建城后保护 24 小时，向玩家成功发兵即解除自身保护。同一攻击方自上次交战起 2 小时内不能向同一城再次发兵。
- [x] **[G04 中立营地与野怪](plans/2026-12-28-g04-neutral-camps.md)。** 实施 4/4，四项核心验收通过，见[实测](VALIDATION.md#g04)。
  - [x] G04.1 配置三类营地，在主城附近选取五处固定地块，新增 v18 迁移。
  - [x] G04.2 接入预览、发兵、单城到达、战斗、战利品和归队，按玩家和地块计算恢复时间。
  - [x] G04.3 接入地图标记、出征入口、恢复倒计时、私人战报和攻方提醒。
  - [x] G04.4 验证保护期出征、胜利归队、失败无奖励和 4 小时恢复，记录结果并同步文档。
- [x] **[G03 侦察](plans/2026-12-29-g03-scouting.md)**，实施 4/4，[验收 6/6](VALIDATION.md#g03)。
  - [x] G03.1 新增 v19，独立配置每城侦察和攻击额度，默认 3 和 5。
  - [x] G03.2 侦察营地与玩家城，按逻辑抵达时刻生成私人情报。
  - [x] G03.3 多队耗粮、战斗和按队归还，保留旧存量行军。
  - [x] G03.4 试玩页面、独立 MySQL 和 Chrome 核心验收。
- [ ] 单人 60× 试玩进行中。观察首战等待时间、派队额度、补兵开销和资源实收。双人试玩补充保护、来袭与连续攻击体验。
- [x] **[G05 普通攻击与袭掠](plans/2026-12-29-gameplay-roadmap.md#g05)** · 实施 4/4，[核心验收 4/4](VALIDATION.md#g05)。
  - [x] [G05.1 任务选择与兼容](VALIDATION.md#g05-1)。预览、受理、快照与原号回执支持袭掠。
  - [x] [G05.2 单人营地袭掠](VALIDATION.md#g05-2)。地图及情报发起袭掠，战报展示战损，归队展示实收，和讨伐共用恢复时间。
  - [x] [G05.3 玩家城袭掠](VALIDATION.md#g05-3)。验证双方战报、来袭提醒、保护、共享冷却和资源账。
  - [x] G05.4 完成两类目标的整体验收、试玩说明和进度更新。
- [x] **[G06 多兵种与克制](plans/2026-12-29-g06-troop-types-and-counters.md)** · 实施 4/4，B1～B5 通过。
  - [x] [G06.1](VALIDATION.md#g06-1) 接入两阵营轻骑目录、马厩前置、训练报价与耗粮；v20 独立库验证。轻骑接单暂不开放。
  - [x] [G06.2](VALIDATION.md#g06-2) 多兵种训练、驻军、分队派遣和归队通过独立库验证；正式开放待 G06.3。
  - [x] [G06.3](VALIDATION.md#g06-3) 接入 25% 克制、守军战损分配、战报与旧快照兼容，删除临时轻骑接单限制。
  - [x] [G06.4](VALIDATION.md#g06-4) 复用分步实测，补完真实 v19 → v20 迁移、轻骑分队路线、双账户混合驻军战报和归队恢复。

## 后续玩法 · G07 资源点与采集 · 实施 4/4

- [x] 编写[详细设计、数值推演与实施计划](plans/2026-12-30-g07-resource-points-and-gathering.md)。
- [x] 已按个人点、共用攻击名额、上限 96、恢复 4 游戏小时推进。
- [x] [G07.1 地图与报价](VALIDATION.md#g07-1)
- [x] [G07.2 接单与往返](VALIDATION.md#g07-2)
- [x] [G07.3 私人行军与试玩](VALIDATION.md#g07-3)
- [x] [G07.4 恢复与收尾](VALIDATION.md#g07-4) · [试玩步骤](STARTUP_AND_UPGRADE.md#g07-play)。

## 后续玩法 · G08 雾海探索与世界事件 · 实施 3/3

- [x] D1 地图、私人发现和并发接单。
- [x] D2 停服跨发现时刻、重登与离开。
- [x] D3 回收入库、并发选择和原号重放。[设计与清单](plans/2026-12-30-g08-fog-exploration.md) · [实测](VALIDATION.md#g08)

## [G09 城市治理与君主能力](plans/2026-12-30-g09-city-governance.md) · 核心验收 4/4

G09.1～G09.4 已通过。逐项进度见[设计清单](plans/2026-12-30-g09-city-governance.md#5-核心验收清单)和[独立库实测](VALIDATION.md#g09)。

## 后续玩法 · G10 联盟与援军 · 验收 4/4

- [x] 编写两人联盟、单队派驻、供粮、协防战损和撤回归队的[首版设计与验收清单](plans/2026-12-30-g10-alliance-and-reinforcements.md)。
- [x] 首版设计确认。派出城按出发人数供粮到归队。
- [x] [G10.1 结盟与权限](VALIDATION.md#g10-1)。
- [x] [G10.2 派驻与供粮](VALIDATION.md#g10-2)。
- [x] [G10.3 协防与战损](VALIDATION.md#g10-3)。
- [x] [G10.4 撤回与恢复](VALIDATION.md#g10-4)。

## 后续玩法 · G11 拓荒与分城 · 验收 4/4

- [x] 首版设计确认，首都行宫 1 级解锁拓荒。[详细设计](plans/2026-12-31-g11-settlement-and-second-city.md)
- [x] [G11.1 选址与发队](VALIDATION.md#g11-1)。
- [x] [G11.2 成功建城与切换](VALIDATION.md#g11-2)。
- [x] [G11.3 抢地与恢复](VALIDATION.md#g11-3)。
- [x] [G11.4 两城独立经营和派队](VALIDATION.md#g11-4)。

## 后续玩法 · G12 攻城占领与世界目标 · 验收 4/4

- [x] [G12.1 目标与发兵](VALIDATION.md#g12-1)。
- [x] [G12.2 多方争夺](VALIDATION.md#g12-2)。
- [x] [G12.3 易主与夺回](VALIDATION.md#g12-3)。
- [x] [G12.4 故障恢复与回归](VALIDATION.md#g12-4)。

## 后续玩法 · [G13 战略城争夺与赛季胜利积分](plans/2026-12-31-g13-strategic-cities-and-season-victory.md) · 已完成，4/4

首版验收完成，开发版 v27。

- [x] G13.1 三城与名额。
- [x] G13.2 控制时间与积分。
- [x] G13.3 赛季封榜。
- [x] G13.4 四人两盟试玩。

## 后续玩法 · [G14 市场、商队与资源交易](plans/2026-12-31-g14-market-and-caravans.md) · 已完成，4/4

首版验收完成，开发版 v29。

- [x] G14.1 市场激活、商人容量与运输预览。
- [x] G14.2 本人城市及盟友之间的运输、入库和返回。
- [x] G14.3 市场报价、并发成交和双向运输。
- [x] G14.4 浏览器试玩、核心业务验收及文档收尾。

<a id="g15"></a>

## 后续玩法 · [G15 多兵种混编出征与克制机制](plans/2027-01-01-g15-mixed-marches-and-counters.md) · 已完成，4/4

使用 MySQL v29。两会话试玩与基线旧任务履约均通过。见[实测](VALIDATION.md#g15)。

- [x] G15.1 混编出征选择、报价与快照。
- [x] G15.2 多兵种扣兵、行军与归队。
- [x] G15.3 加权攻防、战损分配及混编战报。
- [x] G15.4 浏览器试玩与最少必要的正确性验收。

<a id="g16"></a>

## 后续玩法 · [G16 联盟协同作战与战略城协防](plans/2027-01-01-g16-alliance-operations-and-strategic-defense.md) · 已完成，4/4

G16 验收使用 MySQL v30。各项已验收并提交推送。[玩法设计、数值算例及核心验收清单](plans/2027-01-01-g16-alliance-operations-and-strategic-defense.md#checks)

- [x] G16.1 联盟作战计划与参与入口，玩家自行选兵并确认。
- [x] G16.2 多方协同进攻与各自战报，按实际抵达顺序结算。
- [x] G16.3 战略分城援军派驻、协防、易主履约和归队。
- [x] G16.4 多账户真实试玩，核对攻占、防守、市场补给与赛季积分。

## 已完成 · [G17 首都调兵与分城常驻](plans/2027-01-01-g17-capital-to-branch-troop-transfer.md) 4/4

基线为 `8a9de8c`、MySQL v30。当前开发版为 MySQL v31。[实测记录](VALIDATION.md#g17)

- [x] G17.1 本人分城选兵、行程与供粮报价。
- [x] G17.2 首都派出、分城入驻、供粮交接与整队折返。
- [x] G17.3 同秒反攻、易主与盟友联防对账。
- [x] G17.4 多账户真实试玩与重登核对。

## 待确认 · [G18 双城来袭预警与联盟求援](plans/2027-01-01-g18-dual-city-alerts-and-alliance-aid.md) 0/4

基线为 `634247f`、MySQL v31。仅提交设计，确认后实施。[数值算例](plans/2027-01-01-g18-dual-city-alerts-and-alliance-aid.md#numbers) · [核心验收清单](plans/2027-01-01-g18-dual-city-alerts-and-alliance-aid.md#checks)

- [ ] G18.1 双城来袭总览，切城查看、训练和自调。
- [ ] G18.2 首都与战略分城按波求援，核对可见范围和失效规则。
- [ ] G18.3 按驻防窗口确认派援，核对唯一名额、战损、归队和供粮。
- [ ] G18.4 三账户临战试玩，对照有无援军的控制权和积分。

## 已完成 · [站内战果提醒](VALIDATION.md#battle-notifications) 4/4

- [x] 到达结算写入战报及双方各一条提醒，按我方身份显示结果。
- [x] 重复唤醒保留唯一战报和两条提醒。
- [x] 离线保留未读。查看战报按可见条目标记，双方互不影响。
- [x] 第三方不能查看或清除其他玩家的提醒。

独立 outbox 暂缓。首版只做站内提醒，不接世界广播、返程提醒或外部推送。

## 已完成 · 城市 Actor 核心 12/12

[唯一勾选清单](plans/2026-12-27-march-settlement-implementation.md#checks)已记录 S1～S12。S6 完成建筑及动态资产复用，S10 和 S11 完成 v16 数据库围栏、同机双 Worker 调度与接管。[实测记录](VALIDATION.md#actor-results)区分了不同版本。

**[S12](plans/2026-12-27-march-settlement-implementation.md#s12) 核心完成。** 围栏版协调扫描 50×60 秒（3000/3000、P95 503.5 ms）、129 路页界、真实 Pulsar 同片等待、旧票自然到期及 DB-only / 本地扫描撤回通过。不重跑 HC、HO 全套或扩大容量。

- [ ] 上线前：真两台物理主机、网络分区与长稳，生产停写排空后升级 v14～v16。

## 已完成 · 多城攻防热点优化（5/5）

[多城攻防热点优化方案](plans/2026-12-26-march-hotspot.md)和[实施清单](plans/2026-12-26-march-hotspot-implementation.md#checks)。[HO01 固定负载基线](plans/2026-12-26-ho01-results.md)及 [HO02 扫描协调](plans/2026-12-26-ho02-results.md)已通过，[HO03 有限让行](plans/2026-12-26-ho03-results.md)研究完成，两档均否决。[HO04 单机复验](plans/2026-12-26-ho04-results.md)通过。[HO05 单机复测](plans/2026-12-26-ho05-results.md)通过，保留本地扫描。该轮为 S1 之前的基线。

## 已完成 · 多城攻守高并发专项（6/6）

[12 月 23 日方案](plans/2026-12-23-march-combat.md)已完成规则、数据、双城队头、出征受理、到达、返程、纯库恢复、缓存与消息故障恢复和审计。含 [M13 地图出征](VALIDATION.md#m13)、[M14 私有行军与战报](VALIDATION.md#m14)、[M15 双人首战](VALIDATION.md#m15) 和 [M16 关停与履约](VALIDATION.md#m16) 共完成 16/16。见 [C 阶段记录](VALIDATION.md#march-c-validation)。

[HC01 已通过](VALIDATION.md#hc01)。后续改动保留[逐波回归](../services/mist_march_hc01_test.go)，包括同秒城防、六城依赖与互攻及三项负例。

[HC02 已通过](VALIDATION.md#hc02)。后续压测按[双城指标说明](plans/2026-12-25-march-concurrency.md#hc02-metrics)记录各阶段与提交结果，保留真实锁等待和提交异常回归。

[HC03 已通过](VALIDATION.md#hc03)。保留[30 组实测](plans/2026-12-25-hc03-results.md)和原始逐轮记录。仅验证单机，未测出容量上限。

[HC04 已通过](VALIDATION.md#hc04)。[24 轮对照](plans/2026-12-26-hc04-results.md)支持保留深度 32 供复验，默认仍为 8。

[HC05 已通过](VALIDATION.md#hc05)。保留[真实故障恢复](plans/2026-12-26-hc05-results.md)与停机发布复现，旧游标持久化另验。

[HC06 已通过](VALIDATION.md#hc06)。[单机复验](plans/2026-12-26-hc06-results.md)完成，后续跟踪热点重复检查与 503、长稳积压及真实多机恢复。仅在[专项清单](plans/2026-12-25-march-concurrency.md#checks)勾选。

## 已完成 · 行军 D 阶段（4/4）

[M16](VALIDATION.md#m16) 在隔离世界完成停新单、重启、原号重放、延迟归还和重新开放后结清。[行军清单](plans/2026-12-23-march-combat.md#checks) 16/16。已合入本地 main（`bfc73a3`）。接单默认关闭。后续风险与运行边界见[交接](handoffs/2026-12-27-march-complete.md)。

## 已完成 · 训练与驻军 A～D 阶段

[规则、兵种与验收清单](plans/2026-12-22-training-garrison.md#checks)是 T01～T16 的唯一勾选处。当前实施 16/16。T01～T16 已通过。兵营、集结点、首局对账和隔离试放已完成，D 阶段证据见[验证记录](VALIDATION.md#training-d-validation)。以下为已确认的 A 阶段测试规则。

| 项目 | 测试规则 | 影响 |
|---|---|---|
| 首发兵种 | 两阵营各一兵，岩盾卫和枝矛手同价同速 | 双方能复用首局验收，阵营战斗差异以后验证 |
| 训练位 | 每城 1 位，每批 1～20 人，整批入驻，不追加、取消或加速 | 建筑独立并行，避免部分发兵与退款 |
| 供粮 | 建筑人口已计入基础净粮。预留在训和在建需求，完工起耗军粮，有兵至少余 1 粮/时 | 不会饿死或断粮，缺余粮先升农场 |
| 验证环境 | 独立 MySQL、Redis 子进程和 Pulsar 停机重启已通过专项 | 保护存档、预览库及既有服务 |

## 后续与上线前

- [世界通知和百科](plans/2026-12-27-world-features-implementation.md)W07～W09 已验收并合入 main，整体 8/8。游戏功能在 [dev 工作树](handoffs/2026-12-30-office.md#office-worktrees)继续，站内战果提醒已完成。真实两机和网络分区恢复留到上线前。
- 具体兵种、分设施队列、同盟集结与援军另评估。普通玩家对战前仍需确认同盟边界。正式行军容量在上线前按目标环境和预算另验。
- [金币 F1](plans/2026-12-13-gold-instant-completion.md) 余同负载对照，当前 25/26。[方案 C 第 10 步](plans/2026-12-21-redis-city-consistency-c.md#checks) 余成本及容量验证。均留到上线前单独确认，目标环境复验另记。
- [D6 放行门槛](plans/2026-12-20-d6-gates.md)与消息确认专项继续保留。[E1 截止记录](E1_BASELINE.md)不自动续跑。
