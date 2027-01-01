# 学习笔记 · 一笔游戏指令如何落账

以 G18 功能分支和 MySQL v32 为准。建议按五节顺序读，每次用一个业务例子复述边界。

## 1. 谁负责什么

```mermaid
flowchart LR
    P[浏览器] --> A[API]
    A --> S[GameService]
    W[Worker] --> S
    S --> M[(MySQL)]
    S -. 进程内城市 Actor .-> C[排队与状态复用]
    W -->|发出唤醒| Q[Pulsar]
    Q -->|投递唤醒| W
    W -. 扫描协调 .-> R[(Redis)]
    A -. 可选城市快照 .-> R2[(独立 Redis)]
```

| 部件 | 职责 |
|---|---|
| API | 校验身份、请求和操作权限。通过 GameService 生成预览、受理指令、读取城市及回执 |
| Worker | 发布到期提醒、消费消息、扫描欠账并处理赛季结账。与 API 调用同一套业务逻辑 |
| MySQL | 保存城市、兵力、资源、事件和回执。决定谁能写、哪条先做、是否已经做过 |
| Pulsar | 携带世界、城市和事件 ID 的唤醒提醒。按世界和城市设消息键，使用 Key_Shared 分发 |
| Redis | 可选的扫描租约协调及城市读取快照。缓存采用独立实例和保护模式，业务结果由 MySQL 提交 |
| 城市 Actor | 进程内按城市管理执行机会，复用已解码状态。启用跨进程防护时，MySQL 的 `city_actor_fence` 检查持有者和世代号 |

`-action serve` 可本机合并跑，`-action api` 和 `-action worker` 分工。DB_ONLY 试玩由 Worker 直接轮询 MySQL。生产式配置可接 Pulsar 以及选配 Redis。 [进程启动](../main.go) · [Worker](../worker/worker.go) · [Redis 城市快照](../services/city_cache.go) · [Actor](../services/city_actor.go) · [Actor 世代检查](../services/city_actor_fence.go)

## 2. 从开工到完工

```mermaid
flowchart TD
    A[玩家确认升级并带原请求号] --> B[API 鉴权并进入城市事务]
    B --> C[检查回执和队头 结算到当前秒]
    C --> D[扣材料 写订单 事件 流水 回执]
    D --> E[MySQL 提交并返回已开工]
    E --> F[消息唤醒或扫描发现到期]
    F --> G[锁城复核队头 按到期秒结算]
    G --> H[升级建筑 切换产率 标记完成]
    H --> I[提交后确认消息]
```

- 预览给条件和预计时间。确认才扣费。在同一次提交里，`game_order` 记施工单，`world_event` 记未来截止点，`resource_ledger` 记扣费，`command_request` 记原命令结果。HTTP 超时后用原请求号查结果或重试。 [路由](../controllers/url.go) · [单城写入口](../services/game_service.go) · [请求号](../services/build_request.go)
- 完工依据事件 `due_at`。例如 11:00 完工，Worker 11:03 才执行，先按旧产率算到 11:00，随后用新等级重建城市状态。11:03 的查询可在这个基础上推算库存。 [完工入口](../services/event_service.go) · [城市状态](../services/city_state.go)

## 3. 单城、双城和同秒顺序

开工、训练完工与回城等走单城事务。四资源城市通常先对世界行加共享锁，再对城市及库存加排他锁。建城或需要全世界一致视图的操作也有世界排他锁路径。双城事务按城市 ID 从小到大拿锁，复查相关队头，失败时整笔回滚。

**看一场攻城。** 出发扣发兵地驻军并记录快照。抵达要同步读取守城是否换主、双方兵力与库存，再写战损、战报、返程及控制权。锁两城可以防止同一批兵被同时扣减。城内事件按到期、优先级、ID 逐笔处理。完工优先级 10，归队常用 30，攻城抵达与分城调兵抵达都是 40。后两者同秒时看事件 ID。援军参加战斗只要时间落在其有效驻防窗口内。

命令幂等以世界、世界成员、请求号定位回执，参数摘要不同则冲突。事件幂等靠锁内复查事件状态与业务单状态。两套检查分别覆盖玩家重试和 Worker 重投。 [行军接单](../services/mist_march_order.go) · [双城锁与队头](../services/mist_march_queue.go) · [攻城与战报](../services/mist_march_completion.go) · [援军参战](../services/mist_reinforcement_battle.go)

## 4. 离线时资源如何增长

`city_mist_stock` 保存 `settled_at` 时的整数微单位余额，另有各资源产率、仓容及除以 3600 留下的余数。每次查询可从同一基准推算，写事务才推进持久化水位。由每小时 12 木变到 18 木，先按旧率算 10 分钟得 2 木，再按新率算 10 分钟得 3 木。仓满时超出部分作废。

Actor 持有的城市内存可复用建筑效果、军队和在途资产的解码结果。拿锁读数据库后比对身份、规则版本及相关修订号，再选择复用或重读。提交后的状态才能留给下一次写入。切城易主、版本变化或进程重启时，可从持久化数据重建。可选 Redis 城市快照有独立作用域和版本检查，GUARDED 模式在 SQL 提交前使受影响的城市快照失效。 [资源推算](../models/mist.go) · [投影复用](../internal/citystate/projection_memory.go) · [资产版本](../internal/citystate/asset_memory.go) · [提交与缓存](../services/city_cache.go)

## 5. 丢消息或进程崩溃后

| 故障点 | 后续如何推进 |
|---|---|
| API 提交前退出 | MySQL 回滚。重试原请求号，按最新条件受理 |
| API 提交后响应丢失 | 重试查原回执，材料只扣一次 |
| Worker 领到发布任务后退出 | `publish_after` 的领取窗口到期可再领。发送后尚未记回执也可重投 |
| 结算提交后，Worker 在 ACK 前退出 | Pulsar 可能重投。MySQL 发现事件已完成，确认消息即可 |
| Pulsar 暂时不可用 | 按 MySQL 到期队头扫描推进。补偿与消息处理共享排序和事务 |
| 队头反复失败 | 按失败状态和重试时点处理。查看 `world_event` 的错误、状态及关联单据，修复后按原顺序恢复 |

发布任务可用 `SKIP LOCKED` 并行领取。结算必须重看队头。`city_actor_fence` 只在启用时控制跨进程写入资格，和 Redis 的扫描租约各司其职。 [发布与唤醒](../services/delivery.go) · [ACK/NACK](../worker/protocol.go) · [扫描补偿](../services/scanner.go) · [扫描租约](../worker/lease.go)
