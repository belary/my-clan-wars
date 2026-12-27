# 热点结算、跨页扫描与城市 Actor 实施计划

2026-12-27 · [架构](2026-12-27-march-settlement.md) · [HO05 原记录](2026-12-26-ho05-results.md) · [故障矩阵](2026-12-26-ho04-results.md) · [历史复核](#replay)

本地 main 89401df 已合入行军 16/16。世界通知与百科另存 31fd622，未混入。旧 S1～S12 没有已验收生产项。保留合并后 HO05Short 结果，取消先跑全矩阵的安排。以下重新编号，勾选表示正式路径已改且必要验证通过，容量单列。

<a id="checks"></a>

## 阶段一 · 双城事务

- [x] **S1 队头成本。** 在 services/game_service.go 和 internal/citystate/state.go 限制每条索引分支的候选量。按状态分别寻找首项，业务含全局，投影排除全局。对照旧 SQL 的完整输出、空结果、同秒、阻塞和深队列。回退旧查询。
- [x] **S2 战后增量。** 在 mist_march_completion.go 和 citystate 复用战前校验结果，仅变更驻军、在途、净粮、库存和下一边界。目标每战减少两次完整重建。复用首战、守恒、回滚、重放和归队断言。回退 Derive 和 Save。
- [x] **S3 减少重复探测。** 依赖 S1～S2。scanner 和 mist_march_queue 使用可信度有限的下一事件提示，锁后复核。要求过期提示不改变顺序、额外事务减少。异常恢复原单城探测。

<a id="actor-checks"></a>

## 阶段二 · 进程内城市 Actor

- [x] **S4 内存资料。** 依赖 S2。以城市为键管理从真实输入构建的不可变资料，先复用建筑效果等解析结果。核对换版、升级、失效、容量限制和并发隔离。关闭后直接读取。
- [x] **S5 邮箱与执行。** 依赖 S3、S4。统一扫描、消费和 API 追赶入口，同城串行、异城并行。双城只由一个事务执行，释放当前锁后再追溯依赖。验证取消、互攻、重放及关停。回到直接推进。
- [x] **S6 动态状态。** 已实现进程内命令入队和提交后动态候选（52e4445、9b9222d）；空资产守城用一条存在性查询证明四类明细为空（f4cfa88），无需假设旧版本有效；v15 已新增动态资产权威代次。提交后发布双城候选，未知结果、旁路写和代次冲突均弃用。验证旧版并行写、恢复与失效。未通过保持权威明细校验。
  - [x] 本地命令写入入口与同城互斥，动态候选提交发布及锁内原文比对。
  - [x] 空状态直接权威证明、同版本异常明细拒绝与恢复。
  - [x] 持久化建筑资料/目录代次，双城锁查询内核验并复用暖 Actor 建筑明细（v14 真库通过）。
  - [x] 持久化资产版本及跨进程写入自动失效；训练事件关系纳入订单代次，队头及活跃行军跨城关系继续权威读取。

## 阶段三 · 扫描和消息

- [x] **S7 跨页续扫。** 依赖 S5 的安全推进。scanner、worker、coordinator、lease 实施有限满页续扫，逐页确认。129 路两处相邻提交间隔目标 ≤70 ms，检查空探、回绕、租约与关停。退回一页。
- [x] **S8 动态执行槽。** 依赖 S7。空闲槽领取未执行城市，限制热点独占。冷热交换验证冷城等待、无重入及队头阻塞。退回原步长。
- [x] **S9 Pulsar 唤醒调度。** 7c7811c、41ed703、335e16f 按城市轮转派发、有界排空和 ACK 后补偿推进。区分同片积压和事务耗时，保留提交后确认、重投去重、数据库扫描兜底。真实 Broker、丢 ACK、退出和无关城市可见通过。退回原消费路径。
  - [ ] 后续业务战果通知。在独立世界功能接续时补充提交一致的待投记录。此子项单独跟踪，不计入本次 S9 唤醒调度验收。

## 阶段四 · 分布式归属

- [x] **S10 数据库围栏。** 依赖 S6 写入协议。迁移分区归属代次和写入校验，覆盖 API、Worker 与旁路。混部旧写者受限，代次落后拒绝提交。回退前先停新写并排空。
- [x] **S11 路由和接管（核心实现、同机多进程）。** Redis 扫描租约与 Pulsar 城市键收敛调度，MySQL 拒绝旧主。批量领取、同页让出外属城、API 释放租票、进程退出后接管已通过核心验证。实际两主机与网络分区纳入 S12/上线前，不将同机结果当作两机验收。退回受围栏保护的数据库路径。
- [ ] **S12 容量与撤回。** 依赖前述实际入选方案。核查启用围栏后的最终单城 50 战/秒、129 路尾延迟和同片等待，逐项关闭并验证旧世界履约；真实两主机部署、网络分区接管另列必要上线前验证。未达标列出支持档位及剩余瓶颈。

## 证据和停止条件

2026-12-28 · S11 城市归属调度与接管。扫描查询同页读取有效归属，外属城市跳过并安排近租期回查，双城领取冲突只让出当前队列，不阻塞无关城市或错误置为扫描故障。领取合并为一次按城市 ID 排序的锁查询和一次批量更新；API 指令结束释放精确代次，失败/退出由 DB TTL 恢复；互攻领取冲突让出本地票，禁止持锁互等。Pulsar Key_Shared 按城投递，其他节点持票时沿用 NACK，ACK 后补偿不强占他城。现有 Redis 扫描租约和游标继续只收敛调度，丢失后本地补扫仍走 DB 围栏。Fenced Worker 补扫最长 1 秒；所有业务仍执行原双城事务，不增加跨 Actor RPC。API 遇外属短租约返回原 queue_backlog，客户端沿用请求号重试；未实施 API RPC 转发。

真实隔离 MySQL + Redis、两个独立 Worker 进程，HO05Short 50×2 一轮 100/100 窗内提交，100 次成功尝试，P95 769.3 ms、最晚 843.1 ms，平均单战 14.462 ms（含领取等待，connection 2.480、verify 2.832、derive 1.711、commit 1.815 ms）、Questions/战 33.85。首次未合并双城领取的短窗 15.152 ms、35.86 Questions/战；合并后减少约 2 次。对照 S6 无分布式围栏 27.79 Questions/战，围栏引入额外 SQL，短窗单战仍低于 20 ms；不能声称围栏版长时容量已验收。HO02Crash/mid：W1 提交 1 战后进程退出，Redis 余租期约 1964 ms，W2 接管剩余 19 战，2.902s 完成，原有回执、账本和游标断言通过；TestMySQLCityActorFence 同轮通过。证据 .local/ho05short-0adffd7f689f421093b9c91bde85ce70；首次候选 .local/ho05short-8723740c60e6461ca1525adaab548f38。仅同机多进程，真实跨主机部署与网络分区、最终容量及撤回留 S12/上线前；不重复大规模故障矩阵。

2026-12-28 · S10 v16。city_actor_fence 每城持久化 owner、epoch、lease_until；新城事务初始化。actor_fencing 默认 false，启用需 city_actors；进程启动生成随机 owner，不依赖 Redis 序列。双城邮箱入队后按城市 ID 原子领取两张票，热票复用；业务锁查询同时锁定归属行，校验 owner/epoch/DB 时间，提交前复查两票期限。未开启 Actor 的 v16 API、Worker 也检查活跃归属，不能旁路旧票。持事务不等待其他 Actor/RPC，领取冲突快速退回，接管重载 MySQL。旧版必须停写升级；运行账号禁止绕过正式写入口、DDL、直接改版本/归属表。真库 TestMySQLCityActorFence 验证双城领取、活跃拒绝、到期接管、旧票及 DB_ONLY 拒绝与唯一战报，ArrivalSameSecond、MarchMigration 同轮通过。证据 .local/ho05short-62ceaa6c6ea142bc8916f5b184c2b46f。S11 继续实现调度归属与跨 Worker 接管，容量另计。

2026-12-28 · S6 动态资产 v15。新增 city_actor_asset_revision，驻军、订单（包括训练事件关系）、本城在途存在性分别有代次，兵种配置增量由全局代次保护。DML 触发器与业务同事务推进；双城锁同时锁定版本，不增加独立读取。命中后驻军、建造/训练订单、无活动行军状态直接复用；有活动行军仍核验关联及条款，队头依然实时 SQL 核验，不缓存事件先后。战后按实际战损和本次源城行军更新递增已知代次，提交成功才公开候选，旧代次/未知提交回到权威读。版本机制允许多个进程 DML 写者自动触发失效；DB 围栏与路由另由 S10/S11 完成。
隔离 MySQL 定向：CityActor、WarmAuthority、MaterialVersion、ArrivalSameSecond、MarchMigration 通过。HO05Short 50×2 两轮 100/100 均窗内结算、无重复，单战 14.344/14.619 ms，verify 2.873/2.860 ms，Questions/战 27.79/27.79（v14 28.80），P95 769.0/792.2 ms。对照原始目录 .local/ho05short-8a4169f1065f410f986a38b6ebc529b3。保留原 50×60 记录，不重复长窗。S6 核心完成；不以缓存活跃行军跨城关系及队头为验收必要条件。

2026-12-28 · S6 建筑资料版本协议（v14）。双城锁读取时同时锁定持久化代次；暖 Actor 命中跳过 ReadSites。MySQL 8.4.7 定向验证 CityActor、WarmAuthority、MaterialVersion、ArrivalSameSecond、MarchMigration 共 5 项通过。复用 HO05Short 50×2 两轮：100/100、100/100 窗内完成，零重复、零积压。平均单战 14.869/14.847 ms（前版 15.917/15.859）；verify 3.247/3.239 ms（前版 3.650/3.604）；Questions/战 28.80/28.80（前版 29.83/29.82，含监控），P95 789.8/781.9 ms（前版 840.4/853.0）。减少约一次建筑权威查询/战，提交时延差异不全部归因于本次改动。保留前版长窗，无需重复全矩阵。原始证据 .local/ho05short-fb7c146f89424dd78599987706f0c0e6。go test -count=1 ./...、go vet ./...、go build ./... 通过（全仓未配置外部依赖的专项按原条件跳过）。S6 资产/事件版本仍未完成，S10～S12 不勾选。

S6 进展 · 52e4445、9b9222d、f4cfa88。建造、训练、派遣、即时完成命令已纳入本地邮箱。动态候选按字段原文比对复用，空资产守城以一条权威 SELECT 核验四类关系。隔离真库 13 个顶层用例通过，包括暖 Actor 同 read_rev 旁路破坏、拒绝部分提交、修复后重读、训练和支付回滚、重复及同秒先后。新候选 50×2 第 1 轮 100/100 窗内提交，P95 853.0 ms，单战 15.859 ms、校验 3.604 ms、Questions/战 29.82；提交耗时 5.225 ms，单轮变化不代表纯 Actor 收益。相比上一版同档 Questions/战约 32.82，减少约 3 次权威读取。S6 仍未完成数据库版本协议。

S9 · 335e16f、0b481ab。Actor 模式 TestHO04Rollback 验证退出并退回本地扫描后原待投事件恢复，未重复发布，原回执和归队一致；恢复约 130.5 ms。TestMarchBrokerAckLoss 验证提交后丢 ACK，重接收到 2 条、重复 1 次、ACK 2 条，唯一战报及驻军对账一致。已确认有效消息后，最多再推进 8 个同城事件，各自独立双城事务，额外推进失败不影响已确认的原消息。真实 Broker 20 战 swap 组，原按城轮转尾部 7154.9 ms，冷城建造/训练 128/150 ms；新尾部 421.5 ms、P95 406.6 ms，冷城均约 127 ms。两版均 13 队满 NACK、11 次有重投标识、22 ACK、42 次发布及收据完整。新最后 ACK 到期后约 6201 ms，分开统计。原有 HC 断言全部保留，仅把等待 ACK 与等待游戏业务完成分开。独立战果通知 outbox 尚未实现。

**50×60 组合正式筛选，8a3f3a8 启动版本。** 真库双 Worker 协调扫描，Actor、跨页与动态槽均开启。3000 战全部在 60 秒窗口提交，50.00 战/秒，零积压、零排空，3000 次尝试无重复；P50 353.8 ms、P95 652.6 ms、P99 681.6 ms，最晚 821.5 ms。成功战均耗 13.413 ms（校验 4.739、战后 1.784、探测与队头 1.717、提交 1.876 ms），Questions/战 32.421。串行战后及归队账本一致。相对 HO05 历史 36.760 ms、27.10 战/秒，成功战均耗下降约 63.5%。单轮达到容量筛选目标，未宣称正式多轮、动态新候选或跨节点围栏已经验收。S12 保留未勾选。

S8 · cdb0770。冷城随空闲槽领取，低 ID 和高 ID 两种守城布局各一轮正式样本均完成 100 战且对账一致，无关建造可见 150.2、150.4 ms，训练 127.9、128.4 ms，改善原小 ID 建造约 1583 ms 的等待。分攻第 1 轮两个冷城均约 1479.3 ms，仍受页序和执行槽限制。逐页唯一领取，原步长可关闭恢复。

S7 · ad6e3cc、aaebe63。独立 129 路分攻第 1 轮两处相邻提交间隔 21.708、21.089 ms（HO05 原五轮合并中位 218.483 ms），通过全部 129 战与归队对账。满页续扫三页有界，故障复用 TestHO02Crash 两个断点，提交后未确认游标可接管，批次重放无重复战报；排空与租约仍逐次检查。

S5 · 2d8b570 和 41ed703。单城探测与双城结算均在数据库连接前排队，等待后复核停机与租约。反向互攻等待取消、独立城市并行、同秒双战、过期提示遇退避及终止阻塞、混合旧写者争用、11 个写点回滚、关停与失租回归通过。仅约束本进程事件推进，不宣称直接 API 命令和跨节点单写。

S4～S5 组合筛选（含 fa243bb、提前调度和扫描开关）。协调 50×2 两轮，均 100/100 及时提交，窗口剩余与排空为零。每战总计 16.079、16.106 ms，校验 4.744、4.803，战后 1.729、1.725，探测加队头 1.661、1.649，提交 4.410、4.413。Questions/战 32.81、32.82，P95 833.5、833.3 ms。组合收益不能全部归给内存。此轮 Worker 在 aaebe63 的最后一项旧提示清理和 41ed703 前编译，最终长窗另列。

**50×60 单轮筛选，第一阶段 a976aec。** 复用 TestHO05Long50 的 1/coord，一轮 3000 战与串行参考逐项核对，归队后也一致。窗口内 2963 战，49.38 战/秒，余 37 战，排空 571.9 ms。逐战 P95 1440.8 ms，P99 1630.3 ms。3000 次尝试全部提交，2942 次下一战提示，全程 Questions/战 38.32。窗口内成功战均值 16.425 ms，其中校验 7.018、战后 1.751、探测与队头 1.694、提交 2.769、计算 0.001 ms。对照历史协调组中位 27.10 战/秒、余 1374，差异包含运行环境和轮次影响。

**未满足容量目标。** 13 次相邻战斗从前次 End 到下次 Start 的间隔超过 50 ms，合计约 10.73 秒，包含正常等待未来到期的时间。第 2950 战结束距下秒约 95 ms，下一次尝试却晚于到期约 787 ms。aaebe63 让协调扫描用已提交的下一战时间缩短下次调度等待，不推迟原轮次。该改动、额外 6 次往返削减和 Actor 均不属于本次长窗。

S4 · 2d8b570 落地城市资料副本和提交后发布。TestActorMemory、TestCityActorTurns 和 MySQL 的 TestMySQLCityActor 已覆盖升级、同规则内容变化、规则换版、旧副本隔离、余额和余数独立、空闲淘汰、双城发布和失败清空。未开放动态资产跳读。fa243bb 另将身份和战前边界复用、路线查询合并，共减少 6 次往返，独立于 Actor 开关。

S3 · a976aec。复用 HO05Short 的 50×2 档，排除预热，各两轮。协调每轮 98 次提示、本地 97 次。竞争重投按双城队头重新核对。对照同机 89401df，表内为成功样本均值，窗口外提交也计入耗时。每战固定省去战后两套共 14 条 SELECT，Questions 是隔离实例增量除以成功战数，含探测、重复尝试和监控，不等同于战斗事务 SQL 数。

| 扫描和版本 | 总计 ms | 校验 | 战后 | 探测加队头 | 提交 | Questions/战 | 窗内战/秒 | 窗末剩余 | 排空 ms |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 本地原版 |22.74|6.85|7.26|3.58|1.86|75.40|41.5|17、17|369、361|
| 本地增量 |18.67|7.06|1.70|1.96|4.48|47.11|50|0、0|0、0|
| 协调原版 |22.51|6.93|7.36|3.23|1.84|59.87|41.75|16、17|339、373|
| 协调增量 |18.77|7.16|1.75|1.63|4.58|38.84|50|0、0|0、0|

协调新样本逐轮 P95 为 993、978 ms。提交耗时上升，短窗余量很小。该档无无关城市，另看分攻样本。

S2 · a976aec。通过首战、回城、三城依赖、战报对账、故障回滚及 HC 重放。独立导出提交复跑双 API、提交前后杀进程、第二城缓存断连与丢回复、Redis 重启及退役，均通过。

S1 · a976aec。MySQL 8.4.7 上空队列、3000 行、主城与关联城、全局及阻塞候选均与完整排序一致。投影仍排除全局。

优先复用 HC/HO 的种子 42、双 Worker、每池 12、页长和单城预算 64、并发 2、UTC 一倍速。固定相同输入、同扫描模式、相同时间口径。开发先提交业务差异，再跑受影响的正确性用例和短窗。短窗无净收益立即停止该候选。明确收益后才做长窗，优先复用 HO05 20×60、50×60 与 129 路。记录 SQL 次数的统计边界、成功阶段、有效吞吐、积压、排空和冷城等待。单城目标每战低于 20 ms，50×60 窗口末余量和排空均为零，逐战 P95 ≤1 秒，不能用短窗推断长窗。新旧账、事件顺序、战报唯一、Carry、兵力、资源、重启和原回执必须一致。

<a id="replay"></a>

## 附录 · 只读复核 HO05

在保留 HO05 原始目录的 backend 下，以 PowerShell 执行以下命令。只读取既有两个批次的正式协调轮，不访问数据库。输出应含 1640、1614、1626，138 个换轮间隔中位约 1.522 ms，10 个跨页间隔中位约 191.852 ms，及 4880 战的分阶段均值。原始文件不随 Git 分发。

```powershell
@'
const fs = require('node:fs'), assert = require('node:assert/strict')
const time = t => Date.parse(t.slice(0,19)+'Z') + 1000*Number('0.'+(t.split('.')[1]||'0Z').slice(0,-1))
const median = v => {
  const a = [...v].sort((x,y)=>x-y)
  return (a[(a.length-1)>>1]+a[a.length>>1])/2
}
const win = []
for (const [folder,name,n,rounds] of [
  ['ho05long50-6fc61dc38a6042a7abcfe2a165f04d26/long','stream50-3000-false',3000,3],
  ['ho05matrix-da5712d2f7d048aba21bb2b78e28a914/matrix','spread-129-true',129,5]
]) {
  const gaps = [], edges = [], counts = []
  for (let r=1;r<=rounds;r++) {
    const path = '.local/'+folder+'/coord/ho-'+name+'-two-'+r+'/'
    const w = [1,2].map(i=>JSON.parse(fs.readFileSync(path+'w'+i+'.json')))
    const b = w.flatMap(x=>x.Battles||[]).sort((x,y)=>time(x.End)-time(y.End))
    assert.equal(b.length,n)
    assert.equal(new Set(b.map(x=>x.World+'/'+x.Event)).size,n)
    assert(b.every(x=>x.ClockValid && x.Outcome==='committed' && x.Source==='scan'))
    const points = w.flatMap(x=>x.Points).sort((x,y)=>time(x.At)-time(y.At))
    const pick = key => points.filter(p=>p.Name===key)
    const start = pick('redis_scan_started'), end = pick('redis_scan_completed')
    const sizes = pick('page_size')
    assert.equal(start.length,end.length)
    assert.deepEqual(sizes.map(p=>p.Value),n===129?[64,64,3]:Array(47).fill(1))
    sizes.forEach((p,j)=>{
      assert(time(start[j].At)<=time(p.At) && time(p.At)<=time(end[j].At))
      if(j) gaps.push(time(start[j].At)-time(end[j-1].At))
    })
    if(n===129) {
      for(const i of [64,128]) edges.push(time(b[i].End)-time(b[i-1].End))
    } else {
      const t = Math.min(...b.map(x=>time(x.Due)))
      const a = b.filter(x=>time(x.End)>=t && time(x.End)<t+60000)
      counts.push(a.length)
      for(const x of a) {
        assert.equal(x.Stages.length,13)
        const v = Object.fromEntries(x.Stages.map(s=>[s.Name,s.Elapsed/1e6]))
        v.probe = x.Probe/1e6
        v.total = Object.values(v).reduce((s,y)=>s+y,0)
        win.push(v)
      }
    }
  }
  console.log(name, counts, gaps.length, median(gaps), Math.max(...gaps), edges.length && median(edges))
}
assert.equal(win.length,4880)
for(const k of Object.keys(win[0])) console.log(k,(win.reduce((s,x)=>s+x[k],0)/win.length).toFixed(3))
'@ | node
```
