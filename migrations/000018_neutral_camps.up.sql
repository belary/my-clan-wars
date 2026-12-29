-- Camp expeditions and arrivals use their own types. Existing player rows
-- keep the same target and participant constraints.
ALTER TABLE army_march
 DROP CHECK ck_march_params,
 DROP CHECK ck_march_target_type,
 MODIFY march_type TINYINT UNSIGNED NOT NULL COMMENT '1攻击 2掠夺 3侦察 4建城 5讨伐营地',
 ADD CONSTRAINT ck_march_params CHECK (march_type IN (1,2,3,4,5) AND status IN (0,1,2) AND arrival_at > departure_at AND (return_at IS NULL OR return_at > arrival_at)),
 ADD CONSTRAINT ck_march_target_type CHECK ((march_type IN (4,5) AND target_city_id IS NULL) OR (march_type IN (1,2,3) AND target_city_id IS NOT NULL)),
 ADD KEY idx_march_camp (world_id,world_player_id,march_type,target_tile_id);

ALTER TABLE battle_report
 DROP CHECK ck_report_result,
 MODIFY defender_id BIGINT UNSIGNED NULL COMMENT '防守方世界成员 ID，营地为空',
 MODIFY defender_city_id BIGINT UNSIGNED NULL COMMENT '防守城市 ID，营地为空',
 MODIFY report_type TINYINT UNSIGNED NOT NULL COMMENT '1攻击 2掠夺 3侦察 4营地',
 ADD CONSTRAINT ck_report_result CHECK ((report_type IN (1,2,4) AND result IN (1,2,3)) OR (report_type=3 AND result IN (4,5))),
 ADD CONSTRAINT ck_report_defender CHECK ((report_type=4 AND defender_id IS NULL AND defender_city_id IS NULL) OR (report_type<>4 AND defender_id IS NOT NULL AND defender_city_id IS NOT NULL));

ALTER TABLE world_event
 DROP CHECK ck_event_type,
 DROP CHECK ck_event_priority,
 DROP CHECK ck_event_peer,
 MODIFY event_type SMALLINT UNSIGNED NOT NULL COMMENT '1建筑完成 2训练完成 3行军到达 4返回到达 5营地到达',
 ADD CONSTRAINT ck_event_type CHECK ((subject_type=1 AND event_type IN (1,2)) OR (subject_type=2 AND event_type IN (3,4,5))),
 ADD CONSTRAINT ck_event_priority CHECK ((event_type=1 AND priority=10) OR (event_type=2 AND priority=20) OR (event_type=4 AND priority=30) OR (event_type IN (3,5) AND priority=40)),
 ADD CONSTRAINT ck_event_peer CHECK ((event_type=3 AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id)
 OR (event_type=5 AND city_id>0 AND peer_city_id=0) OR (event_type NOT IN (3,5) AND peer_city_id=0));
