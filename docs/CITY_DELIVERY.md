# 四资源经营架构与 Pulsar 延迟消息

玩家点击建造后，API 同步返回订单和完工时间。到期后，Worker 依据 MySQL 中的事件结算。**开工时扣费，完工时改变等级，产量从原定完工秒起生效。** 关闭页面不影响施工。

[系统架构](#系统架构) · [消息分发图例](#消息分发图例) · [延迟消息泳道图](#延迟消息泳道图) · [故障与恢复](#故障与恢复) · [启动与升级](#启动与升级)

## 系统架构

API 与 Worker 使用同一个 Go 模块，可以合并运行或分别启动。图中实线表示常规调用或数据流，虚线表示到期补算路径。蓝色表示 HTTP 请求，绿色表示 Worker，橙色表示可选的 Pulsar，紫色表示持久化数据。

```mermaid
flowchart TB
    UI["浏览器<br/>资源田、村庄、地图"] -->|HTTP| API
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
    class UI,API,Build,Query web
    class Relay,Consumer,Sweep job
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
    W1 --> C1["锁住城市 101 和库存"]
    W2 --> C2["锁住城市 102 和库存"]
    C1 --> D{"501 已完成？"}
    D -->|否，且已到期并排在队头| F["事务提交后 ACK"]
    D -->|是| R["直接 ACK，余额不变"]
    C2 --> G["独立检查并结算 502"]
    classDef route fill:#fff1d5,stroke:#bf7b1a,color:#75400c
    classDef cityA fill:#e5f2ff,stroke:#3677a8,color:#123d60
    classDef cityB fill:#e3f6ee,stroke:#30866c,color:#164d3d
    class T,S route
    class A,A2,W1,C1,D,F,R cityA
    class B,W2,C2,G cityB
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

[Worker](../worker/worker.go) 先订阅，再启动生产者，每个进程有 4 个接收协程。即使消息乱序，消费者也要先锁定本城，按 `due_at → priority → id` 处理已到期的队头。每个事件单独提交，再检查目标事件。单次最多处理 64 个事件。已完成事件的重复通知不会推动下一笔订单。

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
| 通知提前到达或遇到暂时错误 | 请求重投，客户端配置的 NACK 重投延迟为 2 秒 | `due_at`、`retry_after` |
| 消息格式或 Key 不匹配，或事件不存在 | 记录警告并确认无效通知，数据库扫描仍可处理真实事件 | Worker 日志、事件 ID |
| 业务完工失败 | 回滚后单独记录错误并退避 1 秒。连续 3 次失败标记为终止失败，阻塞所属队列，修复后再恢复 | `retry_count`、`last_error`、`status=2` |
| Broker 不可用 | 连接循环失败后等待 5 秒重试，定时扫描和新指令前补算继续运行 | Worker 日志、到期未完成事件 |

[投递器](../services/delivery.go)只在领取待发记录时使用 `SKIP LOCKED`。业务结算始终复查队头，不能跳过正在退避或已终止失败的事件。排查某一笔订单时，按 `world_event.subject_id = game_order.id` 找到建筑完成事件，再用事件 ID 查询完工产生的资源流水。开工扣费流水关联的是 `command_request.id`。

## 并发边界

- 四资源城市写事务先取得世界行共享锁，再独占本城和库存行。库存的 `settled_at` 就是本城逻辑水位。即使收益为零，也必须保存结算时刻。其他城市不更新同一个世界水位。
- 建城和旧规则写入仍独占世界行。世界维护操作与城市写入互斥。世界级队头在本城之前到期时，城市不能越过它。目前只处理建筑完工，行军、交易、跨城与季节事件需另行定义参与方和锁序。
- 当前版本可以独立于 Redis 运行。[下一阶段架构调整](ARCHITECTURE_EVOLUTION.md)将先验证进程内分片队列与 Redis 扫描租约，再按压测结果决定热点锁、缓存和限流的启用范围。库存、订单、幂等结果、事件顺序和投递进度继续以 MySQL 为准。

## 启动与升级

升级已有开发库前先停止旧版 API 和 Worker。旧版创建的四资源订单缺少城市队列编号，不能与新服务混跑。使用同一份代码和同一数据库，先执行一次 `go run . -action migrate`。版本 4 为现有四资源建筑事件补上城市编号，并把待处理事件加入投递队列。保留旧版五资源世界的原有顺序。MySQL DDL 中断后应核对版本和列、索引是否已存在。

每个终端均需设置相同的 `SLG_DSN`。API 终端还需要 `SLG_DEV_TOKEN` 和已经存在的开发玩家编号。以下以玩家 1 为例，首次初始化四资源世界见[试玩说明](MIST_ECONOMY.md)。

| 模式 | 命令 | 行为 |
|---|---|---|
| API | `go run . -action api -player-id 1` | 提供 HTTP，包括新指令前的到期补算 |
| 单独 Worker | `go run . -action worker` | 消费、投递和扫描，无需玩家令牌，不监听 HTTP |
| 本地合并运行 | `go run . -action serve -player-id 1` | 配置文件中的 worker 开关控制是否在进程内运行 Worker |

需要 Pulsar 时在 Worker 终端或合并进程启动前设置环境变量。以下示例假设本机已运行支持延迟消息的 Pulsar Broker。

```powershell
$env:SLG_PULSAR_URL = 'pulsar://127.0.0.1:6650'
$env:SLG_PULSAR_TOPIC = 'persistent://public/default/mist-city-event-v1'
go run . -action worker
```

不同数据库使用独立 Topic。连接需要认证时通过环境变量 `SLG_PULSAR_TOKEN` 注入。部署 Worker 时保持各实例的 Topic 和订阅一致。

## 验证

运行 `scripts/test.ps1 -Integration` 使用隔离的本机 MySQL 临时库。设置 `SLG_TEST_PULSAR_URL=pulsar://127.0.0.1:6650` 可同时启用真实 Broker 测试。测试使用独立随机 Topic，禁用扫描和 HTTP 补算，模拟一笔即将到期的订单并核对完工。测试 Topic 在测试实例中保留，建议使用临时实例。未配置测试 Broker 时该用例会明确跳过。

实测结果见[验证记录](VALIDATION.md)。
