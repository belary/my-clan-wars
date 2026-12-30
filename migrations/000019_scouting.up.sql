-- Limits are world policy. Each source city owns its own two pools.
ALTER TABLE game_world
 ADD scout_limit TINYINT UNSIGNED NOT NULL DEFAULT 3 COMMENT '每城侦察队上限',
 ADD attack_limit TINYINT UNSIGNED NOT NULL DEFAULT 5 COMMENT '每城攻击队上限',
 ADD CONSTRAINT ck_march_limits CHECK (scout_limit > 0 AND attack_limit > 0);

-- Existing v18 marches keep slot one. A returning march still occupies its
-- slot. Only outbound attacks reserve the target until combat sets cooldown.
ALTER TABLE army_march
 DROP INDEX uk_march_active_city,
 DROP CHECK ck_march_target_type,
 ADD march_slot TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '同类队伍在出发城的名额',
 ADD is_scout TINYINT UNSIGNED GENERATED ALWAYS AS (march_type=3) STORED,
 ADD outbound_attack_tile BIGINT UNSIGNED GENERATED ALWAYS AS
 (CASE WHEN status=0 AND march_type IN (1,2,5) THEN target_tile_id ELSE NULL END) STORED,
 ADD CONSTRAINT ck_march_slot CHECK (march_slot > 0),
 ADD CONSTRAINT ck_march_target_type CHECK ((march_type IN (4,5) AND target_city_id IS NULL)
 OR (march_type IN (1,2) AND target_city_id IS NOT NULL) OR march_type=3),
 ADD UNIQUE KEY uk_march_active_slot (world_id,active_source_city_id,is_scout,march_slot),
 ADD UNIQUE KEY uk_outbound_attack (world_id,world_player_id,outbound_attack_tile);

ALTER TABLE battle_report
 DROP CHECK ck_report_defender,
 ADD CONSTRAINT ck_report_defender CHECK (
 (report_type IN (3,4) AND defender_id IS NULL AND defender_city_id IS NULL)
 OR (report_type IN (1,2,3) AND defender_id IS NOT NULL AND defender_city_id IS NOT NULL));
