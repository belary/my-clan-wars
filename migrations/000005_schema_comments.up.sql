-- Add or correct descriptions only. Existing migration files stay immutable.

-- Full column definitions preserve types, defaults, generated values and collations.

-- MySQL chooses the DDL algorithm. CHECK/generated columns may require a rebuild.

ALTER TABLE `alliance`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '联盟主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `name` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '联盟名称',
    MODIFY COLUMN `tag` varchar(16) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '同世界内唯一联盟简称',
    MODIFY COLUMN `leader_id` bigint unsigned NOT NULL COMMENT '盟主世界成员编号，关联 world_player.id',
    MODIFY COLUMN `description` varchar(1024) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL DEFAULT '' COMMENT '说明文字',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒';

ALTER TABLE `alliance_member`
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `alliance_id` bigint unsigned NOT NULL COMMENT '联盟编号，关联 alliance.id',
    MODIFY COLUMN `world_player_id` bigint unsigned NOT NULL COMMENT '世界成员编号，关联 world_player.id',
    MODIFY COLUMN `joined_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '加入时间，UTC，毫秒';

ALTER TABLE `army_march`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '行军主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `world_player_id` bigint unsigned NOT NULL COMMENT '世界成员编号，关联 world_player.id',
    MODIFY COLUMN `source_city_id` bigint unsigned NOT NULL COMMENT '出发城市编号，关联 city.id',
    MODIFY COLUMN `target_tile_id` bigint unsigned NOT NULL COMMENT '目标地块编号，关联 map_tile.id',
    MODIFY COLUMN `departure_at` datetime NOT NULL COMMENT '逻辑出发时间，UTC整秒',
    MODIFY COLUMN `arrival_at` datetime NOT NULL COMMENT '逻辑到达时间，UTC整秒',
    MODIFY COLUMN `return_at` datetime NULL DEFAULT NULL COMMENT '逻辑返程到达时间，UTC整秒',
    MODIFY COLUMN `completed_at` datetime NULL DEFAULT NULL COMMENT '行军逻辑完成时间，UTC整秒，军事玩法预留',
    MODIFY COLUMN `loot_wood` bigint unsigned NOT NULL DEFAULT '0' COMMENT '行军途中木材战利品，微单位，返程入库前保存在此',
    MODIFY COLUMN `loot_stone` bigint unsigned NOT NULL DEFAULT '0' COMMENT '行军途中石料战利品，微单位，返程入库前保存在此',
    MODIFY COLUMN `loot_iron` bigint unsigned NOT NULL DEFAULT '0' COMMENT '行军途中铁矿战利品，微单位，返程入库前保存在此',
    MODIFY COLUMN `loot_food` bigint unsigned NOT NULL DEFAULT '0' COMMENT '行军途中粮食战利品，微单位，返程入库前保存在此',
    MODIFY COLUMN `loot_crystal` bigint unsigned NOT NULL DEFAULT '0' COMMENT '行军途中魔晶战利品，微单位，返程入库前保存在此',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒';

ALTER TABLE `battle_report`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '战报主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `march_id` bigint unsigned NOT NULL COMMENT '行军编号，关联 army_march.id',
    MODIFY COLUMN `ruleset_id` bigint unsigned NOT NULL COMMENT '所属规则集编号，关联 cfg_ruleset.id',
    MODIFY COLUMN `attacker_city_id` bigint unsigned NOT NULL COMMENT '进攻城市编号',
    MODIFY COLUMN `defender_city_id` bigint unsigned NOT NULL COMMENT '防守城市编号',
    MODIFY COLUMN `attacker_snapshot` json NOT NULL COMMENT '进攻方结算时快照 JSON，军事玩法预留',
    MODIFY COLUMN `defender_snapshot` json NOT NULL COMMENT '防守方结算时快照 JSON，军事玩法预留',
    MODIFY COLUMN `casualties` json NOT NULL COMMENT '双方战损快照 JSON，军事玩法预留',
    MODIFY COLUMN `loot` json NOT NULL COMMENT '战利品快照 JSON，军事玩法预留',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒';

ALTER TABLE `cfg_building`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '建筑类型主键，自增',
    MODIFY COLUMN `ruleset_id` bigint unsigned NOT NULL COMMENT '所属规则集编号，关联 cfg_ruleset.id',
    MODIFY COLUMN `code` varchar(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '类型代码，在所属规则集中唯一',
    MODIFY COLUMN `name` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '建筑类型名称',
    MODIFY COLUMN `max_level` smallint unsigned NOT NULL COMMENT '可升级的最高等级',
    MODIFY COLUMN `asset_key` varchar(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL DEFAULT '' COMMENT '美术资源逻辑键';

ALTER TABLE `cfg_building_level`
    MODIFY COLUMN `building_type_id` bigint unsigned NOT NULL COMMENT '建筑类型编号，关联 cfg_building.id',
    MODIFY COLUMN `level` smallint unsigned NOT NULL COMMENT '已生效等级',
    MODIFY COLUMN `cost` json NOT NULL COMMENT '目标等级成本JSON，按规则集为五资源或四资源，整数微单位',
    MODIFY COLUMN `duration_seconds` int unsigned NOT NULL COMMENT '基础工期秒数，四资源按主楼等级工期另见effects',
    MODIFY COLUMN `effects` json NOT NULL COMMENT '目标等级效果JSON，旧规则为绝对产率容量，四资源为人口数值及主楼工期数组';

ALTER TABLE `cfg_faction`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '阵营主键，自增',
    MODIFY COLUMN `ruleset_id` bigint unsigned NOT NULL COMMENT '所属规则集编号，关联 cfg_ruleset.id',
    MODIFY COLUMN `code` varchar(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '类型代码，在所属规则集中唯一',
    MODIFY COLUMN `name` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '阵营名称',
    MODIFY COLUMN `description` varchar(512) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL DEFAULT '' COMMENT '说明文字';

ALTER TABLE `cfg_ruleset`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '规则集主键，自增',
    MODIFY COLUMN `code` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '规则集唯一代码，旧版dev-economy-v1或四资源mist-economy-v1',
    MODIFY COLUMN `name` varchar(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '规则集名称',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒',
    MODIFY COLUMN `published_at` datetime(3) NULL DEFAULT NULL COMMENT '发布生效时间，UTC，毫秒';

ALTER TABLE `cfg_troop`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '兵种配置主键，自增',
    MODIFY COLUMN `ruleset_id` bigint unsigned NOT NULL COMMENT '所属规则集编号，关联 cfg_ruleset.id',
    MODIFY COLUMN `faction_id` bigint unsigned NOT NULL COMMENT '阵营编号，关联 cfg_faction.id',
    MODIFY COLUMN `code` varchar(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '类型代码，在所属规则集中唯一',
    MODIFY COLUMN `name` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '兵种配置名称',
    MODIFY COLUMN `attack` int unsigned NOT NULL COMMENT '单位攻击数值，军事玩法预留',
    MODIFY COLUMN `defense` int unsigned NOT NULL COMMENT '单位防御数值，军事玩法预留',
    MODIFY COLUMN `speed_tiles_per_hour` decimal(10,3) NOT NULL COMMENT '每小时移动格数，军事玩法预留',
    MODIFY COLUMN `training_building_type_id` bigint unsigned NOT NULL COMMENT '训练建筑类型编号，军事玩法预留',
    MODIFY COLUMN `requirements` json NOT NULL COMMENT '前置条件 JSON，由服务层校验',
    MODIFY COLUMN `asset_key` varchar(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL DEFAULT '' COMMENT '美术资源逻辑键';

ALTER TABLE `city`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '城市主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `world_player_id` bigint unsigned NOT NULL COMMENT '世界成员编号，关联 world_player.id',
    MODIFY COLUMN `tile_id` bigint unsigned NOT NULL COMMENT '所在地图地块编号，关联 map_tile.id',
    MODIFY COLUMN `name` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '城市名称',
    MODIFY COLUMN `is_capital` tinyint(1) NOT NULL DEFAULT '0' COMMENT '是否首都，0否1是',
    MODIFY COLUMN `capital_owner_id` bigint unsigned GENERATED ALWAYS AS ((case when (`is_capital` = 1) then `world_player_id` else NULL end)) STORED COMMENT '首都归属生成列，首都取世界成员编号，否则为NULL',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒',
    MODIFY COLUMN `updated_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) on update CURRENT_TIMESTAMP(3) COMMENT '记录最近更新时间，UTC，毫秒';

ALTER TABLE `city_building`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '建筑实例主键，自增',
    MODIFY COLUMN `city_id` bigint unsigned NOT NULL COMMENT '城市编号，关联 city.id',
    MODIFY COLUMN `building_type_id` bigint unsigned NOT NULL COMMENT '建筑类型编号，关联 cfg_building.id',
    MODIFY COLUMN `slot_no` smallint unsigned NOT NULL COMMENT '城市内固定田位或建筑槽位编号',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒',
    MODIFY COLUMN `updated_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) on update CURRENT_TIMESTAMP(3) COMMENT '记录最近更新时间，UTC，毫秒',
    MODIFY COLUMN `instance_no` smallint unsigned NOT NULL DEFAULT '0' COMMENT '同类型实例编号，旧规则为0，四资源为槽位编号';

ALTER TABLE `city_mist_stock`
    MODIFY COLUMN `city_id` bigint unsigned NOT NULL COMMENT '城市编号，关联 city.id',
    MODIFY COLUMN `wood` bigint unsigned NOT NULL COMMENT '木材库存余额，整数微单位',
    MODIFY COLUMN `clay` bigint unsigned NOT NULL COMMENT '黏土库存余额，整数微单位',
    MODIFY COLUMN `iron` bigint unsigned NOT NULL COMMENT '铁矿库存余额，整数微单位',
    MODIFY COLUMN `crop` bigint unsigned NOT NULL COMMENT '粮食库存余额，整数微单位',
    MODIFY COLUMN `wood_carry` smallint unsigned NOT NULL DEFAULT '0' COMMENT '木材产出余数，单位为1/3600微单位，范围0至3599',
    MODIFY COLUMN `clay_carry` smallint unsigned NOT NULL DEFAULT '0' COMMENT '黏土产出余数，单位为1/3600微单位，范围0至3599',
    MODIFY COLUMN `iron_carry` smallint unsigned NOT NULL DEFAULT '0' COMMENT '铁矿产出余数，单位为1/3600微单位，范围0至3599',
    MODIFY COLUMN `crop_carry` smallint unsigned NOT NULL DEFAULT '0' COMMENT '粮食产出余数，单位为1/3600微单位，范围0至3599',
    MODIFY COLUMN `settled_at` datetime NOT NULL COMMENT '四资源库存逻辑结算水位，UTC整秒，只能前进',
    COMMENT='四资源库存与小数余数，settled_at作为城市逻辑水位';

ALTER TABLE `city_resource`
    MODIFY COLUMN `city_id` bigint unsigned NOT NULL COMMENT '城市编号，关联 city.id',
    MODIFY COLUMN `wood` bigint unsigned NOT NULL DEFAULT '0' COMMENT '木材库存余额，整数微单位',
    MODIFY COLUMN `stone` bigint unsigned NOT NULL DEFAULT '0' COMMENT '石料库存余额，整数微单位',
    MODIFY COLUMN `iron` bigint unsigned NOT NULL DEFAULT '0' COMMENT '铁矿库存余额，整数微单位',
    MODIFY COLUMN `food` bigint unsigned NOT NULL DEFAULT '0' COMMENT '粮食库存余额，整数微单位',
    MODIFY COLUMN `crystal` bigint unsigned NOT NULL DEFAULT '0' COMMENT '魔晶库存余额，整数微单位',
    MODIFY COLUMN `wood_rate` bigint unsigned NOT NULL DEFAULT '0' COMMENT '木材产率，旧规则整数微单位每秒',
    MODIFY COLUMN `stone_rate` bigint unsigned NOT NULL DEFAULT '0' COMMENT '石料产率，旧规则整数微单位每秒',
    MODIFY COLUMN `iron_rate` bigint unsigned NOT NULL DEFAULT '0' COMMENT '铁矿产率，旧规则整数微单位每秒',
    MODIFY COLUMN `food_rate` bigint unsigned NOT NULL DEFAULT '0' COMMENT '粮食产率，旧规则整数微单位每秒',
    MODIFY COLUMN `crystal_rate` bigint unsigned NOT NULL DEFAULT '0' COMMENT '魔晶产率，旧规则整数微单位每秒',
    MODIFY COLUMN `granary_capacity` bigint unsigned NOT NULL COMMENT '粮仓容量，微单位',
    MODIFY COLUMN `crystal_capacity` bigint unsigned NOT NULL COMMENT '魔晶容量，微单位',
    MODIFY COLUMN `settled_at` datetime NOT NULL COMMENT '旧版五资源上次持久化逻辑结算时间，UTC整秒';

ALTER TABLE `city_troop`
    MODIFY COLUMN `city_id` bigint unsigned NOT NULL COMMENT '城市编号，关联 city.id',
    MODIFY COLUMN `troop_type_id` bigint unsigned NOT NULL COMMENT '兵种编号，关联 cfg_troop.id',
    MODIFY COLUMN `updated_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) on update CURRENT_TIMESTAMP(3) COMMENT '记录最近更新时间，UTC，毫秒';

ALTER TABLE `command_request`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '幂等请求主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `world_player_id` bigint unsigned NOT NULL COMMENT '世界成员编号，关联 world_player.id',
    MODIFY COLUMN `request_id` varchar(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '客户端幂等编号，1至64个可见ASCII字符，区分大小写',
    MODIFY COLUMN `command_type` smallint unsigned NOT NULL COMMENT '指令类型，当前1为建筑建造或升级',
    MODIFY COLUMN `payload_hash` char(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '含操作类型世界城市目标的既有规范化SHA-256摘要',
    MODIFY COLUMN `result` json NOT NULL COMMENT '同业务状态原子提交的成功响应快照JSON，当前不缓存业务拒绝',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒';

ALTER TABLE `game_order`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '生产订单主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `city_id` bigint unsigned NOT NULL COMMENT '城市编号，关联 city.id',
    MODIFY COLUMN `target_level` smallint unsigned NULL DEFAULT NULL COMMENT '订单完成后应生效的建筑等级',
    MODIFY COLUMN `cost_snapshot` json NOT NULL COMMENT '下单已扣费用快照JSON，按规则集为五资源或四资源，整数微单位',
    MODIFY COLUMN `start_at` datetime NOT NULL COMMENT '业务开始时间，UTC整秒',
    MODIFY COLUMN `finish_at` datetime NOT NULL COMMENT '下单时固定的原定完工时间，UTC整秒',
    MODIFY COLUMN `completed_at` datetime NULL DEFAULT NULL COMMENT '订单逻辑完成时间，完成时等于finish_at',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒';

ALTER TABLE `game_world`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '游戏世界主键，自增',
    MODIFY COLUMN `ruleset_id` bigint unsigned NOT NULL COMMENT '所属规则集编号，关联 cfg_ruleset.id',
    MODIFY COLUMN `name` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '游戏世界名称',
    MODIFY COLUMN `map_width` smallint unsigned NOT NULL DEFAULT '128' COMMENT '地图横向格数',
    MODIFY COLUMN `map_height` smallint unsigned NOT NULL DEFAULT '128' COMMENT '地图纵向格数',
    MODIFY COLUMN `map_seed` bigint NOT NULL DEFAULT '0' COMMENT '确定性地图生成种子',
    MODIFY COLUMN `speed_multiplier` decimal(6,2) NOT NULL DEFAULT '1.00' COMMENT '世界速度参数，当前运行仅支持 1.00',
    MODIFY COLUMN `start_at` datetime NOT NULL COMMENT '世界开始时间，UTC整秒',
    MODIFY COLUMN `end_at` datetime NULL DEFAULT NULL COMMENT '世界结束时间，UTC整秒，NULL表示未设置',
    MODIFY COLUMN `processed_through_at` datetime NULL DEFAULT NULL COMMENT '旧规则世界队列逻辑水位，四资源单城水位见库存settled_at',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒',
    COMMENT='世界与规则集归属，维护写锁及旧规则队列水位';

ALTER TABLE `map_tile`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '世界地块主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `x` smallint unsigned NOT NULL COMMENT '地块横坐标，从 0 开始',
    MODIFY COLUMN `y` smallint unsigned NOT NULL COMMENT '地块纵坐标，从 0 开始',
    MODIFY COLUMN `can_found_city` tinyint(1) NOT NULL DEFAULT '0' COMMENT '是否可建城，0否1是，仍需检查占用',
    MODIFY COLUMN `resource_bonus` json NOT NULL COMMENT '地块资源加成JSON，四资源包含field_layout田位分布';

ALTER TABLE `march_troop`
    MODIFY COLUMN `march_id` bigint unsigned NOT NULL COMMENT '行军编号，关联 army_march.id',
    MODIFY COLUMN `troop_type_id` bigint unsigned NOT NULL COMMENT '兵种编号，关联 cfg_troop.id',
    MODIFY COLUMN `initial_quantity` bigint unsigned NOT NULL COMMENT '初始出发兵力数量';

ALTER TABLE `player`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '玩家账号主键，自增',
    MODIFY COLUMN `nickname` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '玩家昵称',
    MODIFY COLUMN `avatar_url` varchar(512) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL DEFAULT '' COMMENT '头像地址',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒',
    MODIFY COLUMN `updated_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) on update CURRENT_TIMESTAMP(3) COMMENT '记录最近更新时间，UTC，毫秒';

ALTER TABLE `resource_ledger`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '资源流水主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `city_id` bigint unsigned NOT NULL COMMENT '城市编号，关联 city.id',
    MODIFY COLUMN `source_type` tinyint unsigned NOT NULL COMMENT '1玩家指令2事件结算3城市初始化',
    MODIFY COLUMN `reason` tinyint unsigned NOT NULL COMMENT '1产出结算2订单扣费，3被掠夺4返程入库预留，5建城初始化',
    MODIFY COLUMN `balance_before` bigint unsigned NOT NULL COMMENT '本条流水入账前余额，微单位',
    MODIFY COLUMN `balance_after` bigint unsigned NOT NULL COMMENT '本条流水入账后余额，微单位',
    MODIFY COLUMN `effective_at` datetime NOT NULL COMMENT '业务逻辑生效时间，UTC整秒',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒';

ALTER TABLE `schema_migration`
    MODIFY COLUMN `version` int NOT NULL COMMENT '已完成的数据库迁移版本号',
    MODIFY COLUMN `sha256` char(64) NOT NULL COMMENT '对应迁移文件原始内容的SHA-256校验值',
    MODIFY COLUMN `applied_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '迁移完成登记时间，UTC';

ALTER TABLE `world_event`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '持久化事件主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `event_type` smallint unsigned NOT NULL COMMENT '事件类型，当前只实现1建筑完工，2训练3行军4返回为预留',
    MODIFY COLUMN `subject_id` bigint unsigned NOT NULL COMMENT '业务对象编号，由subject_type关联订单或行军',
    MODIFY COLUMN `priority` smallint unsigned NOT NULL COMMENT '同秒队列优先级，10建筑20训练30返回40行军，后3类预留',
    MODIFY COLUMN `status` tinyint unsigned NOT NULL DEFAULT '0' COMMENT '0待处理1完成2终止失败，失败阻塞所属队列，世界队头可阻塞城市',
    MODIFY COLUMN `retry_count` int unsigned NOT NULL DEFAULT '0' COMMENT '确定性业务失败次数，暂时连接或锁错误不计入',
    MODIFY COLUMN `retry_after` datetime(3) NULL DEFAULT NULL COMMENT '业务失败退避到期时间，UTC毫秒，不得据此跳过队头',
    MODIFY COLUMN `last_error` varchar(1024) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL DEFAULT '' COMMENT '最近一次记录的业务失败原因，最多1024字符',
    MODIFY COLUMN `processed_at` datetime(3) NULL DEFAULT NULL COMMENT '事件完成事务中的实际处理时间，UTC毫秒，可晚于due_at',
    MODIFY COLUMN `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记录创建时间，UTC，毫秒',
    MODIFY COLUMN `city_id` bigint unsigned NOT NULL DEFAULT '0' COMMENT '队列城市编号，0为旧世界队列，正数为四资源城市队列',
    MODIFY COLUMN `publish_after` datetime(3) NULL DEFAULT NULL COMMENT '投递可领取时间或租约到期时间，UTC毫秒，NULL不参与投递',
    MODIFY COLUMN `publish_attempts` int unsigned NOT NULL DEFAULT '0' COMMENT '已领取的投递尝试次数，领取即加1，用于防止旧回执覆盖新尝试',
    MODIFY COLUMN `published_at` datetime(3) NULL DEFAULT NULL COMMENT '最近成功发送并回写的时间，UTC毫秒，不代表消费或完工';

ALTER TABLE `world_player`
    MODIFY COLUMN `id` bigint unsigned NOT NULL auto_increment COMMENT '世界成员主键，自增',
    MODIFY COLUMN `world_id` bigint unsigned NOT NULL COMMENT '所属世界编号，关联 game_world.id',
    MODIFY COLUMN `ruleset_id` bigint unsigned NOT NULL COMMENT '所属规则集编号，关联 cfg_ruleset.id',
    MODIFY COLUMN `player_id` bigint unsigned NOT NULL COMMENT '账号编号，关联 player.id',
    MODIFY COLUMN `faction_id` bigint unsigned NOT NULL COMMENT '阵营编号，关联 cfg_faction.id',
    MODIFY COLUMN `lord_name` varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci NOT NULL COMMENT '同世界唯一领主名',
    MODIFY COLUMN `joined_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '加入时间，UTC，毫秒';
