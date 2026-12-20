# D6 持久化 Broker 积压恢复交接

最新结论见 [实测报告](../D6_BROKER_BACKLOG.md) 和 [逐项清单](../plans/2026-12-20-d6-broker-backlog.md)。消息恢复通过，ACK 游标不重投强条件失败；D6 整体仍 23/37，不关闭。

## 实测结论

- 两轮各 8 普通、4 延迟，共 24 个唯一 Message ID，全数在原持久订阅恢复，Key、载荷摘要和运行标记一致。8 条延迟消息均未早于原定时点；未 ACK 的消息以同一 ID 再次收到。
- 两端 Worker 在消息恢复期间停止；验证客户端直接核验原 ID 并确认，没有调用业务处理或扫描。全部引用既有完成事件，没有新增订单。这是消息层恢复证据，不能当作新的自然完工或扫描补偿验收。
- 已响应 ACK 的消息在后续强退后重现：分别 7、3、2 次，涉及 10 个唯一 ID。最后一次保持连接与零积压 15.072 秒仍失败。SDK RedeliveryCount 样本为 0，不能代替 ID 证据。未确定唯一原因，未改参数，也不承诺更长等待一定解决。
- 最后只核验和确认剩余两个原 ID，不再追加故障。A/B 普通 V1 Worker 已恢复，API/Worker ready，Nginx AB confirmed，消费者 2、积压/未确认 0。恢复后的 83 秒跨度快照覆盖两个扫描周期，并非连续逐秒观测。
- 原库只读复审通过：51 单、64 城、868 条资源流水；与测试前基线 28 表摘要一致。没有新增业务写入。普通测试 102 通过、0 失败、111 跳过，vet/build 通过；跳过的集成项不能算通过。

脱敏归档为主证据目录内 `backlog-evidence.zip`，SHA256 `44a997949793a0dd7a55c214eca2a9d0929504e54129f27b9cf544e527d3281f`。成员白名单、逐项读回、摘要及秘密检查通过；原始私有日志/receipt 不在 ZIP 中，仍保留本机。

## 必须保留的现场

Git HEAD `aaeb9eabf21f66a116b2c8cb0382e765db37e4ec`，已含远端两次文档提交。源码/脚本/文档仍为未提交工作区，不自动提交或推送。普通运行基线为 `ffc5085`，V1 `2026.12.19-d6-vm`。保留远端 E2/R5 读路径规划和本轮 D6.4/D6.5 修改。

Broker 实例 `5807a1151ad74b2b9a9ee4e3ea768348`，16650/18080，元数据 `zk:127.0.0.1:12181`。主题 `persistent://public/default/d6-712b11d992fe4a6a8227ef4b6ef42c92`，订阅 `d6-712b11d992fe4a6a8227ef4b6ef42c92`。本轮五次 Broker/ZooKeeper 进程同时强退均复用同目录/配置/Bookie VERSION，未重建。原 memory Broker 历史丢失结论不变。

本机 13326 原库 `slg_test_e00fd4c5d02e4fc6` 与保留专项库 `slg_test_83af0ab99b39416a` 均保留；后者负向审计数据故意不一致，禁止修复或清理。3308 存档、原 Redis 6379 未动，最终均无监听。Default Switch 为 `172.27.160.1/20`，现有临时别名 `172.20.176.1/20` 保留，Ubuntu B `172.20.178.134`；不得重建 VM、库、身份或主题。

## 证据及工具边界

原始失败目录 `.local/d6-vm/backlog-20261220T035509Z`；主证据目录 `.local/d6-vm/backlog-20261220T040602Z`。`backlog-current.json` 指向后者。`closure-current.json` 现指向后者的 `d65-1797740135697324900` 复审，不表示旧证据被删除。`database-preservation.json` 指明测试前摘要基线。

`result.json` 严格失败不覆盖；`recorded-message-recovery.json` 的旧派生 ACK 列表有字段标签问题，原始 ID 有效，纠正值见 `verified-settled-recovery.json` 与 `recovery-summary.json`。中间 running 状态不能作为通过；最终汇总明确保留立即/15 秒 ACK 条件失败。TTL 空响应及无人消费 type=None 的工具修正也保留日志。

新增 `d6-backlog*.ps1` 与 `scripts/d6-mixed/backlog*.go` 是本轮范围受限的故障验证工具；严格主流程仍会暴露 ACK 条件失败。不要为“全绿”反复运行、重发、purge、seek、reset、unsubscribe 或新建同名订阅。私有 receipt/日志可能含控制令牌，只在 `.local` 保存；对外使用经过白名单与秘密检查的 `backlog-evidence.zip`。

下一步应先读失败证据、核验实时归属和当前积压，再确定新的问题范围。未验证宿主/独立物理机掉电、磁盘丢写/损坏、跨机副本故障、生产集群及长期授时；未新增待处理订单或扫描补偿实验，原内存 Broker 历史不可还原。按用户要求不清理、不部署其他环境。
