# 2026-12-23 · 行军 B 阶段接手

**M01～M07 已通过，A 阶段 3/3，B 阶段 4/4，累计 7/16。** 下一项 M08 到达与战报。先读[分项清单](../plans/2026-12-23-march-combat.md#checks)、[整体计划](../DEVELOPMENT_PLAN.md#march)、[数据库 v13](../DATABASE_SCHEMA.md#march-proposal)、[待办](../TODO.md)与[本轮证据](../VALIDATION.md#march-b-validation)。

## 工作区与实例

仓库为 `D:\projects\github\my-clan-wars\backend`，分支 `main`，本次提交前的基线为 `683ff765a64a7a11750eb986916012abc9901a82`。本次本地提交一并收录训练与驻军后续实现、行军 A/B、测试及文档。接手时用 `git log -1 --oneline` 核对实际提交。本地提交不会自动同步到其他电脑。本轮新增 v13 及出征入口，正式发布版本、工作区和现有服务在接手时各自核对。

MySQL 8.4.7 使用独立 23486，UUID `188a744d-fe9e-11f1-a412-0464fa1e8a98`，目录 `.local/march-b-20261223/mysql-data/`。每个测试建立并回收自己的随机库。整仓最终 404 通过、0 失败、65 跳过，日志为 `full-verified.jsonl`。收尾核对 UUID、数据目录和四个系统库后正常关闭 23486，保留数据和日志。真实双 API 在回环临时端口启动。行军验证只用 DB_ONLY。Redis、Pulsar、现有存档和预览库均未连接，容量压测留到上线前。

## 换机与启动

先读[启动与升级手册](../STARTUP_AND_UPGRADE.md)及[提交前复验](../VALIDATION.md#march-b-package)。在目标机器核对仓库、分支与本地修改，确认远端已包含本次提交且工作区干净后，才可在 main 执行 `git pull --ff-only origin main`。发生分叉时保留两边现场。办公室与家中的数据库、试玩素材和凭据分别保管，Git 不传输这些文件。

已有服务只需检查健康和就绪时不要运行试玩脚本。v13 要求所有读写进程使用同版程序，迁移前先在独立副本验证备份。保持行军关闭。Windows 测试包只提供迁移、API 与 Worker，带页面试玩走源码模式。

## 已验证内容

| 项目 | 实现与证据 |
|---|---|
| M04 | [迁移 13](../../migrations/000013_mist_march.up.sql)复用预留表，预检孤立军务数据并识别已完成的 ALTER。模拟 v12 建造、训练与金币回执保留。新库发布 20 级墙、10 级山洞和 mist-battle-v1。27 张业务表加 1 张迁移记录表 |
| M05 | [双城队头](../../services/mist_march_queue.go)以目标为主城、来源为参与城。共享锁世界、按 ID 升序锁城市，沿更早事件追赶，追赶前释放原锁。双方投影在原到达秒止步。未来事件不拦合法金币完工，失败屏障保留 |
| M06 | [预览](../../services/mist_march_preview.go)、[出征与回执](../../services/mist_march_order.go)已接入私有路由。扣可用驻军、写队伍、唯一事件及双方状态行一次提交。出发城活兵耗粮不减，守城只更新事件边界及版本 |
| M07 | 九个写点注入失败后整笔回滚。真实双 API 通过同参重放、异参冲突、同城位置争用、互攻和同目标出征。丢弃一次 COMMIT 回包后，另一 API 能查询并重放原收据 |

程序版本门槛为 v13。接单开关 march_enabled 默认 0，B 阶段只有独立测试夹具打开。无管理开放入口。出征后到达事件会停在队头，返程事件目前也只形成屏障。真实战斗、返程、缓存和消息恢复从 C 阶段接续。使用旧 v12 程序处理已出现的行军状态会漏掉参与城的边界。

## C 阶段续接

1. M08 在 `marchPrerequisite` 确认两城同一个队头时接入实际结算。持两城原锁，以 arrival_at 分别按旧净产结算，更新伤亡和新净粮，原子写唯一战报及返程事件。无幸存者直接完成。
2. M09 在来源城队列按 return_at 单事务归队，逐项处理库存、生产余数与溢出。重试仍依当前事件状态和唯一行军 ID。
3. M10～M12 验证真实回滚和重启、双方版本、双城缓存失效、Pulsar 重投与 MySQL 扫描补位，并按行军计划的四条守恒式核对。B 阶段的完成状态夹具只证明旧回执可重放，实际战败和归队后要复验。
4. 6 人留 2 派 4 的固定算例中，攻损 1，归队 3，携带 72、实收 62、溢出 10。该组数值已在 A 阶段求得，由 M08、M09 对照真实写入。先保留原始参考值。

## 复验命令

先核对独立实例的端口、UUID 与数据路径，再为复验设置 DSN。这些命令使用运行中的独立测试实例。

```powershell
$env:SLG_TEST_DSN='root@tcp(127.0.0.1:23486)/'
go test -count=1 -v ./services -run '^TestMySQLMarch'
go test -count=1 -v ./controllers -run '^TestMarchRequestBoundary$'
go test -count=1 -v ./internal/baseline -run '^TestMarchTwoAPIs$'
```

## 可复制的接手提示

> 按 docs/handoffs/2026-12-23-march-combat.md 接手。先按 AGENTS.md 核对仓库、分支、HEAD 和本地修改，保留存档、预览库、已有服务及未跟踪文件。行军 M01～M07 已完成，总计 7/16。读分项计划、数据库 v13 和 B 阶段验证记录。获得 C 阶段授权后从 M08 到达与战报开始，使用独立测试实例，每项通过后勾选并同步文档。压测留到上线前，不续跑 E1、不部署、不清理、不提交、不推送。
