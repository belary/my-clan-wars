ALTER TABLE game_world
 ADD march_enabled TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '行军试验接单开关，默认关闭',
 ADD CONSTRAINT ck_world_march CHECK (march_enabled IN (0,1));

ALTER TABLE army_march
 ADD command_request_id BIGINT UNSIGNED NOT NULL COMMENT '原出征受理请求',
 ADD terms_snapshot JSON NOT NULL COMMENT '规则版本、兵种属性与往返条款',
 ADD return_result JSON NULL COMMENT '归队数量、实收与溢出',
 ADD loot_clay BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '在途黏土微单位',
 ADD loot_crop BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '在途粮食微单位',
 ADD active_source_city_id BIGINT UNSIGNED GENERATED ALWAYS AS (CASE WHEN status IN (0,1) THEN source_city_id ELSE NULL END) STORED COMMENT '活动队伍的出发城',
 ADD UNIQUE KEY uk_march_request (command_request_id),
 ADD UNIQUE KEY uk_march_active_city (world_id,active_source_city_id),
 ADD KEY idx_march_target_city (world_id,target_city_id,status,arrival_at,id),
 ADD CONSTRAINT ck_march_terms CHECK (JSON_TYPE(terms_snapshot)='OBJECT' AND (return_result IS NULL OR JSON_TYPE(return_result)='OBJECT'));

ALTER TABLE world_event
 ADD peer_city_id BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '到达事件的第二参与城，其他为0',
 ADD KEY idx_peer_city_head (world_id,peer_city_id,status,due_at,priority,id),
 ADD CONSTRAINT ck_event_peer CHECK ((event_type=3 AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id) OR (event_type<>3 AND peer_city_id=0));

ALTER TABLE city_mist_stock
 ADD active_march JSON NULL COMMENT '本城在途活兵与下一事件摘要',
 ADD CONSTRAINT ck_city_march CHECK (active_march IS NULL OR JSON_TYPE(active_march)='OBJECT');
