ALTER TABLE alliance
 ADD COLUMN invited_member_id BIGINT UNSIGNED NULL,
 ADD INDEX idx_alliance_invitation (world_id,invited_member_id,status);

CREATE TABLE city_reinforcement (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 world_id BIGINT UNSIGNED NOT NULL,
 alliance_id BIGINT UNSIGNED NOT NULL,
 source_city_id BIGINT UNSIGNED NOT NULL,
 target_city_id BIGINT UNSIGNED NOT NULL,
 source_member_id BIGINT UNSIGNED NOT NULL,
 target_member_id BIGINT UNSIGNED NOT NULL,
 troop_type_id BIGINT UNSIGNED NOT NULL,
 upkeep BIGINT NOT NULL,
 initial_quantity BIGINT NOT NULL,
 quantity BIGINT NOT NULL,
 departure_at DATETIME NOT NULL,
 arrival_at DATETIME NOT NULL,
 leave_at DATETIME NOT NULL,
 return_at DATETIME NOT NULL,
 settled_at DATETIME NULL,
 active_alliance_id BIGINT UNSIGNED GENERATED ALWAYS AS (IF(settled_at IS NULL,alliance_id,NULL)) STORED,
 UNIQUE KEY uk_reinforcement_active (active_alliance_id),
 KEY idx_reinforcement_source (world_id,source_city_id,settled_at),
 KEY idx_reinforcement_target (world_id,target_city_id,settled_at),
 CONSTRAINT ck_reinforcement_roster CHECK (source_city_id<>target_city_id AND source_member_id<>target_member_id
   AND initial_quantity>0 AND quantity BETWEEN 0 AND initial_quantity AND upkeep>0 AND initial_quantity<=9223372036854775807 DIV upkeep),
 CONSTRAINT ck_reinforcement_time CHECK (departure_at<arrival_at AND arrival_at<=leave_at AND leave_at<return_at
   AND (settled_at IS NULL OR settled_at=return_at))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

ALTER TABLE world_event
 DROP CHECK ck_event_type,
 DROP CHECK ck_event_priority,
 DROP CHECK ck_event_peer,
 ADD CONSTRAINT ck_event_type CHECK ((subject_type=1 AND event_type IN (1,2)) OR (subject_type=2 AND event_type IN (3,4,5))
   OR (subject_type=3 AND event_type=6)),
 ADD CONSTRAINT ck_event_priority CHECK ((event_type=1 AND priority=10) OR (event_type=2 AND priority=20)
   OR (event_type IN (4,6) AND priority=30) OR (event_type IN (3,5) AND priority=40)),
 ADD CONSTRAINT ck_event_peer CHECK ((event_type IN (3,6) AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id)
   OR (event_type=5 AND city_id>0 AND peer_city_id=0) OR (event_type NOT IN (3,5,6) AND peer_city_id=0));

-- Historical combat reports have no reinforcement. This index serves the owner's own combat summaries.
ALTER TABLE battle_report
 ADD COLUMN reinforcement_id BIGINT UNSIGNED NULL,
 ADD INDEX idx_report_reinforcement (world_id,reinforcement_id,battle_at,id);
