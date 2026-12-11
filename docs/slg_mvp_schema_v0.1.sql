-- 像素风魔幻 SLG / MVP 数据库结构 v0.1
-- MySQL 8.0.16+ / InnoDB / utf8mb4
-- 执行前选定一个空的测试数据库；本脚本不创建、删除数据库，不删除既有数据。
-- 示例: mysql -u YOUR_USER -p slg_mvp < slg_mvp_schema_v0.1.sql
-- 全部业务时间为 UTC；游戏事件精度为秒，审计时间精度为毫秒。
-- 资源库存、容量、成本、生产率统一为定点整数：1资源单位=1,000,000微单位。
-- 生产率为微单位/秒；配置每小时产量时，在发布配置阶段统一换算。
-- 所有 BIGINT UNSIGNED 主键由数据库自增；生产环境可另选应用侧ID策略。
-- 所有世界变更必须由同一逻辑写入者执行，见文末事务契约。
SET NAMES utf8mb4;
SET time_zone = '+00:00';

-- ===== 1. 配置定义（已发布、已被世界引用的规则版本不可修改） =====
CREATE TABLE cfg_ruleset (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    code VARCHAR(64) NOT NULL COMMENT '规则版本唯一标识',
    name VARCHAR(128) NOT NULL,
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0草稿 1已发布 2已归档',
    combat_formula_version VARCHAR(64) NOT NULL COMMENT '战斗引擎算法版本',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    published_at DATETIME(3) NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_ruleset_code (code),
    CONSTRAINT ck_ruleset_status CHECK (status IN (0,1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='游戏规则版本';

CREATE TABLE cfg_faction (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(32) NOT NULL,
    name VARCHAR(64) NOT NULL,
    description VARCHAR(512) NOT NULL DEFAULT '',
    asset_key VARCHAR(128) NOT NULL DEFAULT '' COMMENT '美术资源逻辑键，非文件内容',
    PRIMARY KEY (id),
    UNIQUE KEY uk_faction_code (ruleset_id, code),
    UNIQUE KEY uk_faction_ruleset_id (ruleset_id, id),
    CONSTRAINT fk_faction_ruleset FOREIGN KEY (ruleset_id) REFERENCES cfg_ruleset(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='种族定义';

CREATE TABLE cfg_building (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    faction_id BIGINT UNSIGNED NULL COMMENT 'NULL代表公共建筑',
    code VARCHAR(32) NOT NULL,
    name VARCHAR(64) NOT NULL,
    max_level SMALLINT UNSIGNED NOT NULL,
    requirements JSON NOT NULL COMMENT '前置建筑与等级，应用层校验',
    asset_key VARCHAR(128) NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY uk_building_code (ruleset_id, code),
    CONSTRAINT fk_building_ruleset FOREIGN KEY (ruleset_id) REFERENCES cfg_ruleset(id),
    CONSTRAINT fk_building_faction FOREIGN KEY (ruleset_id, faction_id) REFERENCES cfg_faction(ruleset_id, id),
    CONSTRAINT ck_building_max_level CHECK (max_level > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='建筑类型';

CREATE TABLE cfg_building_level (
    building_type_id BIGINT UNSIGNED NOT NULL,
    level SMALLINT UNSIGNED NOT NULL,
    cost JSON NOT NULL COMMENT '五类资源成本，微单位整数',
    duration_seconds INT UNSIGNED NOT NULL,
    effects JSON NOT NULL COMMENT '产量/容量/防御等等级效果；以绝对值配置',
    PRIMARY KEY (building_type_id, level),
    CONSTRAINT fk_building_level_type FOREIGN KEY (building_type_id) REFERENCES cfg_building(id),
    CONSTRAINT ck_building_level CHECK (level > 0 AND duration_seconds > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='建筑等级数值';

CREATE TABLE cfg_troop (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    faction_id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(32) NOT NULL,
    name VARCHAR(64) NOT NULL,
    unit_class TINYINT UNSIGNED NOT NULL COMMENT '1步兵 2远程 3骑兵 4法师 5攻城 6拓荒',
    attack INT UNSIGNED NOT NULL,
    defense INT UNSIGNED NOT NULL,
    speed_tiles_per_hour DECIMAL(10,3) NOT NULL,
    carry_capacity BIGINT UNSIGNED NOT NULL COMMENT '微单位',
    cost JSON NOT NULL COMMENT '单个单位的五类资源成本，微单位整数',
    train_seconds INT UNSIGNED NOT NULL COMMENT '单个单位基础训练时长，秒',
    training_building_type_id BIGINT UNSIGNED NOT NULL,
    requirements JSON NOT NULL,
    asset_key VARCHAR(128) NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY uk_troop_code (ruleset_id, code),
    CONSTRAINT fk_troop_ruleset FOREIGN KEY (ruleset_id) REFERENCES cfg_ruleset(id),
    CONSTRAINT fk_troop_faction FOREIGN KEY (ruleset_id, faction_id) REFERENCES cfg_faction(ruleset_id, id),
    CONSTRAINT fk_troop_training_building FOREIGN KEY (training_building_type_id) REFERENCES cfg_building(id),
    CONSTRAINT ck_troop_params CHECK (unit_class BETWEEN 1 AND 6 AND speed_tiles_per_hour > 0 AND train_seconds > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='兵种定义';

-- ===== 2. 账号、世界与地图 =====
CREATE TABLE player (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    external_uid VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT '账号系统唯一标识',
    nickname VARCHAR(64) NOT NULL,
    avatar_url VARCHAR(512) NOT NULL DEFAULT '',
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1正常 2禁用',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_player_external_uid (external_uid),
    CONSTRAINT ck_player_status CHECK (status IN (1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='账号';

CREATE TABLE game_world (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(64) NOT NULL,
    map_width SMALLINT UNSIGNED NOT NULL DEFAULT 128,
    map_height SMALLINT UNSIGNED NOT NULL DEFAULT 128,
    map_seed BIGINT NOT NULL DEFAULT 0,
    speed_multiplier DECIMAL(6,2) NOT NULL DEFAULT 1.00,
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0筹备 1运行 2维护暂停 3结束',
    start_at DATETIME NOT NULL,
    end_at DATETIME NULL,
    processed_through_at DATETIME NULL COMMENT '最后成功处理的游戏逻辑时间；非实际时间',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_world_ruleset_id (id, ruleset_id),
    CONSTRAINT fk_world_ruleset FOREIGN KEY (ruleset_id) REFERENCES cfg_ruleset(id),
    CONSTRAINT ck_world_params CHECK (map_width > 0 AND map_height > 0 AND speed_multiplier > 0 AND status IN (0,1,2,3)),
    CONSTRAINT ck_world_dates CHECK (end_at IS NULL OR end_at > start_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='游戏世界/赛季，亦作为MVP写入锁';

CREATE TABLE world_player (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    player_id BIGINT UNSIGNED NOT NULL,
    faction_id BIGINT UNSIGNED NOT NULL,
    lord_name VARCHAR(64) NOT NULL,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1活跃 2禁用',
    joined_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_world_player (world_id, player_id),
    UNIQUE KEY uk_world_player_id (world_id, id),
    UNIQUE KEY uk_world_lord (world_id, lord_name),
    CONSTRAINT fk_wp_world FOREIGN KEY (world_id, ruleset_id) REFERENCES game_world(id, ruleset_id),
    CONSTRAINT fk_wp_player FOREIGN KEY (player_id) REFERENCES player(id),
    CONSTRAINT fk_wp_faction FOREIGN KEY (ruleset_id, faction_id) REFERENCES cfg_faction(ruleset_id, id),
    CONSTRAINT ck_wp_status CHECK (status IN (1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='玩家在独立世界中的领主身份';

CREATE TABLE map_tile (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    x SMALLINT UNSIGNED NOT NULL,
    y SMALLINT UNSIGNED NOT NULL,
    terrain_type TINYINT UNSIGNED NOT NULL COMMENT '1平原 2森林 3丘陵 4山地 5河流 6荒地',
    can_found_city BOOLEAN NOT NULL DEFAULT FALSE,
    resource_bonus JSON NOT NULL COMMENT '地块资源加成，由应用校验',
    PRIMARY KEY (id),
    UNIQUE KEY uk_tile_coord (world_id, x, y),
    UNIQUE KEY uk_world_tile_id (world_id, id),
    CONSTRAINT fk_tile_world FOREIGN KEY (world_id) REFERENCES game_world(id),
    CONSTRAINT ck_terrain CHECK (terrain_type BETWEEN 1 AND 6 AND can_found_city IN (0,1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='静态地块，坐标从0开始';

CREATE TABLE city (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    tile_id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(64) NOT NULL,
    is_capital BOOLEAN NOT NULL DEFAULT FALSE,
    capital_owner_id BIGINT UNSIGNED GENERATED ALWAYS AS (CASE WHEN is_capital = 1 THEN world_player_id ELSE NULL END) STORED,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1正常 2冻结；MVP不销毁城镇',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_city_tile (tile_id),
    UNIQUE KEY uk_city_world_id (world_id, id),
    UNIQUE KEY uk_city_world_tile_id (world_id, tile_id, id),
    UNIQUE KEY uk_city_world_owner_id (world_id, world_player_id, id),
    UNIQUE KEY uk_city_capital (capital_owner_id),
    KEY idx_city_owner (world_id, world_player_id),
    CONSTRAINT fk_city_owner FOREIGN KEY (world_id, world_player_id) REFERENCES world_player(world_id, id),
    CONSTRAINT fk_city_tile FOREIGN KEY (world_id, tile_id) REFERENCES map_tile(world_id, id),
    CONSTRAINT ck_city_flags CHECK (is_capital IN (0,1) AND status IN (1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='城镇；地块占用以本表为唯一事实来源';

-- ===== 3. 城镇经营、驻军与异步生产订单 =====
CREATE TABLE city_resource (
    city_id BIGINT UNSIGNED NOT NULL,
    wood BIGINT UNSIGNED NOT NULL DEFAULT 0,
    stone BIGINT UNSIGNED NOT NULL DEFAULT 0,
    iron BIGINT UNSIGNED NOT NULL DEFAULT 0,
    food BIGINT UNSIGNED NOT NULL DEFAULT 0,
    crystal BIGINT UNSIGNED NOT NULL DEFAULT 0,
    wood_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    stone_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    iron_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    food_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    crystal_rate BIGINT UNSIGNED NOT NULL DEFAULT 0,
    warehouse_capacity BIGINT UNSIGNED NOT NULL COMMENT '木材、石料、铁矿分别适用此单项上限',
    granary_capacity BIGINT UNSIGNED NOT NULL,
    crystal_capacity BIGINT UNSIGNED NOT NULL,
    settled_at DATETIME NOT NULL COMMENT '资源上次逻辑结算时间，UTC',
    PRIMARY KEY (city_id),
    CONSTRAINT fk_resource_city FOREIGN KEY (city_id) REFERENCES city(id),
    CONSTRAINT ck_resource_capacity CHECK (wood <= warehouse_capacity AND stone <= warehouse_capacity AND iron <= warehouse_capacity AND food <= granary_capacity AND crystal <= crystal_capacity)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='资源余额与当前生产率，按时间差惰性计算';

CREATE TABLE city_building (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    city_id BIGINT UNSIGNED NOT NULL,
    building_type_id BIGINT UNSIGNED NOT NULL,
    slot_no SMALLINT UNSIGNED NOT NULL,
    level SMALLINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0未建成，1以上为已生效等级',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_building_slot (city_id, slot_no),
    UNIQUE KEY uk_city_building_type (city_id, building_type_id) COMMENT 'MVP同类型建筑仅一座',
    UNIQUE KEY uk_city_building_id (city_id, id),
    CONSTRAINT fk_cb_city FOREIGN KEY (city_id) REFERENCES city(id),
    CONSTRAINT fk_cb_type FOREIGN KEY (building_type_id) REFERENCES cfg_building(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='建筑实例，仅保存已生效等级';

CREATE TABLE city_troop (
    city_id BIGINT UNSIGNED NOT NULL,
    troop_type_id BIGINT UNSIGNED NOT NULL,
    quantity BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '城镇可用驻军，不包含已派出部队',
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (city_id, troop_type_id),
    CONSTRAINT fk_ct_city FOREIGN KEY (city_id) REFERENCES city(id),
    CONSTRAINT fk_ct_type FOREIGN KEY (troop_type_id) REFERENCES cfg_troop(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='按兵种聚合的驻军';

CREATE TABLE game_order (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    city_id BIGINT UNSIGNED NOT NULL,
    queue_type TINYINT UNSIGNED NOT NULL COMMENT '1建筑队列 2训练队列',
    order_type TINYINT UNSIGNED NOT NULL COMMENT '1建造 2升级 3训练',
    building_id BIGINT UNSIGNED NULL COMMENT '建造/升级目标实例',
    troop_type_id BIGINT UNSIGNED NULL COMMENT '训练兵种',
    expected_level SMALLINT UNSIGNED NULL COMMENT '建筑完成前预期等级',
    target_level SMALLINT UNSIGNED NULL,
    quantity BIGINT UNSIGNED NULL COMMENT '训练数量，一次性在批次完成后入库',
    cost_snapshot JSON NOT NULL COMMENT '提交时已扣除的五类资源成本',
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0待完成（由start_at区分排队与执行中） 1完成',
    start_at DATETIME NOT NULL,
    finish_at DATETIME NOT NULL,
    completed_at DATETIME NULL COMMENT '游戏生效时间，应等于finish_at',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_order_queue (city_id, queue_type, status, finish_at, id),
    KEY idx_order_world (world_id, status, finish_at),
    CONSTRAINT fk_order_city FOREIGN KEY (world_id, city_id) REFERENCES city(world_id, id),
    CONSTRAINT fk_order_building FOREIGN KEY (city_id, building_id) REFERENCES city_building(city_id, id),
    CONSTRAINT fk_order_troop FOREIGN KEY (troop_type_id) REFERENCES cfg_troop(id),
    CONSTRAINT ck_order_time CHECK (finish_at > start_at AND status IN (0,1) AND ((status = 0 AND completed_at IS NULL) OR (status = 1 AND completed_at IS NOT NULL AND completed_at = finish_at))),
    CONSTRAINT ck_order_shape CHECK (
      (queue_type = 1 AND order_type IN (1,2) AND building_id IS NOT NULL AND troop_type_id IS NULL
        AND expected_level IS NOT NULL AND target_level IS NOT NULL AND target_level = expected_level + 1
        AND ((order_type = 1 AND expected_level = 0) OR (order_type = 2 AND expected_level > 0)) AND quantity IS NULL)
      OR
      (queue_type = 2 AND order_type = 3 AND building_id IS NULL AND troop_type_id IS NOT NULL
        AND expected_level IS NULL AND target_level IS NULL AND quantity IS NOT NULL AND quantity > 0)
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='建筑与训练订单；MVP不取消，入队即扣费';

-- ===== 4. 行军与战斗 =====
CREATE TABLE army_march (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    source_city_id BIGINT UNSIGNED NOT NULL,
    target_tile_id BIGINT UNSIGNED NOT NULL,
    target_city_id BIGINT UNSIGNED NULL COMMENT '目的地已有城镇时填写',
    march_type TINYINT UNSIGNED NOT NULL COMMENT '1攻击 2掠夺 3侦察 4建城',
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0出征 1返回中 2完成',
    departure_at DATETIME NOT NULL,
    arrival_at DATETIME NOT NULL,
    return_at DATETIME NULL,
    completed_at DATETIME NULL,
    loot_wood BIGINT UNSIGNED NOT NULL DEFAULT 0,
    loot_stone BIGINT UNSIGNED NOT NULL DEFAULT 0,
    loot_iron BIGINT UNSIGNED NOT NULL DEFAULT 0,
    loot_food BIGINT UNSIGNED NOT NULL DEFAULT 0,
    loot_crystal BIGINT UNSIGNED NOT NULL DEFAULT 0,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_march_world_id (world_id, id),
    KEY idx_march_player (world_id, world_player_id, status, arrival_at),
    KEY idx_march_target (world_id, target_tile_id, status, arrival_at),
    CONSTRAINT fk_march_owner FOREIGN KEY (world_id, world_player_id) REFERENCES world_player(world_id, id),
    CONSTRAINT fk_march_source FOREIGN KEY (world_id, world_player_id, source_city_id) REFERENCES city(world_id, world_player_id, id),
    CONSTRAINT fk_march_tile FOREIGN KEY (world_id, target_tile_id) REFERENCES map_tile(world_id, id),
    CONSTRAINT fk_march_target FOREIGN KEY (world_id, target_tile_id, target_city_id) REFERENCES city(world_id, tile_id, id),
    CONSTRAINT ck_march_params CHECK (march_type IN (1,2,3,4) AND status IN (0,1,2) AND arrival_at > departure_at AND (return_at IS NULL OR return_at > arrival_at)),
    CONSTRAINT ck_march_state CHECK ((status = 0 AND completed_at IS NULL AND return_at IS NULL) OR (status = 1 AND return_at IS NOT NULL AND completed_at IS NULL) OR (status = 2 AND completed_at IS NOT NULL)),
    CONSTRAINT ck_march_target_type CHECK ((march_type = 4 AND target_city_id IS NULL) OR (march_type IN (1,2,3) AND target_city_id IS NOT NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='部队出征与返回，途中战利品作为真实库存';

CREATE TABLE march_troop (
    march_id BIGINT UNSIGNED NOT NULL,
    troop_type_id BIGINT UNSIGNED NOT NULL,
    initial_quantity BIGINT UNSIGNED NOT NULL,
    quantity BIGINT UNSIGNED NOT NULL COMMENT '当前存活/尚未返回的兵力，完成后清零',
    PRIMARY KEY (march_id, troop_type_id),
    CONSTRAINT fk_mt_march FOREIGN KEY (march_id) REFERENCES army_march(id),
    CONSTRAINT fk_mt_troop FOREIGN KEY (troop_type_id) REFERENCES cfg_troop(id),
    CONSTRAINT ck_mt_quantity CHECK (initial_quantity > 0 AND quantity <= initial_quantity)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='行军兵力明细';

CREATE TABLE battle_report (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    march_id BIGINT UNSIGNED NOT NULL,
    ruleset_id BIGINT UNSIGNED NOT NULL,
    attacker_id BIGINT UNSIGNED NOT NULL COMMENT '世界玩家ID',
    defender_id BIGINT UNSIGNED NOT NULL COMMENT '世界玩家ID',
    attacker_city_id BIGINT UNSIGNED NOT NULL,
    defender_city_id BIGINT UNSIGNED NOT NULL,
    report_type TINYINT UNSIGNED NOT NULL COMMENT '1攻击 2掠夺 3侦察',
    result TINYINT UNSIGNED NOT NULL COMMENT '1进攻方胜 2防守方胜 3平局 4侦察成功 5侦察失败',
    attacker_snapshot JSON NOT NULL,
    defender_snapshot JSON NOT NULL,
    casualties JSON NOT NULL,
    loot JSON NOT NULL,
    combat_log JSON NOT NULL COMMENT '确定性战斗回放数据，不存视频',
    random_seed BIGINT UNSIGNED NOT NULL COMMENT '若算法含随机，则按此种子复现',
    battle_at DATETIME NOT NULL COMMENT '逻辑到达时间',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_report_march (march_id),
    KEY idx_report_attacker (world_id, attacker_id, battle_at, id),
    KEY idx_report_defender (world_id, defender_id, battle_at, id),
    CONSTRAINT fk_report_world FOREIGN KEY (world_id, ruleset_id) REFERENCES game_world(id, ruleset_id),
    CONSTRAINT fk_report_march FOREIGN KEY (world_id, march_id) REFERENCES army_march(world_id, id),
    CONSTRAINT fk_report_attack_city FOREIGN KEY (world_id, attacker_id, attacker_city_id) REFERENCES city(world_id, world_player_id, id),
    CONSTRAINT fk_report_defend_city FOREIGN KEY (world_id, defender_id, defender_city_id) REFERENCES city(world_id, world_player_id, id),
    CONSTRAINT ck_report_result CHECK ((report_type IN (1,2) AND result IN (1,2,3)) OR (report_type = 3 AND result IN (4,5)))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='不可变战报快照；无城镇占领，历史所有者关系稳定';

-- ===== 5. 联盟 =====
CREATE TABLE alliance (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(64) NOT NULL,
    tag VARCHAR(16) NOT NULL,
    leader_id BIGINT UNSIGNED NOT NULL,
    description VARCHAR(1024) NOT NULL DEFAULT '',
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1有效 2解散',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_alliance_world_id (world_id, id),
    UNIQUE KEY uk_alliance_name (world_id, name),
    UNIQUE KEY uk_alliance_tag (world_id, tag),
    CONSTRAINT fk_alliance_leader FOREIGN KEY (world_id, leader_id) REFERENCES world_player(world_id, id),
    CONSTRAINT ck_alliance_status CHECK (status IN (1,2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='联盟；盟主成员一致性由事务维护';

CREATE TABLE alliance_member (
    world_id BIGINT UNSIGNED NOT NULL,
    alliance_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    role TINYINT UNSIGNED NOT NULL COMMENT '1盟主 2官员 3普通成员',
    joined_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (alliance_id, world_player_id),
    UNIQUE KEY uk_alliance_member_player (world_player_id),
    CONSTRAINT fk_am_alliance FOREIGN KEY (world_id, alliance_id) REFERENCES alliance(world_id, id),
    CONSTRAINT fk_am_player FOREIGN KEY (world_id, world_player_id) REFERENCES world_player(world_id, id),
    CONSTRAINT ck_am_role CHECK (role IN (1,2,3))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='当前联盟成员；一人同一世界只能加入一个联盟';

-- ===== 6. 全局事件、指令幂等、资源审计 =====
CREATE TABLE world_event (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    event_type SMALLINT UNSIGNED NOT NULL COMMENT '1建筑完成 2训练完成 3行军到达 4返回到达',
    subject_type TINYINT UNSIGNED NOT NULL COMMENT '1 game_order 2 army_march',
    subject_id BIGINT UNSIGNED NOT NULL,
    due_at DATETIME NOT NULL COMMENT '游戏逻辑生效时间，不因重试而改变',
    priority SMALLINT UNSIGNED NOT NULL COMMENT '同秒先建筑、再训练、再返回、再行军到达；数值越小越优先',
    status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0待执行 1完成 2终止失败（阻塞该世界后续逻辑事件）',
    retry_count INT UNSIGNED NOT NULL DEFAULT 0,
    retry_after DATETIME(3) NULL,
    last_error VARCHAR(1024) NOT NULL DEFAULT '',
    processed_at DATETIME(3) NULL COMMENT '实际提交完成的时间',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_event_subject (event_type, subject_type, subject_id),
    KEY idx_event_due (world_id, status, due_at, priority, id),
    CONSTRAINT fk_event_world FOREIGN KEY (world_id) REFERENCES game_world(id),
    CONSTRAINT ck_event_type CHECK ((subject_type = 1 AND event_type IN (1,2)) OR (subject_type = 2 AND event_type IN (3,4))),
    CONSTRAINT ck_event_priority CHECK ((event_type = 1 AND priority = 10) OR (event_type = 2 AND priority = 20) OR (event_type = 4 AND priority = 30) OR (event_type = 3 AND priority = 40)),
    CONSTRAINT ck_event_status CHECK (status IN (0,1,2) AND ((status = 1 AND processed_at IS NOT NULL) OR (status <> 1 AND processed_at IS NULL)))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='持久化未来事件；多态关联由服务端检查世界一致性';

CREATE TABLE command_request (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    command_type SMALLINT UNSIGNED NOT NULL,
    payload_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '含指令类型的规范化参数SHA-256',
    effective_at DATETIME NOT NULL COMMENT '指令游戏逻辑时间',
    result JSON NOT NULL COMMENT '成功响应或稳定业务拒绝响应',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_command_request (world_player_id, request_id),
    KEY idx_command_world (world_id, effective_at, id),
    CONSTRAINT fk_command_player FOREIGN KEY (world_id, world_player_id) REFERENCES world_player(world_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='玩家变更指令幂等记录，与业务状态原子提交';

CREATE TABLE resource_ledger (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    city_id BIGINT UNSIGNED NOT NULL,
    resource_type TINYINT UNSIGNED NOT NULL COMMENT '1木材 2石料 3铁矿 4粮食 5魔晶',
    source_type TINYINT UNSIGNED NOT NULL COMMENT '1玩家指令 2世界事件 3城镇初始化',
    source_id BIGINT UNSIGNED NOT NULL COMMENT '对应command_request.id、world_event.id或city.id',
    line_no SMALLINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '同一来源同资源多次变动的序号',
    reason TINYINT UNSIGNED NOT NULL COMMENT '1产出结算 2订单扣费 3被掠夺 4战利品入库 5建城初始化',
    delta BIGINT NOT NULL COMMENT '实际入账变化，微单位；正负均可',
    balance_before BIGINT UNSIGNED NOT NULL,
    balance_after BIGINT UNSIGNED NOT NULL,
    effective_at DATETIME NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_ledger_source (city_id, source_type, source_id, resource_type, line_no),
    KEY idx_ledger_city (world_id, city_id, effective_at, id),
    CONSTRAINT fk_ledger_city FOREIGN KEY (world_id, city_id) REFERENCES city(world_id, id),
    CONSTRAINT ck_ledger_params CHECK (resource_type BETWEEN 1 AND 5 AND source_type IN (1,2,3) AND reason BETWEEN 1 AND 5 AND line_no > 0 AND delta <> 0),
    CONSTRAINT ck_ledger_balance CHECK (CAST(balance_after AS DECIMAL(21,0)) - CAST(balance_before AS DECIMAL(21,0)) = delta)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='资源实际变动流水，与余额同事务；只读预览不落流水';

-- ===== 7. 必须在 Go 服务中实现的跨表约束 / 事务契约 =====
-- A. 地块坐标与世界边界、可建城地形、配置所属规则集/阵营、建筑前置条件与最大等级在应用层校验。
-- B. 任何写入世界的指令/Worker：事务内先 SELECT id FROM game_world WHERE id=? FOR UPDATE。
--    指令时间只能取服务端时间（秒），且不得早于已结算逻辑时间。
--    查询未完成事件按 (due_at, priority, id) 选择最早一个；同秒事件优先于同秒的新玩家指令。
--    若有提前或同秒到期事件，先结算它们，再接受后续变更指令；大量积压时返回可重试错误。
--    不能用 retry_after 过滤或跳过队头：早期事件失败时阻塞该世界后续写入，重试/修复后恢复。
--    所有状态变更、战报、资源流水、后续事件创建、幂等结果均与当前事件完成标记在单事务提交。
--    成功的世界变更同时推进processed_through_at（事件时间或指令时间），不得回退。
--    status=2 的事件属于未完成状态；即使查询走 status=0 索引，也必须检查失败事件，禁止越过逻辑时间。
--    维护暂停表示停止接受/处理指令，不冻结墙钟；恢复时按逻辑时间补算；赛季结束拒绝新指令。
-- C. 资源计算：new=min(cap, old + elapsed_seconds * rate)，使用溢出安全运算。
--    所有余额上限控制在 signed BIGINT 最大值以内，以确保流水delta可表示。
--    修改产量/容量前结算至事件逻辑时间；写入余额时更新 settled_at；只读查询不写数据库。
--    如果存在未处理的更早产量变化事件，读取结果只能标记为预估值或先触发结算；不可提前落库。
--    粮食暂不按军队持续消耗，固定点资源小数部分必须保留。溢出资源不计入最终实际入账。
-- D. 建造/升级/训练：提交时扣费；每城两条串行队列，队列之间并行。
--    start=max(指令时间, 同队列上一待完成订单finish_at)，finish=start+已固定时长。
--    同建筑未完成订单存在时拒绝再次提交；第一版训练整批完成，不按单个士兵逐步发放，不支持取消。
--    game_order 成功完成必须设置 completed_at=finish_at，并更新世界事件。
-- E. 派兵：事务内扣减驻军并新增 march_troop，计算到达时间、建立出征事件；途中不更新坐标。
--    第一版出征只以实际驻军防守，不做援军、攻城占领或城镇销毁。
--    战斗结算用 arrival_at；生成唯一战报，扣减双方兵力/守方资源，战利品进入行军库存。
--    返程在逻辑 return_at 结算剩余兵力及战利品；清零未返回兵力与战利品，状态变为完成。
--    建城需一支拓荒部队且目标地块可建，抵达时再次检查空地；建城成功消耗拓荒队并初始化城镇；失败返回。
-- F. 为避免双重归属，一个地块只允许一座城镇，一个世界玩家至多一个首都；注册世界时原子创建首都。
--    地块占用通过 city.tile_id 查询，不在 map_tile 中重复写入 occupant_id。
-- G. JSON仅用于配置、成本/战报/响应快照，写入前验证固定键集合和数值类型；核心实时库存、兵力使用类型化字段。
-- H. command_request 幂等键冲突需核对 hash；重复请求返回原结果，不再执行。
--    如流水需要引用新指令ID，在同一事务先插入暂存result={}取得ID，再更新最终result；不得提交暂存结果。
--    加入世界依靠uk_world_player幂等，并在同一事务初始化首都及其资源，可使用source_type=3记初始化流水。
--    transient error 不作为稳定业务拒绝写入幂等表；稳定拒绝只写结果，不提交部分业务变更。
-- I. world_event 多态subject需校验目标存在且同属world；完成事件不物理删除，便于重放与排查。
-- J. 所有数值、资源产量倍率、事件优先级、战斗算法由规则版本与服务端实现共同约束；本DDL不包含数值初始化。
