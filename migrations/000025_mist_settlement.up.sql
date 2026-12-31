CREATE TABLE mist_settlement (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 world_id BIGINT UNSIGNED NOT NULL,
 world_player_id BIGINT UNSIGNED NOT NULL,
 city_id BIGINT UNSIGNED NOT NULL,
 tile_id BIGINT UNSIGNED NOT NULL,
 departed_at DATETIME NOT NULL,
 arrival_at DATETIME NOT NULL,
 return_at DATETIME NOT NULL,
 cargo JSON NOT NULL,
 status TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0去程 1返程 2已建城 3已归队',
 new_city_id BIGINT UNSIGNED NULL,
 return_result JSON NULL,
 active_member_id BIGINT UNSIGNED GENERATED ALWAYS AS (IF(status IN (0,1),world_player_id,NULL)) STORED,
 UNIQUE KEY uk_settlement_active (active_member_id),
 KEY idx_settlement_city (world_id,city_id,id),
 KEY idx_settlement_tile (world_id,tile_id,status,arrival_at),
 CONSTRAINT ck_settlement_time CHECK (departed_at<arrival_at AND arrival_at<return_at),
 CONSTRAINT ck_settlement_result CHECK (
   (status IN (0,1) AND new_city_id IS NULL AND return_result IS NULL)
   OR (status=2 AND new_city_id IS NOT NULL AND return_result IS NULL)
   OR (status=3 AND new_city_id IS NULL AND return_result IS NOT NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

ALTER TABLE world_event
 DROP CHECK ck_event_type,
 DROP CHECK ck_event_priority,
 DROP CHECK ck_event_peer,
 ADD CONSTRAINT ck_event_type CHECK ((subject_type=1 AND event_type IN (1,2)) OR (subject_type=2 AND event_type IN (3,4,5))
   OR (subject_type=3 AND event_type=6) OR (subject_type=4 AND event_type IN (7,8))),
 ADD CONSTRAINT ck_event_priority CHECK ((event_type=1 AND priority=10) OR (event_type=2 AND priority=20)
   OR (event_type IN (4,6,8) AND priority=30) OR (event_type IN (3,5,7) AND priority=40)),
 ADD CONSTRAINT ck_event_peer CHECK ((event_type IN (3,6) AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id)
   OR (event_type IN (5,7,8) AND city_id>0 AND peer_city_id=0) OR (event_type IN (1,2,4) AND peer_city_id=0));
