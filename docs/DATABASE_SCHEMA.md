# 数据库表与字段说明

查看当前开发分支的整体关联、事件主体映射及 G18 求援关系，请打开 [数据库关系图](DATABASE_RELATIONSHIPS.md)。

基础字段字典对应迁移 1～19。v19 有 31 张业务与协调表，另有 `schema_migration`，合计 32 张表。迁移 9～10 扩展、回填并校验城市状态，迁移 11 增加世界的城市缓存绑定。金币付款沿用迁移 6～8 的表和约束。[第 8 版](../migrations/000008_gold_completion.up.sql)保留原定完工时间，新增提前完工消费凭证。第 7 版增加金币钱包、流水和补发进度。第 6 版新增世界金币策略历史，默认无记录，发放与消费均关闭。第 5 版只补充或纠正 MySQL COMMENT，不调整业务数据、类型、默认值、索引、约束或游戏规则。历史迁移及原始交接 DDL 保留。使用 [启动与升级手册](STARTUP_AND_UPGRADE.md) 执行迁移。

[训练与驻军 v12 差异](#training-proposal)已在独立实例验收。当前开发程序要求 [v32](../migrations/000032_mist_defense_request.up.sql)，`mist_defense_request` 以世界与目标城为主键，关联原波次、占领代次和发布命令。求援失效由当前城主、联盟关系与原行军状态判断。 [G18 验收](VALIDATION.md#g18) · [行军 v13 差异](#march-proposal)

### v31 首都调兵

`mist_troop_transfer` 保存原成员、两城 ID、目标占领战报号、编制快照、队伍粮耗、时刻与状态。每个命令 ID 唯一，未结清队伍按世界及原成员唯一。首都粮耗查询按世界与派出城定位未结清记录。双城到达事件为类型 11、主体 6、优先级 40。首都单城归队事件为类型 12、主体 6、优先级 30，仅折返时写入。[G17 验收](VALIDATION.md#g17)

### v30 联盟作战计划

- `mist_operation_plan` 保存联盟、发起者、目标城及占领版本。
- `mist_operation_wave` 每计划每成员一行，保存方式、计划抵达时间和唯一的正式行军关联。
- `city_reinforcement.target_occupation_report_id` 可空。旧首都单保留空值，G16.3 用于识别战略城易主。

### v26 攻城占领

- `city.occupation_report_id` 记录最近一次成功攻占城池的战报，原有城池默认 0。城池身份和地块保持原编号。
- `army_march.return_city_id` 记录因失城改回的原主首都，原出发城仍用于历史核账。改道队伍从旧出发城的活动投影和军粮中移除。`no_battle_reason` 记录无交战撤回原因。行军条款保留任务和目标易主记录。
- 攻城复用攻击行军类型 1、抵达事件 3、归队事件 4 和普通战报类型。按参与者快照授权。训练订单状态 2 表示未完训练因失城终止。
- 迁移重新计算仍指向已完成拓荒事件的首都队头。历史战报、正常在途队伍、余额和资源水位保持原值。v25 迁移保留性及故障测试见 [G12 实测](VALIDATION.md#g12)。

### v25 拓荒与分城

`mist_settlement` 持久化首都、成员、目标地块、在途货物、时间及结果。生成列唯一索引限制每名世界玩家同时一支未结清拓荒队。指令类型 10 保存发队回执。事件主体类型 4，抵达类型 7、优先级 40，归队类型 8、优先级 30。沿用城市地块唯一约束，抵达成功时写 `city.is_capital=0` 和本城初始库存。没有历史数据回填或新增外键。[迁移与恢复实测](VALIDATION.md#g11)

### v24 联盟与援军

`alliance` 增加一个可空邀请对象，沿用 `alliance_member` 的世界玩家唯一约束。`city_reinforcement` 保存双方首都、兵种、初始及剩余人数和时刻，生成列的唯一索引限定全盟一个未结清队伍。派出城以该队初始人数和单兵耗粮计算固定成本，归队时取消这笔成本并还回幸存兵。`battle_report.reinforcement_id` 索引援军的参战快照。

指令类型 8 用于联盟，类型 9 用于援军。援军归队用事件类型 6、主体类型 3、优先级 30。预留两城队列，提前撤回只重排同一事件。迁移没有新增外键。执行 v24 前停用旧 API 和 Worker，备份后在独立库验证。如遇已部分执行的 DDL，先检查实际表与约束及迁移版本记录，再按备份恢复或核对剩余语句。[G10 验证](VALIDATION.md#g10)

### v23 城市治理

`city_mist_stock` 新增方针代码、生效时间、方针版本。旧城默认 `none`、空时间和版本 0。成功切换的版本采用 `command_request.id`，指令类型 7，资源流水关联该指令。方针、有效产率和库存水位同事务更新。金币流水原因 4 关联同一请求号及消费城市，`order_id` 为空。沿用原钱包和请求号唯一约束。SQL 迁移与旧存档验证见 [G09 实测](VALIDATION.md#g09)。

### v22 雾海探索

`mist_exploration` 用 `(world_id, world_player_id)` 唯一键约束每人每世界一次。保存出发首都、目标地块、出发及发现时刻、发现类型、木粮条款及最终选择结果。`command_request.command_type` 5 为探索出发，6 为探索选择。回收选择的生产流水为来源 1、原因 1、行号 1。补给奖励流水为来源 1、原因 6、行号 2，共用同一请求记录 ID。到期只改变读取时可见内容，`world_event` 不新增类型。[迁移与验收](VALIDATION.md#g08)

## 通用约定

- 全部业务时间使用 UTC。原定时间为整秒，投递、重试和审计记录可到毫秒。processed_at 是事务中的实际处理时刻，数据库事务真正提交发生在它之后。
- 1 资源单位等于 1,000,000 微单位。旧规则 city_resource 的产率单位为微单位每秒。四资源产率和仓容根据已生效建筑计算，库存小数余数另存 carry 字段，分母为 3600。
- BIGINT 编号及资源数在 HTTP JSON 中使用字符串。账号 player.id、成员 world_player.id 和城市 city.id 各自独立。
- 已发布规则配置存 MySQL。首次发布 mist-economy-v1 才校验 CSV 并入库，日常重启不重灌数值。dev-economy-v1 保留原五资源。
- 下表关联由服务校验。唯一键和 CHECK 约束保留，迁移 3 已移除数据库外键。联盟、行军、援军和求援的当前关系见 [数据库关系图](DATABASE_RELATIONSHIPS.md)。

## 业务链路与排查

下单成功时 command_request、game_order、扣费 resource_ledger 与 world_event 原子提交。事件到期后，每个事件独立事务更新库存、资源流水、建筑等级、订单与事件完成状态。重复请求返回原响应，重复通知不推动下一单。

| 关键字段 | 如何理解 |
|---|---|
| world_event.city_id | 0 表示旧世界队列或世界作用范围，正数表示四资源城市队列。队头依 due_at、priority、id 排序 |
| publish_after / publish_attempts | 事件待发时填可领取时间，领取后写未来 30 秒并递增尝试号。失败时写入下次投递时间。尝试号用于回执条件校验 |
| published_at | Broker 发送成功并回写的时间。消费未必完成，不能据此判定已升级 |
| retry_after / retry_count | 业务结算退避和确定性失败计数，不能用于跳过队头。暂时连接和锁错误不耗业务次数 |
| world_event.status | 2 是终止失败，原队列停止推进。城市前面的世界队头也会阻塞城市。邻城自己的队列可继续 |
| due_at / game_order.finish_at | 固定的原定生效时间。停机、重投和慢消费均不改写它们 |
| processed_at / completed_at | 前者是实际处理时刻，后者是订单逻辑生效时刻。自然完工等于 finish_at，金币完工等于已核验的消费秒 |
| resource_ledger.source_id | source_type 为 1 时指向 command_request.id，为 2 时指向 world_event.id，为 3 时指向 city.id |
| city_mist_stock.settled_at | 四资源城市水位，按实际生效秒分段结算，不能回退 |

## 表索引

| 表 | 用途 | 当前范围 |
|---|---|---|
| [alliance](#alliance) | 联盟 | v24 起支持两人联盟 |
| [alliance_member](#alliance_member) | 联盟成员 | 当前成员资格 |
| [army_march](#army_march) | 行军 | [v13](#march-proposal) 去程、返程及完成 |
| [battle_report](#battle_report) | 战报 | [v13](#march-proposal) 每场唯一，[参与方查询已通过](VALIDATION.md#m14) |
| [battle_notification](#battle-notification) | 站内战果提醒 | v17，接收方独立已读 |
| [cfg_building](#cfg_building) | 建筑类型 | 当前使用 |
| [cfg_building_level](#cfg_building_level) | 建筑等级配置 | 当前使用 |
| [cfg_faction](#cfg_faction) | 阵营 | 当前使用 |
| [cfg_ruleset](#cfg_ruleset) | 规则集 | 当前使用 |
| [cfg_troop](#cfg_troop) | 兵种配置 | 四资源规则的两阵营步兵和轻骑 |
| [city](#city) | 城市 | 当前使用 |
| [city_actor_material_revision](#actor-schema) | 建筑与配置代次 | v14，控制建筑资料复用 |
| [city_actor_asset_revision](#actor-schema) | 驻军、订单和行军代次 | v15，控制动态资产复用 |
| [city_actor_fence](#actor-schema) | 城市归属 | v16，校验持有者、代次与租期 |
| [city_building](#city_building) | 建筑实例 | 当前使用 |
| [city_mist_stock](#city_mist_stock) | 四资源库存 | 当前使用 |
| [city_resource](#city_resource) | 旧版五资源库存 | 当前使用 |
| [city_troop](#city_troop) | 城市驻军 | 按兵种记录训练完工后的可用数量 |
| [command_request](#command_request) | 幂等请求 | 当前使用 |
| [game_order](#game_order) | 生产订单 | 当前使用 |
| [game_world](#game_world) | 游戏世界 | 当前使用 |
| [gold_backfill](#gold_backfill) | 补发进度 | 当前使用 |
| [gold_ledger](#gold_ledger) | 金币收支流水 | 世界策略控制发放与消费 |
| [gold_wallet](#gold_wallet) | 领主金币余额 | 当前使用 |
| [map_tile](#map_tile) | 世界地块 | 当前使用 |
| [march_troop](#march_troop) | 行军兵力 | [v13](#march-proposal) 初始兵数与在途存活数 |
| [player](#player) | 玩家账号 | 当前使用 |
| [resource_ledger](#resource_ledger) | 资源流水 | 当前使用 |
| [schema_migration](#schema_migration) | 数据库迁移 | 当前使用 |
| [world_event](#world_event) | 持久化事件 | 当前使用 |
| [world_gold_policy](#world_gold_policy) | 世界金币策略 | 当前使用 |
| [world_player](#world_player) | 世界成员 | 当前使用 |

## alliance

联盟。v24 起启用，`invited_member_id` 可记录候选成员。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 联盟主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `name` | `varchar(64)` | 否 | — | 联盟名称 |
| `tag` | `varchar(16)` | 否 | — | 同世界内唯一联盟简称 |
| `leader_id` | `bigint unsigned` | 否 | — | 盟主世界成员编号，关联 world_player.id |
| `description` | `varchar(1024)` | 否 | `''` | 说明文字 |
| `status` | `tinyint unsigned` | 否 | `1` | 1有效 2解散 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |

## alliance_member

当前联盟成员资格。离盟时删除成员关系，历史作战记录仍保留。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `alliance_id` | `bigint unsigned` | 否 | — | 联盟编号，关联 alliance.id |
| `world_player_id` | `bigint unsigned` | 否 | — | 世界成员编号，关联 world_player.id |
| `role` | `tinyint unsigned` | 否 | — | 1盟主 2官员 3普通成员 |
| `joined_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 加入时间，UTC，毫秒 |

## army_march

行军。以下为基础字段，现行约束及增量列见[行军 v13](#march-proposal)。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 行军主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `world_player_id` | `bigint unsigned` | 否 | — | 世界成员编号，关联 world_player.id |
| `source_city_id` | `bigint unsigned` | 否 | — | 出发城市编号，关联 city.id |
| `target_tile_id` | `bigint unsigned` | 否 | — | 目标地块编号，关联 map_tile.id |
| `target_city_id` | `bigint unsigned` | 是 | — | 目的地已有城镇时填写 |
| `march_type` | `tinyint unsigned` | 否 | — | 1攻击 2掠夺 3侦察 4建城 |
| `status` | `tinyint unsigned` | 否 | `0` | 0出征 1返回中 2完成 |
| `departure_at` | `datetime` | 否 | — | 逻辑出发时间，UTC整秒 |
| `arrival_at` | `datetime` | 否 | — | 逻辑到达时间，UTC整秒 |
| `return_at` | `datetime` | 是 | — | 逻辑返程到达时间，UTC整秒 |
| `completed_at` | `datetime` | 是 | — | 行军逻辑完成时间，UTC整秒 |
| `loot_wood` | `bigint unsigned` | 否 | `0` | 行军途中木材战利品，微单位，返程入库前保存在此 |
| `loot_stone` | `bigint unsigned` | 否 | `0` | 行军途中石料战利品，微单位，返程入库前保存在此 |
| `loot_iron` | `bigint unsigned` | 否 | `0` | 行军途中铁矿战利品，微单位，返程入库前保存在此 |
| `loot_food` | `bigint unsigned` | 否 | `0` | 行军途中粮食战利品，微单位，返程入库前保存在此 |
| `loot_crystal` | `bigint unsigned` | 否 | `0` | 行军途中魔晶战利品，微单位，返程入库前保存在此 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |

## battle_report

战报。以下为基础字段，现行约束及增量列见[行军 v13](#march-proposal)。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 战报主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `march_id` | `bigint unsigned` | 否 | — | 行军编号，关联 army_march.id |
| `ruleset_id` | `bigint unsigned` | 否 | — | 所属规则集编号，关联 cfg_ruleset.id |
| `attacker_id` | `bigint unsigned` | 否 | — | 世界玩家ID |
| `defender_id` | `bigint unsigned` | 否 | — | 世界玩家ID |
| `attacker_city_id` | `bigint unsigned` | 否 | — | 进攻城市编号 |
| `defender_city_id` | `bigint unsigned` | 否 | — | 防守城市编号 |
| `report_type` | `tinyint unsigned` | 否 | — | 1攻击 2掠夺 3侦察 |
| `result` | `tinyint unsigned` | 否 | — | 1进攻方胜 2防守方胜 3平局 4侦察成功 5侦察失败 |
| `attacker_snapshot` | `json` | 否 | — | 进攻方结算时快照 JSON |
| `defender_snapshot` | `json` | 否 | — | 防守方结算时快照 JSON |
| `casualties` | `json` | 否 | — | 双方战损快照 JSON |
| `loot` | `json` | 否 | — | 战利品快照 JSON |
| `combat_log` | `json` | 否 | — | 确定性战斗回放数据，不存视频 |
| `random_seed` | `bigint unsigned` | 否 | — | 若算法含随机，则按此种子复现 |
| `battle_at` | `datetime` | 否 | — | 逻辑到达时间 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |

## cfg_building

建筑类型。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 建筑类型主键，自增 |
| `ruleset_id` | `bigint unsigned` | 否 | — | 所属规则集编号，关联 cfg_ruleset.id |
| `faction_id` | `bigint unsigned` | 是 | — | NULL代表公共建筑 |
| `code` | `varchar(32)` | 否 | — | 类型代码，在所属规则集中唯一 |
| `name` | `varchar(64)` | 否 | — | 建筑类型名称 |
| `max_level` | `smallint unsigned` | 否 | — | 可升级的最高等级 |
| `requirements` | `json` | 否 | — | 前置建筑与等级，应用层校验 |
| `asset_key` | `varchar(128)` | 否 | `''` | 美术资源逻辑键 |

## cfg_building_level

建筑等级配置。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `building_type_id` | `bigint unsigned` | 否 | — | 建筑类型编号，关联 cfg_building.id |
| `level` | `smallint unsigned` | 否 | — | 已生效等级 |
| `cost` | `json` | 否 | — | 目标等级成本JSON，按规则集为五资源或四资源，整数微单位 |
| `duration_seconds` | `int unsigned` | 否 | — | 基础工期秒数，四资源按主楼等级工期另见effects |
| `effects` | `json` | 否 | — | 目标等级效果JSON，旧规则为绝对产率容量，四资源为人口数值及主楼工期数组 |

## cfg_faction

阵营。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 阵营主键，自增 |
| `ruleset_id` | `bigint unsigned` | 否 | — | 所属规则集编号，关联 cfg_ruleset.id |
| `code` | `varchar(32)` | 否 | — | 类型代码，在所属规则集中唯一 |
| `name` | `varchar(64)` | 否 | — | 阵营名称 |
| `description` | `varchar(512)` | 否 | `''` | 说明文字 |
| `asset_key` | `varchar(128)` | 否 | `''` | 美术资源逻辑键，非文件内容 |

## cfg_ruleset

规则集。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 规则集主键，自增 |
| `code` | `varchar(64)` | 否 | — | 规则集唯一代码，旧版dev-economy-v1或四资源mist-economy-v1 |
| `name` | `varchar(128)` | 否 | — | 规则集名称 |
| `status` | `tinyint unsigned` | 否 | `0` | 0草稿 1已发布 2已归档 |
| `combat_formula_version` | `varchar(64)` | 否 | — | 战斗引擎算法版本 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |
| `published_at` | `datetime(3)` | 是 | — | 发布生效时间，UTC，毫秒 |

## cfg_troop

兵种配置。新四资源规则发布两种基础步兵，军粮新增字段见文末 v12 差异。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 兵种配置主键，自增 |
| `ruleset_id` | `bigint unsigned` | 否 | — | 所属规则集编号，关联 cfg_ruleset.id |
| `faction_id` | `bigint unsigned` | 否 | — | 阵营编号，关联 cfg_faction.id |
| `code` | `varchar(32)` | 否 | — | 类型代码，在所属规则集中唯一 |
| `name` | `varchar(64)` | 否 | — | 兵种配置名称 |
| `unit_class` | `tinyint unsigned` | 否 | — | 1步兵 2远程 3骑兵 4法师 5攻城 6拓荒 |
| `attack` | `int unsigned` | 否 | — | 单位攻击数值 |
| `defense` | `int unsigned` | 否 | — | 单位防御数值 |
| `speed_tiles_per_hour` | `decimal(10,3)` | 否 | — | 每小时移动格数 |
| `carry_capacity` | `bigint unsigned` | 否 | — | 微单位 |
| `cost` | `json` | 否 | — | 单个单位的五类资源成本，微单位整数 |
| `train_seconds` | `int unsigned` | 否 | — | 单个单位基础训练时长，秒 |
| `training_building_type_id` | `bigint unsigned` | 否 | — | 训练设施类型编号，服务校验所属规则与阵营 |
| `requirements` | `json` | 否 | — | 前置条件 JSON，由服务层校验 |
| `asset_key` | `varchar(128)` | 否 | `''` | 美术资源逻辑键 |

## city

城市。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 城市主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `world_player_id` | `bigint unsigned` | 否 | — | 世界成员编号，关联 world_player.id |
| `tile_id` | `bigint unsigned` | 否 | — | 所在地图地块编号，关联 map_tile.id |
| `name` | `varchar(64)` | 否 | — | 城市名称 |
| `is_capital` | `tinyint(1)` | 否 | `0` | 是否首都，0否1是 |
| `capital_owner_id` | `bigint unsigned` | 是 | 生成列 | 首都归属生成列，首都取世界成员编号，否则为NULL |
| `status` | `tinyint unsigned` | 否 | `1` | 1正常 2冻结；MVP不销毁城镇 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |
| `updated_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录最近更新时间，UTC，毫秒 |

## city_building

建筑实例。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 建筑实例主键，自增 |
| `city_id` | `bigint unsigned` | 否 | — | 城市编号，关联 city.id |
| `building_type_id` | `bigint unsigned` | 否 | — | 建筑类型编号，关联 cfg_building.id |
| `slot_no` | `smallint unsigned` | 否 | — | 城市内固定田位或建筑槽位编号 |
| `level` | `smallint unsigned` | 否 | `0` | 0未建成，1以上为已生效等级 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |
| `updated_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录最近更新时间，UTC，毫秒 |
| `instance_no` | `smallint unsigned` | 否 | `0` | 同类型实例编号，旧规则为0，四资源为槽位编号 |

## city_mist_stock

四资源库存。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `city_id` | `bigint unsigned` | 否 | — | 城市编号，关联 city.id |
| `wood` | `bigint unsigned` | 否 | — | 木材库存余额，整数微单位 |
| `clay` | `bigint unsigned` | 否 | — | 黏土库存余额，整数微单位 |
| `iron` | `bigint unsigned` | 否 | — | 铁矿库存余额，整数微单位 |
| `crop` | `bigint unsigned` | 否 | — | 粮食库存余额，整数微单位 |
| `wood_carry` | `smallint unsigned` | 否 | `0` | 木材产出余数，单位为1/3600微单位，范围0至3599 |
| `clay_carry` | `smallint unsigned` | 否 | `0` | 黏土产出余数，单位为1/3600微单位，范围0至3599 |
| `iron_carry` | `smallint unsigned` | 否 | `0` | 铁矿产出余数，单位为1/3600微单位，范围0至3599 |
| `crop_carry` | `smallint unsigned` | 否 | `0` | 粮食产出余数，单位为1/3600微单位，范围0至3599 |
| `settled_at` | `datetime` | 否 | — | 四资源库存逻辑结算水位，UTC整秒，只能前进 |

迁移 9～10 新增以下字段。业务写入在同一事务更新库存与城市状态，报价读取 MySQL。

| 字段 | MySQL 类型 | 可空 | 说明 |
|---|---|---|---|
| `world_id`、`world_player_id`、`player_id`、`faction_id`、`ruleset_id` | bigint unsigned | 否 | 已验证的世界、成员、账号、阵营和规则集 |
| `ruleset_published_at` | datetime(3) | 否 | UTC 规则发布时刻 |
| `wood_rate`、`clay_rate`、`iron_rate`、`crop_rate` | bigint | 否 | 每小时各资源净产率，微单位 |
| `population`、`base_crop` | bigint unsigned | 否 | 人口与每小时基础粮产 |
| `warehouse_capacity`、`granary_capacity` | bigint unsigned | 否 | 仓容与粮容，微单位 |
| `buildings` | json | 否 | 按槽位排序的建筑快照 |
| `read_rev` | bigint unsigned | 否 | 城市业务版本，随可见变更递增 |
| `active_order` | json | 是 | 当前在建订单，空队列为 NULL |
| `next_event_at` | datetime | 是 | 本城队头原定到期秒 |

## city_resource

旧版五资源库存。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `city_id` | `bigint unsigned` | 否 | — | 城市编号，关联 city.id |
| `wood` | `bigint unsigned` | 否 | `0` | 木材库存余额，整数微单位 |
| `stone` | `bigint unsigned` | 否 | `0` | 石料库存余额，整数微单位 |
| `iron` | `bigint unsigned` | 否 | `0` | 铁矿库存余额，整数微单位 |
| `food` | `bigint unsigned` | 否 | `0` | 粮食库存余额，整数微单位 |
| `crystal` | `bigint unsigned` | 否 | `0` | 魔晶库存余额，整数微单位 |
| `wood_rate` | `bigint unsigned` | 否 | `0` | 木材产率，旧规则整数微单位每秒 |
| `stone_rate` | `bigint unsigned` | 否 | `0` | 石料产率，旧规则整数微单位每秒 |
| `iron_rate` | `bigint unsigned` | 否 | `0` | 铁矿产率，旧规则整数微单位每秒 |
| `food_rate` | `bigint unsigned` | 否 | `0` | 粮食产率，旧规则整数微单位每秒 |
| `crystal_rate` | `bigint unsigned` | 否 | `0` | 魔晶产率，旧规则整数微单位每秒 |
| `warehouse_capacity` | `bigint unsigned` | 否 | — | 木材、石料、铁矿分别适用此单项上限 |
| `granary_capacity` | `bigint unsigned` | 否 | — | 粮仓容量，微单位 |
| `crystal_capacity` | `bigint unsigned` | 否 | — | 魔晶容量，微单位 |
| `settled_at` | `datetime` | 否 | — | 旧版五资源上次持久化逻辑结算时间，UTC整秒 |

## city_troop

城市驻军。训练完工事务按兵种安全累加，和订单、事件及城市投影原子提交。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `city_id` | `bigint unsigned` | 否 | — | 城市编号，关联 city.id |
| `troop_type_id` | `bigint unsigned` | 否 | — | 兵种编号，关联 cfg_troop.id |
| `quantity` | `bigint unsigned` | 否 | `0` | 城镇可用驻军，不包含已派出部队 |
| `updated_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录最近更新时间，UTC，毫秒 |

## command_request

幂等请求。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 幂等请求主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `world_player_id` | `bigint unsigned` | 否 | — | 世界成员编号，关联 world_player.id |
| `request_id` | `varchar(64)` | 否 | — | 客户端幂等编号，1至64个可见ASCII字符，区分大小写 |
| `command_type` | `smallint unsigned` | 否 | — | 1 为建筑建造或升级，2 为金币立即完工，3 为训练 |
| `payload_hash` | `char(64)` | 否 | — | 建造沿用既有摘要，付款摘要绑定操作、世界、城市、原订单、报价版本、确认价格及确认余额 |
| `effective_at` | `datetime` | 否 | — | 指令游戏逻辑时间 |
| `result` | `json` | 否 | — | 同业务状态原子提交的成功快照。付款回执含原订单、扣款流水、扣款后余额和生效秒。业务拒绝及临时失败不落回执 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |

## game_order

生产订单。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 生产订单主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `city_id` | `bigint unsigned` | 否 | — | 城市编号，关联 city.id |
| `queue_type` | `tinyint unsigned` | 否 | — | 1建筑队列 2训练队列 |
| `order_type` | `tinyint unsigned` | 否 | — | 1建造 2升级 3训练 |
| `building_id` | `bigint unsigned` | 是 | — | 建造/升级目标实例 |
| `troop_type_id` | `bigint unsigned` | 是 | — | 训练兵种 |
| `expected_level` | `smallint unsigned` | 是 | — | 建筑完成前预期等级 |
| `target_level` | `smallint unsigned` | 是 | — | 订单完成后应生效的建筑等级 |
| `quantity` | `bigint unsigned` | 是 | — | 训练数量，一次性在批次完成后入库 |
| `cost_snapshot` | `json` | 否 | — | 下单已扣费用快照JSON，按规则集为五资源或四资源，整数微单位 |
| `status` | `tinyint unsigned` | 否 | `0` | 0待完成（由start_at区分排队与执行中） 1完成 |
| `start_at` | `datetime` | 否 | — | 业务开始时间，UTC整秒 |
| `finish_at` | `datetime` | 否 | — | 下单时固定的原定完工时间，UTC整秒 |
| `completed_at` | `datetime` | 是 | — | 逻辑生效秒。在建时为空，自然完工等于 finish_at，提前完工满足 start_at ≤ completed_at < finish_at |
| `gold_ledger_id` | `bigint unsigned` | 是 | NULL | 仅提前完工关联 gold_ledger.id。非空时唯一，服务复核世界、城市、成员、订单、金额、策略、消费时间和请求回执 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |

## game_world

游戏世界。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 游戏世界主键，自增 |
| `ruleset_id` | `bigint unsigned` | 否 | — | 所属规则集编号，关联 cfg_ruleset.id |
| `name` | `varchar(64)` | 否 | — | 游戏世界名称 |
| `map_width` | `smallint unsigned` | 否 | `128` | 地图横向格数 |
| `map_height` | `smallint unsigned` | 否 | `128` | 地图纵向格数 |
| `map_seed` | `bigint` | 否 | `0` | 确定性地图生成种子 |
| `speed_multiplier` | `decimal(6,2)` | 否 | `1.00` | 世界速度参数，当前运行仅支持 1.00 |
| `status` | `tinyint unsigned` | 否 | `0` | 0筹备 1运行 2维护暂停 3结束 |
| `start_at` | `datetime` | 否 | — | 世界开始时间，UTC整秒 |
| `end_at` | `datetime` | 是 | — | 世界结束时间，UTC整秒，NULL表示未设置 |
| `processed_through_at` | `datetime` | 是 | — | 旧规则世界队列逻辑水位，四资源单城水位见库存settled_at |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |

迁移 11 新增 `cache_mode`（默认 `DB_ONLY`）、`cache_gen`、`redis_run_id`、`identity_revision`、`cache_binding`，用于保存城市缓存一代的配置和绑定。它们与世界金币策略独立。

## gold_wallet

[迁移 7](../migrations/000007_gold_wallet.up.sql) 新增。世界和成员构成联合主键，首次入账才创建钱包。金币按整数枚计，与城市资源库存及生产余数分开。读取权限来自登录身份和世界成员归属。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `world_id` | `bigint unsigned` | 否 | — | 世界编号 |
| `world_player_id` | `bigint unsigned` | 否 | — | 同世界成员，名下城市共享 |
| `balance` | `bigint` | 否 | `0` | 非负金币余额，等于成员流水变动之和 |

## gold_ledger

仅追加成功变动。按世界、批次、成员唯一发放。消费使用两组唯一约束，分别为世界加订单，以及世界加成员和请求编号。按世界、成员和流水号核对每笔前后余额，业务层校验归属与策略版本。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 自增业务编号，独立于四资源流水 |
| `world_id` | `bigint unsigned` | 否 | — | 业务世界 |
| `world_player_id` | `bigint unsigned` | 否 | — | 钱包所属成员 |
| `policy_revision` | `bigint unsigned` | 否 | — | 实际生效的 world_gold_policy 版本 |
| `reason` | `tinyint unsigned` | 否 | — | 1 建城赠送，2 补发，3 立即完工消费 |
| `grant_batch` | `varchar(48)` | 是 | NULL | 发放必填，当前为 mist-welcome-v1，消费为空 |
| `city_id` | `bigint unsigned` | 否 | — | 发放时的首都或消费城市 |
| `order_id` | `bigint unsigned` | 是 | NULL | 消费关联的原订单，发放为空 |
| `request_id` | `varchar(64)` | 是 | NULL | 消费请求编号，发放为空 |
| `delta` | `bigint` | 否 | — | 赠送为正，消费为负 |
| `balance_before` | `bigint` | 否 | — | 变动前的非负余额 |
| `balance_after` | `bigint` | 否 | — | 变动后的非负余额，与前值之差必须等于 delta |
| `effective_at` | `datetime` | 否 | — | 服务端 UTC 生效整秒 |

## gold_backfill

世界和发放批次构成联合主键。同一批次的一页与该页发放结果一起提交。只有写任务会创建游标，预览和对账不修改进度。操作步骤见[发放与对账](STARTUP_AND_UPGRADE.md#试玩金币发放与对账)。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `world_id` | `bigint unsigned` | 否 | — | 目标世界 |
| `grant_batch` | `varchar(48)` | 否 | — | 与新建城赠送共用的批次 |
| `last_member_id` | `bigint unsigned` | 否 | `0` | 已提交的页尾成员编号，末页重置为 0，重扫按流水去重 |

## map_tile

世界地块。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 世界地块主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `x` | `smallint unsigned` | 否 | — | 地块横坐标，从 0 开始 |
| `y` | `smallint unsigned` | 否 | — | 地块纵坐标，从 0 开始 |
| `terrain_type` | `tinyint unsigned` | 否 | — | 1平原 2森林 3丘陵 4山地 5河流 6荒地 |
| `can_found_city` | `tinyint(1)` | 否 | `0` | 是否可建城，0否1是，仍需检查占用 |
| `resource_bonus` | `json` | 否 | — | 地块资源加成JSON，四资源包含field_layout田位分布 |

## march_troop

行军兵力。以下为基础字段，现行约束及增量列见[行军 v13](#march-proposal)。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `march_id` | `bigint unsigned` | 否 | — | 行军编号，关联 army_march.id |
| `troop_type_id` | `bigint unsigned` | 否 | — | 兵种编号，关联 cfg_troop.id |
| `initial_quantity` | `bigint unsigned` | 否 | — | 初始出发兵力数量 |
| `quantity` | `bigint unsigned` | 否 | — | 当前存活/尚未返回的兵力，完成后清零 |

## player

玩家账号。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 玩家账号主键，自增 |
| `external_uid` | `varchar(128)` | 否 | — | 账号系统唯一标识 |
| `nickname` | `varchar(64)` | 否 | — | 玩家昵称 |
| `avatar_url` | `varchar(512)` | 否 | `''` | 头像地址 |
| `status` | `tinyint unsigned` | 否 | `1` | 1正常 2禁用 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |
| `updated_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录最近更新时间，UTC，毫秒 |

## resource_ledger

资源流水。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 资源流水主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `city_id` | `bigint unsigned` | 否 | — | 城市编号，关联 city.id |
| `resource_type` | `tinyint unsigned` | 否 | — | 1木材 2石料 3铁矿 4粮食 5魔晶 6黏土 |
| `source_type` | `tinyint unsigned` | 否 | — | 1玩家指令2事件结算3城市初始化 |
| `source_id` | `bigint unsigned` | 否 | — | 对应command_request.id、world_event.id或city.id |
| `line_no` | `smallint unsigned` | 否 | `1` | 同一来源同资源多次变动的序号 |
| `reason` | `tinyint unsigned` | 否 | — | 1产出结算2订单扣费，3被掠夺4返程入库预留，5建城初始化 |
| `delta` | `bigint` | 否 | — | 实际入账变化，微单位；正负均可 |
| `balance_before` | `bigint unsigned` | 否 | — | 本条流水入账前余额，微单位 |
| `balance_after` | `bigint unsigned` | 否 | — | 本条流水入账后余额，微单位 |
| `effective_at` | `datetime` | 否 | — | 业务逻辑生效时间，UTC整秒 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |

## schema_migration

数据库迁移。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `version` | `int` | 否 | — | 已完成的数据库迁移版本号 |
| `sha256` | `char(64)` | 否 | — | 对应迁移文件原始内容的SHA-256校验值 |
| `applied_at` | `timestamp` | 否 | `CURRENT_TIMESTAMP` | 迁移完成登记时间，UTC |

## world_event

持久化事件。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 持久化事件主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `event_type` | `smallint unsigned` | 否 | — | 1 建筑完工，2 训练完工，3 行军到达，4 返程归队 |
| `subject_type` | `tinyint unsigned` | 否 | — | 1 game_order 2 army_march |
| `subject_id` | `bigint unsigned` | 否 | — | 业务对象编号，由subject_type关联订单或行军 |
| `due_at` | `datetime` | 否 | — | 原定到期秒。重试或已提前完成时仍保留原值 |
| `priority` | `smallint unsigned` | 否 | — | 同秒队列优先级，10 建筑、20 训练、30 返回和 40 行军 |
| `status` | `tinyint unsigned` | 否 | `0` | 0待处理1完成2终止失败，失败阻塞所属队列，世界队头可阻塞城市 |
| `retry_count` | `int unsigned` | 否 | `0` | 确定性业务失败次数，暂时连接或锁错误不计入 |
| `retry_after` | `datetime(3)` | 是 | — | 业务失败退避到期时间，UTC毫秒，不得据此跳过队头 |
| `last_error` | `varchar(1024)` | 否 | `''` | 最近一次记录的业务失败原因，最多1024字符 |
| `processed_at` | `datetime(3)` | 是 | — | 事件事务实际处理时间，UTC 毫秒。自然完工不早于 due_at，提前完工不早于消费秒 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |
| `city_id` | `bigint unsigned` | 否 | `0` | 队列城市编号，0为旧世界队列，正数为四资源城市队列 |
| `publish_after` | `datetime(3)` | 是 | — | 投递可领取时间或租约到期时间，UTC毫秒，NULL不参与投递 |
| `publish_attempts` | `int unsigned` | 否 | `0` | 已领取的投递尝试次数，领取即加1，用于防止旧回执覆盖新尝试 |
| `published_at` | `datetime(3)` | 是 | — | 最近成功发送并回写的时间，UTC毫秒，不代表消费或完工 |

## world_gold_policy

[迁移 6](../migrations/000006_world_gold_policy.up.sql) 新增。以世界编号和版本为联合主键，按世界取最大版本，变更只追加。版本 0 代表该世界没有配置记录。服务仅允许四资源世界发布，发放和消费默认关闭。该表不保存余额与交易记录。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `world_id` | `bigint unsigned` | 否 | — | 适用世界，服务校验 game_world 与规则集 |
| `revision` | `bigint unsigned` | 否 | — | 世界内从 1 递增的开关版本，发布前检查原版本 |
| `grant_enabled` | `tinyint unsigned` | 否 | `0` | 1 允许新赠送，0 停发 |
| `spend_enabled` | `tinyint unsigned` | 否 | `0` | 1 允许新消费，0 停止消费 |
| `grant_batch` | `varchar(48)` | 否 | — | 发放批次，首轮 mist-welcome-v1，开关变化不重置 |
| `quote_version` | `varchar(48)` | 否 | — | 报价版本，首轮 mist-finish-v1 |
| `applied_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录变更的 UTC 毫秒时间，事务提交后生效 |

## world_player

世界成员。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 世界成员主键，自增 |
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `ruleset_id` | `bigint unsigned` | 否 | — | 所属规则集编号，关联 cfg_ruleset.id |
| `player_id` | `bigint unsigned` | 否 | — | 账号编号，关联 player.id |
| `faction_id` | `bigint unsigned` | 否 | — | 阵营编号，关联 cfg_faction.id |
| `lord_name` | `varchar(64)` | 否 | — | 同世界唯一领主名 |
| `status` | `tinyint unsigned` | 否 | `1` | 1活跃 2禁用 |
| `joined_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 加入时间，UTC，毫秒 |

<a id="training-proposal"></a>

## 2026-12-22 · 训练与驻军 v12

T04～T16 已完成隔离验收。2026-12-23 接通自然发兵、军粮和玩家页面，验证跨节点、Redis 与真实消息故障恢复、双阵营首局及关闭接单后继续完工。D 阶段仍沿用迁移 12，没有新增表或字段。新库首次发布两种基础步兵与 60 个倍率。军粮以微单位每小时计算，在训预留计入承载校验。

对应[分项计划 T01～T16](plans/2026-12-22-training-garrison.md#checks)。[迁移 12](../migrations/000012_mist_training.up.sql)复用预留关系，共 27 张业务表及 1 张迁移记录表。以[初始 DDL](../migrations/000001_init.up.sql)、[服务层关系校验](../migrations/000003_service_relations.up.sql)及[订单完工约束](../migrations/000008_gold_completion.up.sql)为起点。v12 保持原外键数量。

| 表 | v12 字段与关系 | 写入及校验 |
|---|---|---|
| cfg_troop | 复用 `(ruleset_id,code)` 唯一键。新增 `upkeep_crop_per_hour BIGINT UNSIGNED NULL`，每兵每小时微单位。新兵种的耗粮为正，历史预留行可空。`cost` 以规则集口径存整数微单位 | 首轮 `unit_class=1`，`train_seconds=300`，耗粮 1000000。`training_building_type_id` 指同规则兵营类型。`requirements` 如 `{"barracks":1}`。阵营取成员的 `faction_id`，逐项复核归属。携带量存微单位，速度大于零 |
| cfg_building_level | 扩展 `effects`，增加军事设施的 `train_permille` 正整数 | 仅兵营、马厩、工坊按各自等级表解析，范围 1～1000。保留 `seconds_by_main` 供建造使用。城市状态严格 JSON 解码已接收该可选字段 |
| game_world | 新增 `training_enabled TINYINT UNSIGNED NOT NULL DEFAULT 0`，约束 0/1 | 下单在世界共享锁内复核开关。管理操作 SetTrainingIntake 以世界独占锁切换，开放前验证已发布规则、两阵营首兵和 60 个倍率；关闭不要求配置完整，不改兵力、库存或既有批次。标志不放入城市缓存，options 每次读取权威开关。已验证 DB_ONLY 和 GUARDED 两条路径，后者提交前必须成功失效缓存。回执可按原编号查询和重放 |
| command_request | 采用 `command_type=3`，沿用 `(world_player_id,request_id)` 唯一键，另校验 `world_id` | 摘要绑定动作、世界、城市、兵种代码、数量和报价版本。`result` 含订单号与受理快照，重放检查归属和原参数，不重新定价 |
| game_order | `queue_type=2, order_type=3`。`troop_type_id` 和 `quantity` 必填，`building_id, expected_level, target_level` 均为空。保留 `cost_snapshot` 存整批实付。新增 `training_snapshot JSON NULL` | 内含格式版本、规则版本、设施类型与开单等级、千分比、单兵秒数及单兵耗粮。建筑单该列为空。训练待完成 0，完成 1，`completed_at=finish_at`，`gold_ledger_id` 始终为空。城市锁内先查 `game_order` 的未完成 TRAIN 单，并复核 `active_training`。空快照与真实队列占位冲突时拒绝新单。独立重建走 `idx_order_queue`，校验至多一笔未完成训练及对应事件 |
| world_event | `city_id` 为真实城市，`event_type=2, subject_type=1, subject_id=订单号, priority=20` | `due_at=finish_at`，按现有协议设置投递字段。同类型同订单唯一。保留失败队头。不能因 `subject_type=1` 就认定是建筑 |
| resource_ledger | 沿用木、黏土、铁、粮类型 1/6/3/4。开训 `source_type=1` 指请求，生产 `line_no=1,reason=1`，扣费 `line_no=2,reason=2` | 到期生产 `source_type=2` 指事件，按旧净率结算。持续军粮已进入净产，不能另扣一份。训练无金币消费 |
| city_troop | 复用主键 `(city_id,troop_type_id)` 和 `quantity` | 只存本城已完工可用数量，初始无行视为 0。到期事务锁内校验同世界规则和阵营后安全累加。零起始时按兵种对账已完成数量之和。未来援军涉及来源城，不能混进该行 |
| city_mist_stock | 新增 `active_training JSON NULL` 和 `garrison JSON NOT NULL DEFAULT (JSON_ARRAY())`。前者包含订单号、兵种、数量、起止秒、预留耗粮。后者按兵种 ID 排序，含兵种、数量和单兵耗粮，空数组表示无兵 | 维持 `active_order` 仅建筑。`population` 仍为建筑人口，`base_crop` 不变，`crop_rate` 为扣除驻军后的实际净率。现役与预留由投影计算，避免新增重复计数列。`next_event_at` 取两类订单所在队列实际队头，`read_rev` 随开训及完工递增 |

**三人训练的已验算例。** 三名岩盾卫的订单费用为 `{"wood":"150000000","clay":"120000000","iron":"180000000","crop":"75000000"}`。下单后在训预留 3000000 微单位/时，库存净粮率仍为 7000000。到期后训练快照投影清空，订单历史快照保留，驻军为 3，净粮率为 4000000。权威值来自已发布配置、订单、事件、驻军和库存，读快照可重建，Redis 无权发兵。关闭训练接单后，已有批次继续按原定秒自然完成，原号重放返回原收据，驻军继续供粮，不能通过删除订单、事件或驻军回退。实际 API 重启与 Worker 完工已在 D 阶段验证。

Redis 城市快照使用 `format=2`，包含在训和驻军信息。旧格式回退权威读取。写入继续复用提交前失效和重建票保护，Redis 重启后需核对进程绑定。详情读可从关系表独立重建，正常城市读仍从状态行一次取回。

### 迁移和验收顺序

1. **发布边界。** 首次在隔离空库随四资源规则一次性发布两种首兵和倍率。现有导入器遇已发布配置会直接返回，禁止重启时覆盖旧规则。已发布且缺字段的测试世界保持训练关闭。若另设规则代码，先统一核对 `MistRuleset` 的锁、读写、事件和建城分派，防止进入五资源路径。
2. **v11 → v12。** 迁移先检查训练单、训练事件及驻军表是否为空。旧建筑单保留 NULL，城市驻军默认空数组。四个 ALTER 分别在数据库迁移锁内执行。中断后按每个 ALTER 的字段类型、可空性和已启用 CHECK 复核，完整步骤可以跳过，残缺或不匹配的结构阻断迁移。全部完成后登记 v12 校验和。
3. **业务一致性。** 扩展 [Derive、Validate](../internal/citystate/state.go) 和 [状态行读写](../internal/citystate/storage.go)，每次写入同事务维护两类队列、余额、余数和投影。对照独立关系重建，禁止用待校验的快照证明自身正确。已验证空库、模拟 v11、DDL 中断、训练受理及重放。训练完工校验已发布配置、费用及原条款，比较权威关系重建和城市投影，按 finish_at 结算旧产率，一次更新驻军、订单、事件和城市状态。已验证发兵、持续耗粮、双节点、缓存和消息恢复。见[验证记录](VALIDATION.md#training-c-validation)。

<a id="march-proposal"></a>

## 2026-12-23 · 行军 v13 与后续结算

[实施计划 M01～M16](plans/2026-12-23-march-combat.md#checks) 当前 16/16。[M13 浏览器验收](VALIDATION.md#m13)复用 v13 唯一活动队、原号回执和城市版本，无新增表、索引或迁移。[M14 只读查询](plans/2026-12-27-m14-results.md)同一快照核对城主、read_rev 与记录，来袭走 idx_march_target_city，战报按 idx_report_attacker 和 idx_report_defender 分支过滤本城再合并。沿用 v13。[M15](plans/2026-12-27-m15-results.md) 在同一只读快照核对双方库存、生产余数、订单、行军、战报及流水，无结构变更。[M16](plans/2026-12-27-m16-results.md) 按 uk_command_request 的成员与请求号匹配原回执，沿用 v13。[迁移 13](../migrations/000013_mist_march.up.sql)增加行军开关、唯一活动队、行军条款、四资源货物、参与城与在途投影，复用三张预留军事表。当前已接通预览、受理、原回执与两城队头。M08 已在独立 DB_ONLY 实例验证到达、战报及返程事件；M09 已验证原秒归队、实收、溢出与报表不变；M10 已验证纯库跨进程恢复；M12 已验证独立重建、守恒式、双阵营及篡改检测；M11 已验证双城失效回滚、Redis 重启退役及真实消息恢复。

两类军事配置的发布、结构和约束已用真实 MySQL 验证。新库首次发布四资源规则时写入 20 级墙、10 级山洞效果和战斗版本。已有规则按发布记录继续使用，缺任一战斗效果拒绝行军预览和接单。见[验证记录](VALIDATION.md#march-b-validation)。

### 权威数据及字段

| 表 | 已有能力 | v13 差异和后续结算 |
|---|---|---|
| game_world | 世界维护锁、规则、状态和缓存绑定 | march_enabled 默认 0，限制 0/1，与 training_enabled 独立。M16 仅由隔离测试夹具切换。授权、开关与回执在同条查询内读取。原号优先，关闭时无回执的新号在锁城前拒绝，开启时仍在世界共享锁下复核 |
| cfg_ruleset、cfg_troop、cfg_building_level | 已有 combat_formula_version、攻防、速度、负重、军粮和建筑 effects | [规则发布器](../services/mist_rules.go)在 v13 新库首次发布时写入 mist-battle-v1，effects 增加 wall_defense_permille、wall_flat_defense、hide_per_resource_micro，逐级校验 20 级墙和 10 级山洞。运行时只读已发布配置。旧配置不重灌、缺项禁止开放 |
| command_request | 成员和 request_id 唯一，保存原成功结果 | 使用 command_type=4。请求摘要绑定动作、世界、账号、来源城、目标坐标和城、兵种数量及确认版本，幂等唯一键按世界成员隔离。确认版本另绑定来源成员、目标地块和生效规则条款。结果含 march_id 和受理条款，战后不改。授权后先查重放再看开关与当前战况 |
| army_march | 现有来源、目标地块和城、3 个状态、4 个业务时间 | 首轮 march_type=1。新增 command_request_id 唯一关联受理记录、terms_snapshot 固化版本与行程、return_result 预留归队及实收和溢出。复用 loot_wood、loot_iron，新增 loot_clay、loot_crop 两列非负整数微单位。现有 loot_stone、loot_food、loot_crystal 在四资源行始终 0。禁止将石料解释成黏土 |
| march_troop | 主键 (march_id,troop_type_id)，initial_quantity > 0，quantity ≤ initial_quantity | 前者终身不变，后者仅存活且未归队的数量。战后改为幸存数，完成为 0。与所属规则、阵营、来源及行军状态交叉校验。零存活保留历史行 |
| city_troop | 主键 (city_id,troop_type_id) | 仅当前可用驻军，派空或守空移除该行，避免重建遇到零数量。返程原子累加。未完成训练和在途绝不计入驻军 |
| battle_report | uk_report_march 保证一场一报，已有双方索引、快照、损失、loot、combat_log、random_seed | 一次写入不可变。记录规则与算法版本、参战前后数、有效属性、墙、保护量、资源分配及取整依据。内部快照只供复算，双方接口单独裁剪。无随机时种子为 0。report_type=1，result 1/2/3 分别为攻胜、守胜、平。返程不改战报 |
| world_event | 唯一键 (event_type,subject_type,subject_id)，已有类型 3/4 和优先级 40/30 | 新增 peer_city_id，非负，默认 0 表示无第二参与城。到达用目标城为 city_id、来源城为 peer_city_id，均非零且不同。返程只有来源城，peer 为 0。两类 subject_type 均为 2，subject_id 为 march_id。既有建筑、训练和全局事件 peer 均为 0 |
| city_mist_stock | 库存、余数、驻军、在训、粮速、城市水位和版本 | 新增 active_march 可空 JSON，存己方外出队 ID、去返状态、兵种、剩余数、单兵耗粮和下一生效秒，来源城由所在状态行确定。随权威行同事务保存，可从明细重建。crop_rate 扣除驻军和外出活兵，reserved 仍只指训练。next_event_at 需覆盖两条城市索引，来袭列表另查，避免城市行无限变大 |
| resource_ledger | 唯一键含 city_id、source_type、source_id、resource_type、line_no | 微单位，木/黏土/铁/粮编号为 1/6/3/4。出发结产来源 1 指请求，到达及返回来源 2 指事件。生产 line_no=1、reason=1。被掠负数 line_no=2、reason=3，实收正数 line_no=2、reason=4。两城同一到达事件可分别记生产。零变化不记，溢出只进归还结果，避免虚增收入 |

### 生命周期、索引与核对

- **出征 0。** 出发、到达秒必填，return_at、completed_at 为空。预计返回由条款计算，不能提前填入 return_at，否则违反现有 ck_march_state。去程数量等于初始数，货物为零，仅一条未完成到达事件。
- **返回中 1。** 已写战报并完成到达事件，仍有活兵，return_at 为 arrival_at 加已锁定行程秒，completed_at 为空。携带量可为零，只有一条未完成返程事件。
- **完成 2。** 全灭直接完成，completed_at 为 arrival_at，return_at 为空，无返程事件。幸存归队时 completed_at 为 return_at，实际收入和溢出分列。两条路径均清零在途兵货，战损以战报为准，不能用初始数减当前数推断完成后的死亡数。
- **并发约束。** 可空生成列 active_source_city_id，仅状态 0/1 取来源城，其余为 NULL，配合 (world_id,active_source_city_id) 唯一键限制一城一支活动队伍。先锁来源城再查空位，唯一键作最后保护。army_march 增加目标城、状态、到达秒及 ID 联合索引，明细按原主键读。战报沿用双方时间索引。
- **双城事件。** 沿用主城索引，新增 (world_id,peer_city_id,status,due_at,priority,id)。查询分别取主城及全局一路、参与城一路的最早状态 0 或 2 候选，再比较，peer 查询仅对正数城市生效，不能把 peer=0 当成全局。世界 0 单独比较。到达必须同时为两城最早可处理事件。扫描和投递只发现主城一次。实际访问路径待独立库 EXPLAIN 复核。
- **一致性与重建。** 出发和战斗按世界共享锁、城市 ID 升序锁定两座城及库存，返程只锁来源城。明细和流水落定后计算两城队头及各自 read_rev。B 阶段接单限 DB_ONLY。C 阶段接入 GUARDED 时须提交前失效全部受影响城市和重建票，任一失败即回滚。Redis 快照格式已由 2 升为 3，M11 已在专用实例通过，行军接单仍默认关闭，也不混用旧格式进程。对账用同一主库快照，按[四条守恒式](plans/2026-12-23-march-combat.md)复查驻军、在途、双方伤亡、实收与溢出，分别比较城市行和独立重建。历史训练样本中的驻军等于完工总数只在无战损、无派兵时成立。
- **迁移边界。** 只在新隔离实例演练空库和模拟 v12。先排查预留三表和行军事件，发现未知历史行即停止，不能猜填请求关联或重写兵货。保留历史 DDL 与校验和，不新增外键。逐步校验各 ALTER 的列、默认值、索引、生成表达式与 CHECK，演练中断重入。旧城外出为空，原库存、水位、训练、金币和既有事件不能变化。升级程序和缓存代际统一后再考虑开放。关停只停新单，禁止降级旧程序处理在途事件。

<a id="actor-schema"></a>

## 城市 Actor · 迁移 14～16

三表以 `city_id BIGINT UNSIGNED` 为主键。前两表的城市 0 是共用配置记录。代次为无符号 BIGINT，变更触发器与原写入同事务生效。资产仍以库存、订单、驻军及行军明细为准。

| 迁移与表 | 字段 | 生效范围 |
|---|---|---|
| [14](../migrations/000014_actor_material_revision.up.sql) · city_actor_material_revision | revision | 城市建筑变化推进本城代次，建筑目录或等级配置变化推进 0 行。双城锁内验证后可复用建筑、效果和毛产率 |
| [15](../migrations/000015_actor_asset_revision.up.sql) · city_actor_asset_revision | garrison_rev、order_rev、march_rev | 分别跟踪驻军、订单及训练事件关系、来源城行军。兵种配置使用 0 行 garrison_rev。暖命中可复用驻军、订单及无活动行军的结论 |
| [16](../migrations/000016_actor_fence.up.sql) · city_actor_fence | world_id、owner VARCHAR(96)、epoch、lease_until DATETIME(6) | 既有城市回填，新城自动初始化。按数据库时间和持有代次校验，两城按 ID 顺序一起领取。旧持有者不能继续通过服务写入 |

库存、水位、余数、队头和活跃行军关联仍由事务核实。单凭同秒或相同 `read_rev` 不能复用明细。候选在双城事务成功后才发布。提交不明、接管或代次不匹配时丢弃或重读。围栏由服务执行，禁止旧程序混写、手工改代次或通过 DDL 绕过触发器。见[停写升级](STARTUP_AND_UPGRADE.md#升级已有数据库)及[开关撤回](STARTUP_AND_UPGRADE.md#actor-switches)。

<a id="battle-notification"></a>

## 站内战果提醒 · 迁移 17

[迁移 17](../migrations/000017_battle_notification.up.sql) 新增 battle_notification。到达结算取得新战报 ID 后，在原双城事务中一次写入攻守双方。触发点只有战报生成，出征回执和返程结算不生成提醒。旧战报不补发。

| 字段 | 类型 | 含义 |
|---|---|---|
| report_id | BIGINT UNSIGNED | 关联 battle_report，胜负及详情仍取原战报 |
| world_player_id | BIGINT UNSIGNED | 收件世界成员，与 report_id 构成主键 |
| city_id | BIGINT UNSIGNED | 收件方参战城市 |
| read_at | DATETIME(3) NULL | 首次阅读的 UTC 时间，NULL 表示未读 |

索引 idx_battle_unread 按 world_player_id、city_id、read_at、report_id 排列。接口从认证玩家、世界与城市解析收件人。阅读只更新本人本城指定记录，不推进城市版本，不改战报、战利品和订单。无新增触发器、外键或消息中间件依赖。

<a id="neutral-camps"></a>

## v18 中立营地

[迁移 18](../migrations/000018_neutral_camps.up.sql)保留已有地形及玩家战斗记录。营地使用 `army_march.march_type=5`，关联已有地块，目标城市为空。出征条款保存营地配置。索引 `idx_march_camp` 支持按世界、进攻方世界成员和地块查询恢复时间。

营地到达使用 `world_event.event_type=5`，优先级 40，事件归出发城，`peer_city_id=0`。玩家到达仍为类型 3，要求两座不同的城。归队仍使用类型 4。营地战报为 `report_type=4`，防守成员和城市均为空，玩家战报仍要求两者存在。迁移无新表或外键。

独立 MySQL 8.4.7 实测空库迁移成功。使用 `d616127` 初始化的 v17 独立库升级并重复执行成功，保留 1 个世界和 16,384 个地块。

<a id="scouting"></a>

## v19 侦察与独立队伍名额

[迁移 19](../migrations/000019_scouting.up.sql)支持[侦察和多队行军](plans/2026-12-29-g03-scouting.md)。不新增表、外键或队列。

| 表 | 变更与约束 |
|---|---|
| `game_world` | `scout_limit` 默认 3，`attack_limit` 默认 5，均为 1～255 的无符号整数。每座城市分别适用这两个额度 |
| `army_march` | `march_type=3` 为侦察，玩家城有目标城 ID，营地仅关联目标地块。`march_slot` 从 1 起，旧队伍使用 1。以世界、活动出发城、`is_scout`、编号唯一替换 v13 单队限制。归队或全灭后活动出发城为 NULL。`outbound_attack_tile` 对同一世界成员同一目标只允许一支去程攻击队 |
| `city_mist_stock` | `active_march` 保留原对象格式，首队之外的行军放入 `others` 数组，按 ID 排序。读取、校验和耗粮涵盖全部在途队伍 |
| `battle_report` | `report_type=3` 和 `result=4` 表示已获得情报，`defender_snapshot` 保存目标快照。营地允许空防守方。仅侦察者可查看和接收提醒 |

服务端在出发城事务内核对在途数和额度，分配最小空闲编号。额度下调后已有编号继续有效。供粮、队伍状态和事件随同一事务提交。见[独立库验证](VALIDATION.md#g03)。

<a id="cavalry-catalog"></a>

## v20 轻骑兵目录与马厩前置

[迁移 20](../migrations/000020_mist_cavalry.up.sql)仅新增雾海配置数据、不新增字段或表。在 `mist-economy-v1` 将 `cfg_building.requirements` 的马厩前置设置为 `main:3,barracks:1`；已有步兵目录的两个阵营分别追加轻骑 `cfg_troop`（`unit_class=3`）。保留旧步兵 ID、价格及现有训练/行军快照。历史 CSV 不改；新发布规则由代码应用相同的 v20 覆盖。迁移重复执行不会重建已有骑兵。见 [G06.1 独立库实测](VALIDATION.md#g06-1)。G06.3 已在开发版开放轻骑训练、出征，当前阶段不向已有试玩存档发布 v20。

G06.3 不增加 DDL。`army_march.terms_snapshot.formula` 新记录为 `mist-battle-v2`，关联回执 `command_request.result.terms.formula` 一致；缺少公式字段的旧回执按 v1。`battle_report.defender_snapshot` 单兵种仍为旧 `troop`/`defense`，混合守军新增 `troops` JSON 数组（参战兵种、单兵基础防御、损失），总人数仍在 `troop.quantity`。`casualties` 与 `combat_log` 保持原有有效攻防及总战损字段。旧报告不改，归队按当场快照及原公式复算。见 [G06.3 实测](VALIDATION.md#g06-3)。
