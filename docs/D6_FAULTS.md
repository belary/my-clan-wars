# D6.3 双节点故障与精确消息窗口演练

2026-12-19 · 基线 [060e0e8](https://github.com/belary/my-clan-wars/commit/060e0e8fe2c9e391fe00e68682773fbe7b34577c) · [逐项清单](plans/2026-12-19-d6-faults.md)

## 环境与隔离

沿用脚本新建的本轮 MySQL 13326、随机测试库、独立 Broker 与入口。保留原 D6.2 世界 2 的 32 城、23 笔历史命令/订单/事件及批量审计。新增世界 3 的 32 个独立故障玩家，复用已发布规则，不运行迁移或重新导入等级配置。原名单另存，合并名单由两 API 逐请求重新读取。金币、旧规则及配置签名参与每轮审计。家中 MySQL 3308、Redis 6379、备份与非本轮进程不参与。

A 是 Windows 宿主应用，B 是同宿主 Hyper-V Ubuntu 来宾应用。MySQL、Broker、Nginx 和控制器仍集中在 A。来宾断电只证明独立虚拟节点接管，无法证明物理宿主或共享依赖高可用。Broker 当前内存元数据的重启恢复也不在本轮验收内。

## 操作顺序

普通构建先执行 F1 双向摘流排空、F2 双向突然退出及 F3 来宾断电。每个正式轮次先在故障侧提交一笔原工期 150 秒订单，再在存活侧原号重放及提交一笔新单，期间约每秒两次读、每十秒原号重试。等待 Worker 自然完工，不改 due_at、不以目标城新指令触发同步追赶。

F4/F5 使用独立 d6fault 构建，不覆盖原二进制，不能作为发布包。普通构建遇到注入启用环境变量会拒绝启动；只有显式测试标签、slg_test_ 数据库、回环监听和独立密钥四者同时具备才开放控制。B 的控制端口使用 SSH 回环转发。切换两边测试构建是演练准备维护窗口，不算滚动升级验证。

~~~powershell
# 在 backend，已核对本轮归属后；凭据从 .local 清单读入进程环境，勿打印
go build -o .local/d6-vm/fault-driver.exe ./scripts/d6-mixed
# 使用 .local/d6-vm/fault-entry.json 指向专用故障夹具
.local/d6-vm/fault-driver.exe -config .local/d6-vm/fault-entry.json -fault-phase F1A
# F1B、F2A、F2B、F3 同样逐项执行，通过才进入下一项

.\scripts\d6-fault-build.ps1 -Action Build
.\scripts\d6-fault-build.ps1 -Action Enable
# 建立受限 SSH 转发后，执行 F4P、F4A、F5
.\scripts\d6-fault-build.ps1 -Action Restore
# 最后核对普通进程、入口 AB、两消费者和新旧审计
~~~

以上驱动有真实故障动作，不能对任意数据库或部署环境执行。fixture 工具只允许本轮回环 13326、所有权清单中的随机库，输出目录已存在即拒绝；不得为了重复演练删除夹具。故障前城市快照与每笔请求、订单响应先落本机清单，失败后保留。重复运行使用剩余空闲城市。

## 实测与边界

F1/F2/F3 的正式轮次均已通过。每轮两笔原工期订单自然完成，原响应、一次扣费、分段资源产出与余数、人口、等级和水位一致，配置、旧规则及金币签名不变。确认存活侧路由后，全部读、新单与重放均为 200，且 access.jsonl 核对实际 upstream 无误路由，观察超过 10 秒。以下耗时来自故障动作至路由确认，F1 还包含随后排空，不能当作单独探测时延。

| 轮次 | 动作至确认 ms | 恢复至双上游确认 ms | 切换窗口失败/尝试 | 确认后稳定读/原号重放 | 结果 |
|---|---:|---:|---|---|---|
| F1-A | 351 | 3,693 | 0/0，计划摘流无过渡请求 | 289 / 16，均成功 | 通过 |
| F1-B | 511 | 3,177 | 0/0 | 291 / 16，均成功 | 通过 |
| F2-A | 2,817 | 3,081 | 2/3 | 286 / 16，均成功 | 通过 |
| F2-B | 3,225 | 2,489 | 2/4 | 292 / 16，均成功 | 通过 |
| F3 来宾断电 | 4,046 | 14,875 | 2/4 | 292 / 16，均成功 | 通过，限虚拟节点 |

每轮另有故障前、存活侧各一笔成功新写。切换窗口的 6 次失败均保留，不能混入正常期后声称全程零错误；每个业务请求最终成功，暂无失联响应待认领。F3 独立观测记录 VM=Off、B HTTP 不可达、A/入口健康；订阅消费者先 2、离线后 1、恢复后 2，恢复时 backlog/unacked 均 0。离线初期 Broker 会短暂保留旧消费者，不能把关机瞬间的连接数当作持续存活。

F4-P 已通过：认领后未发送即终止 A Worker，B 在 30,075 ms 后取得 attempt=2，并成功发布。第二笔在 Broker 返回后、旧回执写库前挂起，B 等真实租约到期取得 attempt=2；释放 A 后出现 publish_receipt_failed=1，新 published_at 与 publish_after 均未被覆盖。两笔在原工期自然完成，对账差异 0。该轮关闭两个 Worker 的扫描。F4-A 已通过：A 在 completion_consumer 同步点阻塞，此时事务已提交、消息尚未 ACK；同步点内先读库对账，再强制结束 A Worker。B 收到与 A 相同的消息 ID 5:37:0:0（event 40）并 ACK，发布次数始终为 1，B wake_duplicate=1，没有第二次业务效果。两个扫描均关闭，故不是扫描补偿。客户端 RedeliveryCount=0，不能据此宣称重投计数增加；同一消息 ID 的跨进程收取和确认记录才是本轮证据。报告里的 redispatch_ms=1 是 B 启动及控制面就绪后的末次观察耗时，重投已发生，不能当作从杀进程到重投的端到端时延。

F5 的 API 快钟 +300 秒、慢钟 -300 秒及连续回拨均被摘流并返回 503，拒绝前后库存、水位与命令数不变；对应动作至确认含验证耗时分别为 1,346 / 1,968 / 2,176 ms。快钟失败请求在恢复后以原请求号成功创建，证明未缓存临时拒绝。Worker 三种注入下直接调用真实 HandleWake 均返回 clock_unavailable。API 六个连接全部持有但无业务行锁时，真实 City 服务在 5,000 ms 等待后 context deadline exceeded，连接池 WaitCount 增加；健康 B 仍接受原号重放与新订单。释放后双上游恢复。两笔订单已自然完工并通过逐城审计，故障 A 的 completion_consumer 始终为 0，健康 B 继续推进；最大 processed_at-due_at 为 6,787 ms。F5 仅关闭 A 扫描，B 保持正常约 30 秒扫描，用于在不可信时钟消费者仍占 Key 的情况下补偿结算；不把该结果当作 Broker 自动重新分配 Key。

最终故障世界 19 城的命令、订单、事件各 19：正式轮次 15 笔，加上失败编排中已提交的 4 笔，全部完成、无额外业务效果，分段产出、余数、扣费、人口、等级、水位及配置/旧规则/金币签名全部一致。故障聚合审计为 fault-d6-aggregate1797692324594053600；原 mixed-d6m1797673739763210300 的 22 城审计再次通过，原世界计数各 23。聚合过程只读数据库，忽略失败清单中未下单的候选项，实际表计数必须与全部已提交项精确一致。

Nginx UTC 日志用于时间线关联，精确到秒；驱动单调计时用于动作耗时。没有为每个检测阶段单独打点，也未逐毫秒观测数据库提交可见时刻。processed_at 与 due_at 的差只代表内部处理时间，不能写成端到端提交延迟。小样本不作为容量承诺。

## 失败记录与修正

1. 初次 F1-A 的业务自然完工及审计通过，但恢复时宿主应用继承驱动的输出管道，Go CombinedOutput 等不到 EOF。只停止该驱动，保留两笔已完成业务和原失败清单。改为将子进程输出直接写入文件后，重新完成正式 F1-A/F1-B。
2. 初次 F2-B 已提交故障前订单，systemctl 对辅助进程发 SIGKILL 返回 Invalid argument，驱动停止并恢复节点。改用 --kill-who=main，已重跑通过。前一笔也纳入最终总审计。
3. 初次 F3 被归属校验拒绝，没有关机。Hyper-V 自动检查点令系统盘路径变成 AVHDX；只比较当前路径会误判。改为只读遍历最多 16 层父盘链，确认最终到达清单中的原 generic.vhdx，且只有一块系统盘，才允许对本轮 VM 操作。保存路径链与 VM 状态，不删除或合并检查点。
4. D5 状态快照原先按被注入的墙钟先后过滤，快钟纠正后可能保留旧异常。现改为保存最近完成的校验样本，用真实本机采样时刻记录新鲜度。新增快钟恢复回归；普通构建时钟来源不变。
5. 初次只读订阅观察误用了回环管理端口，被拒绝连接；改为读取本轮 Broker 记录的绑定地址。未改动 Broker 配置。
6. F3 来宾离线时，准备工具尝试上传下一测试构建，SSH 超时并停止；等待来宾恢复后完整重做准备并成功，未记作功能验证通过。F4-P 后补充时钟探针的错误分类，再恢复普通构建、重建测试构建用于 F4-A/F5；测试构建切换均作为维护准备，未计入故障时延。

## 保留现场的只读复核

凭据只读入本机进程环境，不打印或传命令行。以下不会新建订单、初始化世界或删除数据。故障聚合已包含三个失败编排轮次；不能只审计正式通过清单。

~~~powershell
$receipt = Get-Content .local/d6-vm/database.json -Raw | ConvertFrom-Json
$env:SLG_D6_ADMIN_DSN = "root:$($receipt.rootPassword)@tcp(127.0.0.1:13326)/$($receipt.database)"
go run ./scripts/d6-mixed -config .local/d6-vm/fault-entry.json -fault-aggregate
go run ./scripts/d6-mixed -config .local/d6-vm/entry.json -audit .local/d6-vm/entry/mixed-d6m1797673739763210300/manifest.json
.\scripts\d6-fault-observe.ps1 -OutputPath .local/d6-vm/fault-observe-recheck.json
Remove-Item Env:SLG_D6_ADMIN_DSN
~~~

复核实际结果：普通构建恢复两个城市扫描周期后再次观察仍为消费者 2、backlog=0、unacked=0。对应文件 fault-observe-final-after-two-scans.json。测试二进制实际摘要保存在 fault-build-f4p-hashes.json 和 fault-build-final-hashes.json，仅作本机追踪，不把工作区测试构建当成已提交发布包。

## 发布回执的证据口径

真实租约为 30 秒，业务数据库期限为 5 秒。晚回执若被挂起超过真实租约，其原 SQL context 已到期，因此应记录“旧写入因期限取消，没有覆盖新回执”，不能声称真实进程命中了零行 CAS。成功旧回执的尝试号条件另用独立随机库 TestStaleSuccessfulReceipt 验证；该隔离回归显式模拟租约到期，与真实 30 秒接管分开报告。

F4 消费验证必须关闭两个测试 Worker 的扫描，记录完工提交前收到的 Broker message ID、杀进程后另一 Worker 收到并 ACK 的同一 ID、发布次数及最终业务审计。只有最终库存正确不足以证明 Broker 重投。

## 回归检查

普通 go test ./... 含子测试 80 通过、0 失败、110 跳过；未给该轮通用测试提供数据库、Redis、标准端口 Pulsar 等集成环境，跳过不计通过。测试标签下 fault/health/worker 三包 17 通过、0 失败、13 跳过；其中同步门和仅进程时钟注入为新增测试。普通与标签 vet、普通全工程 build、Windows/Linux 测试二进制构建及四个 PowerShell 文件语法检查通过。

另将 SLG_TEST_DSN 指向本轮独立实例的回环管理连接，且不带库名，由 testdb 为每例新建/清理独立随机库。ClockSettlement、ClockCommand、ClockEarlyWake、SlowPublishers、StaleReceipt、StaleSuccessfulReceipt 六例真实 MySQL 回归全部通过，0 失败、0 跳过。未用家中存档或本轮业务世界作为这些可删夹具。未重跑完整 Redis、标准单机 Pulsar、浏览器或发布包矩阵。

## 收尾

故障操作于 10:43 UTC 完成；后续继续会话于 14:58 UTC 恢复普通构建及最终复核。两段之间的停顿不算负载、摘流或恢复计时。恢复保留的 2026.12.19-d6-vm 普通二进制，源码修正随 D6.3 提交归档，本轮现场恢复不算新版本滚动发布。A 两角色的 faults=false，B ExecStart 均回到 /opt/slg/slg，两临时 systemd 注入文件已移除，四个角色 ready，入口 AB confirmed=true，订阅 consumers=2、backlog=0、unacked=0。进程时钟、连接池、扫描均随普通进程重建复原；SSH 隧道已停止，19701/19702/19711/19712 四个监听均关闭。

恢复普通构建，移除本轮 /run systemd 注入文件，恢复扫描、时钟与连接池，停止本轮 SSH 转发，保留专用库、来宾、旧磁盘及本机失败证据。D6.4 跨版本滚动替换、物理机掉电、共享依赖恢复、Redis 场景仍单列待验。
