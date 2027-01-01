# 数据库关系图

基线为功能分支 `feat/w07-world-features-integration` 的 `139d744`，迁移版本 **v32**，覆盖 G01～G18 和独立赛季共享倍速、金币发放。表和关键字段以迁移及服务代码为准，已用独立赛季库的 MySQL 8.4.7 元数据核对。 [迁移入口](../settings/db.go) · [字段说明](DATABASE_SCHEMA.md) · [架构学习笔记](LEARN_ARCHITECTURE.md)

图中的连线表示业务代码使用的关联。v3 已移除原始 DDL 的数据库外键，当前独立赛季库实查为 **0 个外键**。关联的世界、城主和规则集由服务校验，表内主键、唯一键和 CHECK 约束继续生效。符号 `||` 为一个，`o|` 为零或一个，`o{` 为零到多个。分图仅标明主要关联列，许多查询还会按 `world_id` 校验双方同属一个世界。 [移除外键的迁移](../migrations/000003_service_relations.up.sql)

## 关系总览

```mermaid
flowchart LR
    Player["player 账号"] --> Member["world_player 世界成员"]
    World["game_world 世界"] --> Member
    World --> Map["map_tile 地块"]
    Member --> City["city 城市"]
    Map --> City
    City --> Stock["city_mist_stock 四资源库存"]
    City --> Order["game_order 建造和训练"]
    City --> March["army_march 行军"]
    City --> Support["援军、调兵、商队"]
    City --> Strategic["mist_strategic_city 战略城"]
    Member --> Alliance["alliance_member 联盟成员资格"]
    Alliance --> Plans["联盟作战计划和求援"]
    Order --> Event["world_event 持久化事件"]
    March --> Event
    Support --> Event
    March --> Report["battle_report 战报"]
    Strategic --> Score["mist_alliance_score 联盟积分"]
```

## 1. 世界、规则配置与城市

```mermaid
erDiagram
    cfg_ruleset ||..o{ game_world : "ruleset_id"
    cfg_ruleset ||..o{ cfg_faction : "ruleset_id"
    cfg_ruleset ||..o{ cfg_building : "ruleset_id"
    cfg_ruleset ||..o{ cfg_troop : "ruleset_id"
    cfg_faction ||..o{ cfg_troop : "faction_id"
    cfg_faction |o..o{ cfg_building : "faction_id"
    cfg_building ||..o{ cfg_building_level : "building_type_id"
    cfg_building ||..o{ cfg_troop : "training_building_type_id"
    player ||..o{ world_player : "player_id"
    game_world ||..o{ world_player : "world_id"
    cfg_faction ||..o{ world_player : "faction_id"
    game_world ||..o{ map_tile : "world_id"
    map_tile ||..o| city : "tile_id"
    world_player ||..o{ city : "world_player_id"
    city ||..o| city_mist_stock : "city_id"
    city ||..o| city_resource : "city_id"
    city ||..o{ city_building : "city_id"
    cfg_building ||..o{ city_building : "building_type_id"
    city ||..o{ city_troop : "city_id"
    cfg_troop ||..o{ city_troop : "troop_type_id"
```

- 账号通过 `world_player.(world_id, player_id)` 加入某个世界。同一成员可拥有首都和分城。占用地块唯一，首都由 `capital_owner_id` 唯一约束。
- `city_mist_stock` 是四资源世界的库存和读取投影，含余额、产率、结算时点、余数及派生状态。旧五资源规则用 `city_resource`。建筑等级与驻军明细分别记录在 `city_building` 和 `city_troop`。
- 读配置时核对已发布规则及阵营。建筑等级依 `(building_type_id, level)` 查配置，驻军依 `(city_id, troop_type_id)` 分兵种。 [城市鉴权与读取](../services/game_service.go) · [城市状态](../services/city_state.go) · [规则配置](../services/mist_catalog.go)

## 2. 指令、订单、事件与资源流水

```mermaid
erDiagram
    world_player ||..o{ command_request : "world_player_id"
    city ||..o{ game_order : "city_id"
    city_building |o..o{ game_order : "building_id"
    cfg_troop |o..o{ game_order : "troop_type_id"
    game_world ||..o{ world_event : "world_id"
    city |o..o{ world_event : "city_id"
    city |o..o{ world_event : "peer_city_id"
    city ||..o{ resource_ledger : "city_id"
    city ||..o| city_actor_material_revision : "city_id"
    city ||..o| city_actor_asset_revision : "city_id"
    city ||..o| city_actor_fence : "city_id"
```

| 字段 | 如何追溯 |
|---|---|
| `command_request.result` | JSON 保存原回执。建造和训练可由回执里的订单 ID 找到 `game_order` |
| `world_event.subject_type, subject_id` | 1 查 `game_order.id`，2 查 `army_march.id`，3 查 `city_reinforcement.id`，4 查 `mist_settlement.id`，5 查 `mist_caravan.id`，6 查 `mist_troop_transfer.id` |
| `world_event.city_id, peer_city_id` | 城市队列及关联城市。0 表示世界范围或没有第二城。队头按 `due_at, priority, id` 排序 |
| `resource_ledger.source_type, source_id` | 1 查 `command_request.id`，2 查 `world_event.id`，3 查初始化的 `city.id` |
| `city_actor_material_revision` 和 `city_actor_asset_revision` | 为建筑、驻军、订单及在途资产状态的内存复用提供修订号 |
| `city_actor_fence` | 开启跨进程防护时保存持有者、世代号和租期 |

例如升级伐木场时，指令回执、施工订单、扣费流水及完工事件一起提交。到期后按事件的主体 ID 读取订单，在同一事务内升级建筑、更新库存并完成订单和事件。 [指令幂等](../services/build_request.go) · [完工处理](../services/event_service.go) · [当前事件约束](../migrations/000031_mist_troop_transfer.up.sql)

## 3. 行军、战报、联盟协防

```mermaid
erDiagram
    world_player ||..o{ army_march : "world_player_id"
    city ||..o{ army_march : "source_city_id"
    city |o..o{ army_march : "target_city_id"
    map_tile ||..o{ army_march : "target_tile_id"
    command_request ||..o| army_march : "command_request_id"
    army_march ||..o{ march_troop : "march_id"
    cfg_troop ||..o{ march_troop : "troop_type_id"
    army_march ||..o| battle_report : "march_id"
    battle_report ||..o{ battle_notification : "report_id"
    world_player ||..o{ battle_notification : "world_player_id"
    game_world ||..o{ alliance : "world_id"
    alliance ||..o{ alliance_member : "alliance_id"
    world_player ||..o| alliance_member : "world_player_id"
    alliance ||..o{ city_reinforcement : "alliance_id"
    city ||..o{ city_reinforcement : "source_city_id 和 target_city_id"
    city_reinforcement |o..o{ battle_report : "reinforcement_id"
    alliance ||..o{ mist_operation_plan : "alliance_id"
    city ||..o{ mist_operation_plan : "target_city_id"
    mist_operation_plan ||..o{ mist_operation_wave : "plan_id"
    world_player ||..o{ mist_operation_wave : "world_player_id"
    army_march |o..o| mist_operation_wave : "march_id"
    alliance ||..o{ mist_defense_request : "alliance_id"
    city ||..o| mist_defense_request : "world_id 和 target_city_id"
    army_march ||..o| mist_defense_request : "march_id"
    command_request ||..o| mist_defense_request : "command_id"
```

- 普通攻击、袭掠、侦察、营地和采集复用行军表。目标地块总是有编号，目标城市只在适用的行军填写。混编明细按兵种保存；战报通过进攻、防守成员和城市保留当时的参与者。提醒按 `(report_id, world_player_id)` 独立记录已读。
- `alliance_member` 保存当前成员资格。全盟同时一支未结清援军，由 `city_reinforcement.active_alliance_id` 唯一约束。援军仍能参与多场战斗，战报通过 `reinforcement_id` 记录实际参战队。
- G16 计划中的波次可以先没有 `march_id`，等玩家确认出兵才关联真实行军。G18 每城一条当前求援，明确关联敌方那一波及发布命令。系统查询现役援军的驻防窗口判断覆盖情况，求援表没有援军队伍 ID。
- 易主时，`city.occupation_report_id` 记录本次占领战报。出征、计划、调兵或求援会按业务保存当时的代次，抵达或响应时复核。有些表会记录 0 或空值表示初始或不适用。 [行军与战报查询](../services/mist_private.go) · [占领与易主](../services/mist_siege_arrival.go) · [作战计划](../services/mist_operation.go) · [求援](../services/mist_defense.go)

## 4. 拓荒、调兵、市场与赛季积分

```mermaid
erDiagram
    world_player ||..o| mist_exploration : "world_player_id"
    city ||..o{ mist_exploration : "city_id"
    map_tile ||..o{ mist_exploration : "tile_id"
    world_player ||..o{ mist_settlement : "world_player_id"
    city ||..o{ mist_settlement : "city_id"
    map_tile ||..o{ mist_settlement : "tile_id"
    city |o..o| mist_settlement : "new_city_id"
    city ||..o{ mist_troop_transfer : "source_city_id 和 target_city_id"
    world_player ||..o{ mist_troop_transfer : "member_id"
    command_request ||..o| mist_troop_transfer : "command_id"
    city ||..o{ mist_market_offer : "seller_city_id"
    city |o..o{ mist_market_offer : "buyer_city_id"
    command_request ||..o| mist_market_offer : "create_command_id"
    command_request |o..o| mist_market_offer : "accept_command_id"
    mist_market_offer |o..o{ mist_caravan : "offer_id"
    command_request ||..o{ mist_caravan : "command_id"
    city ||..o{ mist_caravan : "source_city_id 和 target_city_id"
    game_world ||..o| mist_season : "world_id"
    mist_season ||..o{ mist_strategic_city : "world_id"
    city |o..o| mist_strategic_city : "city_id"
    alliance |o..o{ mist_strategic_city : "beneficiary_alliance_id"
    mist_season ||..o{ mist_alliance_score : "world_id"
    alliance ||..o| mist_alliance_score : "world_id 和 alliance_id"
```

- G08 个人探索进度按成员保存。G11 拓荒成功后 `new_city_id` 指向新建分城，失败有独立返程。G17 调兵抵达后把兵编入目标城既有 `city_troop`，途中失败则保留原队按规则返程。
- G14 自由运输的 `offer_id` 为空。双向换货的两支商队共享成交命令和挂单，靠 `leg` 区分。到货时记录实际收货成员、实收和溢出。
- G13 每个赛季有三个战略城槽位，`city_id` 可以尚未绑定。易主先结清旧联盟的持有时段，再更换当前受益联盟；封榜结果保存于 `mist_season.final_result`。 [探索](../migrations/000022_mist_exploration.up.sql) · [拓荒](../migrations/000025_mist_settlement.up.sql) · [调兵](../services/mist_troop_transfer_event.go) · [市场](../migrations/000028_mist_market.up.sql) · [赛季计分](../services/mist_season_score.go)

## 5. 金币与本地环境

```mermaid
erDiagram
    game_world ||..o{ world_gold_policy : "world_id"
    world_player ||..o| gold_wallet : "world_id 和 world_player_id"
    gold_wallet ||..o{ gold_ledger : "world_id 和 world_player_id"
    world_gold_policy ||..o{ gold_ledger : "world_id 和 policy_revision"
    game_order |o..o| gold_ledger : "order_id 和 gold_ledger_id"
    command_request |o..o| gold_ledger : "消费 request_id"
    game_world ||..o{ gold_backfill : "world_id"
    game_world ||..o| dev_play_clock : "world_id"
```

- 金币由同一世界成员的城市共享。发放流水以 `(world_id, grant_batch, world_player_id)` 去重，补发游标按世界和批次保存。付费完工通过流水上的订单 ID 与订单上的流水 ID 对账。独立赛季的 `mist-season-welcome-v1` 批次发 100 金币。
- `dev_play_clock` 是本地可选表。四个试玩入口使用同一行的 `real_at`、`game_at` 和 `rate`。正式迁移版本由独立的 `schema_migration` 表记录。Redis 与 Pulsar 的数据在各自服务中。 [金币策略](../services/gold_policy.go) · [金币对账](../services/gold_audit.go) · [本地时钟](../scripts/local-play-clock.sql) · [独立赛季启动](STARTUP_AND_UPGRADE.md#season-play)

## 维护约定

每个新功能交付时对照实际迁移与服务读写复查本图。新增或修改表、关联字段、关联约束，或复用事件主体和流水来源时，同步更新对应分图与关联说明；校验口径变化也要纳入。若功能没有数据库关系变化，在验收记录注明已核对。同步更新页首的功能阶段和迁移版本。 [研发约定](../AGENTS.md)
