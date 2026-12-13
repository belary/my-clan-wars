# 数据库表与字段说明

本字典对应迁移 1–8 的当前结构，28 张表、260 个字段。[第 8 版](../migrations/000008_gold_completion.up.sql)保留原定完工时间，新增提前完工消费凭证。第 7 版增加金币钱包、流水和补发进度。第 6 版新增世界金币策略历史，默认无记录，发放与消费均关闭。第 5 版只补充或纠正 MySQL COMMENT，不调整业务数据、类型、默认值、索引、约束或游戏规则。历史迁移及原始交接 DDL 保留。使用 [启动与升级手册](STARTUP_AND_UPGRADE.md) 执行迁移。

## 通用约定

- 全部业务时间使用 UTC。原定时间为整秒，投递、重试和审计记录可到毫秒。processed_at 是事务中的实际处理时刻，数据库事务真正提交发生在它之后。
- 1 资源单位等于 1,000,000 微单位。旧规则 city_resource 的产率单位为微单位每秒。四资源产率和仓容根据已生效建筑计算，库存小数余数另存 carry 字段，分母为 3600。
- BIGINT 编号及资源数在 HTTP JSON 中使用字符串。账号 player.id、成员 world_player.id 和城市 city.id 各自独立。
- 已发布规则配置存 MySQL。首次发布 mist-economy-v1 才校验 CSV 并入库，日常重启不重灌数值。dev-economy-v1 保留原五资源。
- 下表关联由服务校验。唯一键和 CHECK 约束保留，迁移 3 已移除数据库外键。预留军事和联盟表有结构，当前没有可运行的业务入口。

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
| [alliance](#alliance) | 联盟 | 预留，业务未开放 |
| [alliance_member](#alliance_member) | 联盟成员 | 预留，业务未开放 |
| [army_march](#army_march) | 行军 | 预留，业务未开放 |
| [battle_report](#battle_report) | 战报 | 预留，业务未开放 |
| [cfg_building](#cfg_building) | 建筑类型 | 当前使用 |
| [cfg_building_level](#cfg_building_level) | 建筑等级配置 | 当前使用 |
| [cfg_faction](#cfg_faction) | 阵营 | 当前使用 |
| [cfg_ruleset](#cfg_ruleset) | 规则集 | 当前使用 |
| [cfg_troop](#cfg_troop) | 兵种配置 | 预留，业务未开放 |
| [city](#city) | 城市 | 当前使用 |
| [city_building](#city_building) | 建筑实例 | 当前使用 |
| [city_mist_stock](#city_mist_stock) | 四资源库存 | 当前使用 |
| [city_resource](#city_resource) | 旧版五资源库存 | 当前使用 |
| [city_troop](#city_troop) | 城市驻军 | 预留，业务未开放 |
| [command_request](#command_request) | 幂等请求 | 当前使用 |
| [game_order](#game_order) | 生产订单 | 当前使用 |
| [game_world](#game_world) | 游戏世界 | 当前使用 |
| [gold_backfill](#gold_backfill) | 补发进度 | 当前使用 |
| [gold_ledger](#gold_ledger) | 金币收支流水 | 已开放赠送 |
| [gold_wallet](#gold_wallet) | 领主金币余额 | 当前使用 |
| [map_tile](#map_tile) | 世界地块 | 当前使用 |
| [march_troop](#march_troop) | 行军兵力 | 预留，业务未开放 |
| [player](#player) | 玩家账号 | 当前使用 |
| [resource_ledger](#resource_ledger) | 资源流水 | 当前使用 |
| [schema_migration](#schema_migration) | 数据库迁移 | 当前使用 |
| [world_event](#world_event) | 持久化事件 | 当前使用 |
| [world_gold_policy](#world_gold_policy) | 世界金币策略 | 当前使用 |
| [world_player](#world_player) | 世界成员 | 当前使用 |

## alliance

联盟。当前仅有预留结构。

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

联盟成员。当前仅有预留结构。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `world_id` | `bigint unsigned` | 否 | — | 所属世界编号，关联 game_world.id |
| `alliance_id` | `bigint unsigned` | 否 | — | 联盟编号，关联 alliance.id |
| `world_player_id` | `bigint unsigned` | 否 | — | 世界成员编号，关联 world_player.id |
| `role` | `tinyint unsigned` | 否 | — | 1盟主 2官员 3普通成员 |
| `joined_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 加入时间，UTC，毫秒 |

## army_march

行军。当前仅有预留结构。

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
| `completed_at` | `datetime` | 是 | — | 行军逻辑完成时间，UTC整秒，军事玩法预留 |
| `loot_wood` | `bigint unsigned` | 否 | `0` | 行军途中木材战利品，微单位，返程入库前保存在此 |
| `loot_stone` | `bigint unsigned` | 否 | `0` | 行军途中石料战利品，微单位，返程入库前保存在此 |
| `loot_iron` | `bigint unsigned` | 否 | `0` | 行军途中铁矿战利品，微单位，返程入库前保存在此 |
| `loot_food` | `bigint unsigned` | 否 | `0` | 行军途中粮食战利品，微单位，返程入库前保存在此 |
| `loot_crystal` | `bigint unsigned` | 否 | `0` | 行军途中魔晶战利品，微单位，返程入库前保存在此 |
| `created_at` | `datetime(3)` | 否 | `CURRENT_TIMESTAMP(3)` | 记录创建时间，UTC，毫秒 |

## battle_report

战报。当前仅有预留结构。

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
| `attacker_snapshot` | `json` | 否 | — | 进攻方结算时快照 JSON，军事玩法预留 |
| `defender_snapshot` | `json` | 否 | — | 防守方结算时快照 JSON，军事玩法预留 |
| `casualties` | `json` | 否 | — | 双方战损快照 JSON，军事玩法预留 |
| `loot` | `json` | 否 | — | 战利品快照 JSON，军事玩法预留 |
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

兵种配置。当前仅有预留结构。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 兵种配置主键，自增 |
| `ruleset_id` | `bigint unsigned` | 否 | — | 所属规则集编号，关联 cfg_ruleset.id |
| `faction_id` | `bigint unsigned` | 否 | — | 阵营编号，关联 cfg_faction.id |
| `code` | `varchar(32)` | 否 | — | 类型代码，在所属规则集中唯一 |
| `name` | `varchar(64)` | 否 | — | 兵种配置名称 |
| `unit_class` | `tinyint unsigned` | 否 | — | 1步兵 2远程 3骑兵 4法师 5攻城 6拓荒 |
| `attack` | `int unsigned` | 否 | — | 单位攻击数值，军事玩法预留 |
| `defense` | `int unsigned` | 否 | — | 单位防御数值，军事玩法预留 |
| `speed_tiles_per_hour` | `decimal(10,3)` | 否 | — | 每小时移动格数，军事玩法预留 |
| `carry_capacity` | `bigint unsigned` | 否 | — | 微单位 |
| `cost` | `json` | 否 | — | 单个单位的五类资源成本，微单位整数 |
| `train_seconds` | `int unsigned` | 否 | — | 单个单位基础训练时长，秒 |
| `training_building_type_id` | `bigint unsigned` | 否 | — | 训练建筑类型编号，军事玩法预留 |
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

城市驻军。当前仅有预留结构。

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
| `command_type` | `smallint unsigned` | 否 | — | 指令类型，当前1为建筑建造或升级 |
| `payload_hash` | `char(64)` | 否 | — | 含操作类型世界城市目标的既有规范化SHA-256摘要 |
| `effective_at` | `datetime` | 否 | — | 指令游戏逻辑时间 |
| `result` | `json` | 否 | — | 同业务状态原子提交的成功响应快照JSON，当前不缓存业务拒绝 |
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

## gold_wallet

[迁移 7](../migrations/000007_gold_wallet.up.sql) 新增。世界和成员构成联合主键，首次入账才创建钱包。金币按整数枚计，与城市资源库存及生产余数分开。读取权限来自登录身份和世界成员归属。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `world_id` | `bigint unsigned` | 否 | — | 世界编号 |
| `world_player_id` | `bigint unsigned` | 否 | — | 同世界成员，名下城市共享 |
| `balance` | `bigint` | 否 | `0` | 非负金币余额，等于成员流水变动之和 |

## gold_ledger

仅追加成功变动。按世界、批次、成员唯一发放。消费预留按世界和订单、按世界和成员及请求两组唯一约束，当前没有对外消费入口。按世界、成员和流水号核对每笔前后余额，业务层校验归属与策略版本。

| 字段 | MySQL 类型 | 可空 | 默认值 | 说明 |
|---|---|---|---|---|
| `id` | `bigint unsigned` | 否 | — | 自增业务编号，独立于四资源流水 |
| `world_id` | `bigint unsigned` | 否 | — | 业务世界 |
| `world_player_id` | `bigint unsigned` | 否 | — | 钱包所属成员 |
| `policy_revision` | `bigint unsigned` | 否 | — | 实际生效的 world_gold_policy 版本 |
| `reason` | `tinyint unsigned` | 否 | — | 1 建城赠送，2 补发，3 预留立即完工消费 |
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

行军兵力。当前仅有预留结构。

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
| `event_type` | `smallint unsigned` | 否 | — | 事件类型，当前只实现1建筑完工，2训练3行军4返回为预留 |
| `subject_type` | `tinyint unsigned` | 否 | — | 1 game_order 2 army_march |
| `subject_id` | `bigint unsigned` | 否 | — | 业务对象编号，由subject_type关联订单或行军 |
| `due_at` | `datetime` | 否 | — | 原定到期秒。重试或已提前完成时仍保留原值 |
| `priority` | `smallint unsigned` | 否 | — | 同秒队列优先级，10建筑20训练30返回40行军，后3类预留 |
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
