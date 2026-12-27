# 四资源经营架构与 Pulsar 延迟消息

玩家点击建造后，API 同步返回订单和完工时间。到期后，Worker 依据 MySQL 中的事件结算。**开工时扣费，完工时改变等级，产量从原定完工秒起生效。** 关闭页面不影响施工。

[系统架构](#系统架构) · [消息分发图例](#消息分发图例) · [延迟消息泳道图](#延迟消息泳道图) · [故障与恢复](#故障与恢复) · [启动与升级](#启动与升级)

## 当前结算路径 · 2026-12-28

- 扫描、Pulsar 唤醒、API 追赶共用数据库队头。开启 `city_actors` 后，同城任务排队，双城按同一顺序进入两边邮箱。建筑、训练、归队、到达同秒时依次处理。
- [Actor 内存](plans/2026-12-27-march-settlement.md#actor)按数据库代次复用建筑、驻军、订单和无活动行军状态。双城提交后才公开候选。启用 `actor_fencing` 后，MySQL 校验两城归属，Redis 只协调扫描。提交不明或接管时回读。
- Worker 先核对事件并提交，再 ACK。有效唤醒后可按真实队头继续处理至多 8 个到期事件，各自独立提交。S9 同片样本的业务尾延迟约 422 ms，最后 ACK 仍约 6.2 秒。独立战果通知尚未接入。见[验收范围](VALIDATION.md#actor-results)。

## 改造前的消息与扫描样本

2026-12-25 · [HC03 同分片实测](plans/2026-12-25-hc03-results.md)中，20 路围攻与两座无关城同秒到期。交换建造和训练后，同分片任务仍需约 6 秒才可见，异分片约 45 ms。观察到队满与重投，尚未逐条定位延迟原因。

2026-12-26 · [HC04 同机对照](plans/2026-12-26-hc04-results.md)中，深度 32 消除了已测突发的队满退回，同分片无关城约 0.56 秒可见，入队后等待 P95 增至约 0.44 秒。仅保留测试入口，默认深度 8。

[HC05 停机实测](plans/2026-12-26-hc05-results.md)中，发布者退出后另一 Worker 依靠 30 秒补偿扫描，在 59.84 秒内完成交战与归队。原订阅可读回已提交但未确认的事件，即使客户端重投计数为 0。排查时同时核对事件号、状态、领取次数和战报。[HC06](plans/2026-12-26-hc06-results.md)列出热点争用与回退方式。

**[HO01 基线](plans/2026-12-26-ho01-results.md)已通过。** 双 Worker 无 API 的小 ID 组 300 战中有 300 次重复检查。[HO02](plans/2026-12-26-ho02-results.md)五种无写入布局的扫描重复降至零，双 API 下仍有竞争。[HO03 有限让行](plans/2026-12-26-ho03-results.md)降低重复，但无关城建造可见中位慢逾 18%，两档均否决。[HO04 单机复验](plans/2026-12-26-ho04-results.md)通过。两个协调进程在领取后退出，切回本地扫描仍能履约并保留原回执和共享进度。[HO05 单机复测](plans/2026-12-26-ho05-results.md)确认双扫描无 API 写入的重复尝试消除，50 路/秒仍会积压。扫描协调保留默认关闭。[多城攻防热点优化方案](plans/2026-12-26-march-hotspot.md)和[实施清单](plans/2026-12-26-march-hotspot-implementation.md#checks)说明如何区分扫描重叠和指令追赶。HC06 的双扫描组使用本地游标，未启用整页租约。下方建造时序保留基础路径，启用 Actor 时叠加上述归属与邮箱检查。

## 系统架构

**行军到达的特殊处理。** [行军规则](plans/2026-12-23-march-combat.md)以目标城为主城，出发城为参与城。消费、扫描与玩家指令可能同时发现同一事件。Worker 先释放单城探测锁，再按城市 ID 升序取得双城锁，复核两城队头后一次只提交一场战斗。归队单独提交。[双城到达指标](plans/2026-12-25-march-concurrency.md#hc02-metrics)按来源区分探测、重取双锁和确认提交。消息收到数、尝试数与唯一战报数分别核对。现有分片队列与补偿扫描继续使用。[高并发专项](plans/2026-12-25-march-concurrency.md)拟评估合并重复唤醒和按城轮转，尚未启用。即使合并调度，也须逐条按原消息的处理结果确认。

[D4 健康与退出](plans/2026-12-17-d4.md)在业务准入前复查数据库只读状态与版本。API 停止新流量后排空请求。Worker 先停止消息接收与投递领取，当前事务和消息确认限时完成，订阅随后关闭。Broker 中断而扫描可用时报告降级。API 诊断与 Worker 回环监控均提供 /livez、/readyz、/status，退出控制通过独立环境令牌启用。

[D3 数据库配置](plans/2026-12-17-d3.md)由 GORM 与业务 SQL 共用同一连接池。API、Worker、迁移示例分别为 6、12、2 条上限。启动时核对滚动副本最坏总额和 MySQL max_connections，API 有并发准入和请求期限，Worker 的服务操作也有期限。等待超时后保留原请求号重试，数据库仍负责事务原子性。

六条业务路由先经过[请求身份中间件](../controllers/auth.go)。开发模式校验本机令牌。部署模式逐次比对隔离测试名单，再通过 MySQL 检查玩家启用状态。控制器只读取当前请求的玩家编号，服务层按世界成员和城市归属授权。跨 API 重放仍按世界玩家和请求号找回原订单，换令牌不改变订单归属。见 [D1 设计](plans/2026-12-17-d1.md)。

开发模式可以合并运行 API 与 Worker。[D2 发布包](plans/2026-12-17-d2.md)用同一个程序分进程启动三个角色。先执行一次 migrate，再启动 API 和 Worker。入口 Nginx 终止 TLS，将业务请求转发给内网 API。API 不启动后台扫描，写入前仍可按原事务规则补算。Worker 不提供 HTTP。图中实线表示常规调用或数据流，虚线表示到期补算路径。蓝色表示 HTTP 请求，绿色表示 Worker，橙色表示可选的 Pulsar，紫色表示持久化数据。

```mermaid
flowchart TB
    UI["本机试玩页面"] -->|开发模式 HTTP| API
    Client["隔离测试客户端"] -->|HTTPS| Ingress["Nginx"]
    Ingress -->|内网 HTTP| API
    subgraph HTTP["Go API"]
        API["鉴权与请求校验"] --> Build["同步开工 · 幂等检查"]
        API --> Query["查询城市 · 估算库存"]
    end
    subgraph WORK["Go Worker"]
        Relay["投递器 · 领取待发事件"]
        Consumer["消费者 · 校验消息"]
        Sweep["定时扫描"]
    end
    Broker["Pulsar · 延迟投递"]
    Settle["共用结算 · 锁城并复查队头"]
    DB[("MySQL<br/>城市、库存、流水<br/>订单、事件")]
    Migrate["一次性迁移任务"] -->|校验与迁移| DB
    Build -->|开工事务| DB
    Query -->|只读快照| DB
    Build -.->|新指令前补算| Settle
    DB -->|已提交的待发事件| Relay
    Relay -->|指定原定完工时间| Broker
    Broker -->|到期通知| Consumer
    Consumer --> Settle
    Sweep -.->|到期补算| Settle
    Settle -->|每个事件单独提交| DB
    classDef web fill:#e5f2ff,stroke:#3677a8,color:#123d60
    classDef job fill:#e3f6ee,stroke:#30866c,color:#164d3d
    classDef mq fill:#fff1d5,stroke:#bf7b1a,color:#75400c
    classDef data fill:#f0eaff,stroke:#7954aa,color:#462873
    class UI,Client,Ingress,API,Build,Query web
    class Migrate,Relay,Consumer,Sweep job
    class Broker mq
    class DB data
```

[开工服务](../services/building_service.go)在同一事务中提交订单、完成事件、扣款、资源流水和请求幂等结果。投递器等事务提交后才可读取事件，发送期间不占用数据库行锁。[完工处理](../services/event_service.go)由 API 补算、Worker 扫描与消息消费共同调用。这段 Go 逻辑在调用它的进程内执行。

| 运行方式 | 四资源城市何时结算 | 旧版世界队列 |
|---|---|---|
| 默认 MySQL 扫描 | Worker 启动即扫描，随后每秒检查 | 每秒检查 |
| 启用 Pulsar | 到期通知触发，启动时和每 30 秒再扫描一次 | 每秒检查 |

两种模式都会在新建造指令前处理已到期事件。只读查询最多预估到尚未处理的队头时间，并返回 `pending_events=true`。浏览器倒计时结束不会直接修改建筑等级。

## 消息分发图例

以世界 1 的两座城市为例。箭头展示一种可能的分配。同一订阅可以有多个 Worker，具体哪个 Worker 收到某个 Key 由 Broker 分配，消费者变动时可能重新分配。

```mermaid
flowchart TB
    A["城市 101 · 事件 501"] -->|Key 1:101| T
    B["城市 102 · 事件 502"] -->|Key 1:102| T
    A2["事件 501 重投"] -.->|Key 1:101| T
    T["城市完工 Topic"] --> S["Key_Shared 订阅"]
    S -->|1:101| W1["Worker A"]
    S -->|1:102| W2["Worker B"]
    W1 --> Q1["本地按 Key 分片 · 串行处理"]
    W2 --> Q2["本地按 Key 分片 · 串行处理"]
    Q1 --> C1["锁住城市 101 和库存"]
    Q2 --> C2["锁住城市 102 和库存"]
    Q1 -. 队列满 .-> Retry["NACK · 延迟重投"]
    Q2 -. 队列满 .-> Retry
    C1 --> D{"501 已完成？"}
    D -->|否，且已到期并排在队头| F["事务提交后 ACK"]
    D -->|是| R["直接 ACK，余额不变"]
    C2 --> G["独立检查并结算 502"]
    classDef route fill:#fff1d5,stroke:#bf7b1a,color:#75400c
    classDef cityA fill:#e5f2ff,stroke:#3677a8,color:#123d60
    classDef cityB fill:#e3f6ee,stroke:#30866c,color:#164d3d
    class T,S route
    class A,A2,W1,Q1,C1,D,F,R cityA
    class B,W2,Q2,C2,G cityB
```

蓝色和绿色代表两座城市，橙色代表共用的 Topic 和订阅。虚线表示重复投递。不同 Key 也可能落在同一个 Worker 上。

| 标识 | 示例 | 用途 |
|---|---|---|
| Topic | `persistent://public/default/mist-city-event-v1` | 传递四资源建筑和资源田的完工通知 |
| 订阅 | `mist-city-worker-v1` | 多个 Worker 共用的 `Key_Shared` 订阅 |
| 消息 Key | `1:101` | 按世界和城市分发，生产者关闭批量发送 |
| 消息体 | `{"world_id":"1","city_id":"101","event_id":"501"}` | 只携带三个字符串 ID，消费者按 ID 读取数据库 |
| HTTP 请求编号 | `request_id` | 开工重试时返回原订单，同编号换参数会被拒绝 |
| 事件编号 | `world_event.id` | 根据事件状态识别重复完工通知，避免再次结算 |

[Worker](../worker/worker.go) 先订阅，再启动生产者，默认单协程接收并按城市 Key 分片，最多 4 个处理器并发执行。即使消息乱序，消费者也要先锁定本城，按 `due_at → priority → id` 处理已到期的队头。每个事件单独提交，再检查目标事件。单次最多处理 64 个事件。已完成事件的重复通知不会推动下一笔订单。

## 延迟消息泳道图

假设 10:00:00 将农场从 0 级升到 1 级，工期 150 秒。下图按职责划分泳道，投递器和消费者可以处于同一个 Worker 进程。示例展示正常投递，异常分支见下表。

```mermaid
sequenceDiagram
    actor U as 玩家
    participant A as API
    participant D as MySQL
    participant R as 投递器
    participant P as Pulsar
    participant C as 消费者
    Note over U,D: 10:00:00 开工
    U->>A: 升级农场<br/>附请求编号
    A->>D: 锁城、查重<br/>检查队头和余额
    A->>D: 扣费、记流水<br/>写订单、事件和幂等结果
    D-->>A: 提交成功<br/>due_at 为 10:02:30
    A-->>U: 返回订单和完工时间
    Note over D,P: 领取与发送，网络调用期间已释放行锁
    R->>D: 领取事件<br/>设置 30 秒租约
    D-->>R: 提交后返回事件 ID<br/>和原定完工时间
    R->>P: 发送通知<br/>DeliverAt 为 10:02:30
    P-->>R: 确认收到消息
    R->>D: 记录 published_at，清空 publish_after
    Note over D,C: 到期后，示例中消费者于 10:02:32 开始处理
    P->>C: 投递事件 501
    C->>D: 锁定城市，复查事件状态、到期时间和队头
    C->>D: 按旧产率结算到 10:02:30，更新等级和订单
    C->>D: 同事务保存库存、流水和事件完成标记
    D-->>C: 完工事务提交成功
    C-->>P: ACK 确认消费
    U->>A: 刷新村庄
    A->>D: 读取等级、库存<br/>和结算时刻
    D-->>A: 已完工<br/>库存结算到 10:02:30
    A-->>U: 展示 1 级农场<br/>按新产率预估库存
```

**两个确认有不同含义。** Broker 确认收件后，投递器更新发送记录。消费者收到完工事务成功的结果后才确认本次结算。若提交后 ACK 丢失，重投会读到已完成状态。

本例中村庄净粮从每小时 14 增至 18。旧产率只计算到 10:02:30。即便实际处理晚了 2 秒，之后的查询或写入仍按新产率计算这 2 秒。排查时用 `due_at` 看生效时间，用 `processed_at` 看处理时间。

## 故障与恢复

| 触发情况 | 框架如何处理 | 排查字段 |
|---|---|---|
| 开工事务回滚 | 订单、扣款及待发事件一起回滚 | `command_request`、`game_order`、`resource_ledger` |
| 未发送就退出，或发送成功但回写失败 | 30 秒租约到期后可重新领取。用尝试次数防止旧回执覆盖新状态 | `publish_after`、`publish_attempts` |
| 发送失败 | 分别等待 2、4、8、16 秒，之后每次等待 32 秒 | `publish_after`、`published_at` |
| 世界暂停、通知提前、队头退避或暂时错误 | NACK 按重投次数从 2 秒递增到 32 秒。连接错误、死锁、锁超时和取消不消耗业务失败次数 | `due_at`、`retry_after` |
| 消息格式或 Key 不匹配，或事件不存在 | 记录警告并确认无效通知，数据库扫描仍可处理真实事件 | Worker 日志、事件 ID |
| 业务完工失败 | 回滚后单独记录错误并退避 1 秒。连续 3 次失败标记为终止失败，阻塞所属队列，修复后再恢复 | `retry_count`、`last_error`、`status=2` |
| Broker 不可用 | 客户端心跳间隔 4 秒，连接循环失败后等待 5 秒重试，定时扫描和新指令前补算继续运行 | Worker 日志、到期未完成事件 |

[投递器](../services/delivery.go)只在领取待发记录时使用 `SKIP LOCKED`。业务结算始终复查队头，不能跳过正在退避或已终止失败的事件。排查某一笔订单时，按 `world_event.subject_id = game_order.id` 找到建筑完成事件，再用事件 ID 查询完工产生的资源流水。开工扣费流水关联的是 `command_request.id`。

### 终止失败的受控恢复

1. 收到 `terminal event blocks queue` 告警后，按世界、城市、事件和订单编号建处置记录。保留告警时间、操作者、错误、尝试次数、原始事件及订单快照。只有状态转为 2 并提交后才告警。后续通知不能越过这条队头。
2. 对照世界与城市归属、建筑当前等级、订单预期等级、原定完工秒、库存水位和扣费流水，确认没有完工流水。发现部分生效、归属错误或水位已越过完工秒时停止恢复，先核对数据来源。
3. 修复根因并在隔离副本复现和验证。维护窗口内停止受影响的写入与消费，按原锁序重新核实队头、状态 2 和失败次数。由维护人员在同一事务中只将该事件复位为待处理、清零业务失败次数、清除退避，保留事件 ID、顺序、原定时间和历史错误证据。条件有变化则回滚。禁止删除队头、重建订单或二次扣费。
4. 恢复扫描，检查事件、订单、等级、四项流水、余额与下一队头。把修复版本、复位前后值、复核人、时间和对账结果补入处置记录。再次失败即停止本轮人工恢复。

## 并发边界

- 四资源城市写事务先取得世界行共享锁，再独占本城和库存行。库存的 `settled_at` 就是本城逻辑水位。即使收益为零，也必须保存结算时刻。其他城市不更新同一个世界水位。
- 建城和旧规则写入仍独占世界行。世界维护操作与城市写入互斥。世界级队头在本城之前到期时，城市不能越过它。目前只处理建筑完工，行军、交易、跨城与季节事件需另行定义参与方和锁序。
- [Redis 探测与扫描协调](STARTUP_AND_UPGRADE.md#启用与关闭城市扫描协调)各有开关，默认关闭。启用协调时，[城市扫描入口](../worker/coordinator.go)先竞争租约，再检查下一次可执行时间。整页成功后提交共享游标。失租停止派发，Redis 失联时按本地游标分页。库存、订单、幂等结果、事件顺序和投递进度继续以 MySQL 为准。

### Worker 参数与隔离

YAML 参数省略或填 0 时采用下表默认值。启动时校验范围。每个实例的投递、消费和城市扫描并发总数不得超过 10，为旧队列及其他请求各留一个连接。每个进程的池上限为 12，扩容时需按实例数合计。

| 参数 | 默认值 | 行为 |
|---|---|---|
| `publishers` | 1 | 1–4 路，每路空闲时才领取一条，提交租约后发送，回执按尝试号写回 |
| `consumers`、`prefetch` | 4、64 | 同时处理 1–8 条，客户端预取 1–1024 条 |
| `direct_consume` | false | 开启后直接并发接收，关闭时按 Key 串行调度 |
| `shards`、`queue_depth` | 32、8 | 各 1–64。碰撞时共享队列，满时 NACK。停机先停收，最多排空 8 秒，未确认消息交给 Broker |
| `scan_page`、`scan_events`、`scan_workers` | 64、64、2 | 每类扫描单轮 1–1024 队列，每队列 1–64 个事件，城市并行 1–8 路，旧队列单路 |

两类扫描分别用世界和城市编号定位下一页，遇到不足一页或空页后回绕。进程重启从头开始。分页限制返回量，实际检查行数仍需看 MySQL 统计。启用 Pulsar 时的 30 秒是每页扫描间隔，积压多页时完整一轮更长。

每个环境分别配置数据库、Topic、`SLG_PULSAR_SUBSCRIPTION` 和访问凭据。同一环境多个实例使用相同订阅，默认 `mist-city-worker-v1`。只接受持久化 Topic、合法订阅名及与 Key 对应的三个正整数字符串 ID，禁止附加字段与重复字段。生产者关闭普通批量发送，消费者固定使用 Key_Shared。

## 启动与升级

操作步骤统一维护在[启动与升级手册](STARTUP_AND_UPGRADE.md)。可直接查看[本机试玩](STARTUP_AND_UPGRADE.md#快捷启动)、[独立启动 API 与 Worker](STARTUP_AND_UPGRADE.md#启动服务)、[启用 Pulsar](STARTUP_AND_UPGRADE.md#启用-pulsar)或[已有库升级与回退](STARTUP_AND_UPGRADE.md#升级已有数据库)。

当前服务要求迁移 1～16。先停写排空、备份并验证恢复，升级期间禁止新旧写者混跑。完成迁移后，先核对城市归属和旧世界队列，再恢复服务。

## 验证

运行 `scripts/test.ps1 -Integration` 使用隔离的本机 MySQL 临时库。设置 `SLG_TEST_PULSAR_URL=pulsar://127.0.0.1:6650` 可同时启用真实 Broker 测试。测试使用独立随机 Topic，禁用扫描和 HTTP 补算，模拟一笔即将到期的订单并核对完工。测试 Topic 在测试实例中保留，建议使用临时实例。未配置测试 Broker 时该用例会明确跳过。

实测结果见[验证记录](VALIDATION.md)。
