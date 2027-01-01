CREATE TABLE mist_troop_transfer (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 world_id BIGINT UNSIGNED NOT NULL,
 member_id BIGINT UNSIGNED NOT NULL,
 source_city_id BIGINT UNSIGNED NOT NULL,
 target_city_id BIGINT UNSIGNED NOT NULL,
 target_occupation BIGINT UNSIGNED NOT NULL,
 command_id BIGINT UNSIGNED NOT NULL,
 roster JSON NOT NULL,
 upkeep BIGINT UNSIGNED NOT NULL,
 departed_at DATETIME NOT NULL,
 arrival_at DATETIME NOT NULL,
 return_at DATETIME NULL,
 settled_at DATETIME NULL,
 status ENUM('outbound','returning','stationed','returned') NOT NULL,
 reason ENUM('target_occupied','insufficient_crop') NULL,
 active_member_id BIGINT UNSIGNED GENERATED ALWAYS AS (IF(settled_at IS NULL,member_id,NULL)) STORED,
 UNIQUE KEY uk_transfer_command (command_id),
 UNIQUE KEY uk_transfer_active (world_id,active_member_id),
 KEY idx_transfer_source (world_id,source_city_id,settled_at),
 KEY idx_transfer_history (world_id,member_id,id),
 CONSTRAINT ck_transfer_route CHECK (source_city_id<>target_city_id AND upkeep>0 AND departed_at<arrival_at),
 CONSTRAINT ck_transfer_status CHECK (
  (status='outbound' AND return_at IS NULL AND settled_at IS NULL AND reason IS NULL) OR
  (status='returning' AND return_at IS NOT NULL AND return_at>arrival_at AND settled_at IS NULL AND reason IS NOT NULL) OR
  (status='stationed' AND return_at IS NULL AND settled_at IS NOT NULL AND settled_at=arrival_at AND reason IS NULL) OR
  (status='returned' AND return_at IS NOT NULL AND return_at>arrival_at AND settled_at IS NOT NULL AND settled_at=return_at AND reason IS NOT NULL)
 )
) ENGINE=InnoDB;

ALTER TABLE world_event
 DROP CHECK ck_event_type,
 DROP CHECK ck_event_priority,
 DROP CHECK ck_event_peer,
 ADD CONSTRAINT ck_event_type CHECK ((subject_type=1 AND event_type IN (1,2)) OR (subject_type=2 AND event_type IN (3,4,5))
   OR (subject_type=3 AND event_type=6) OR (subject_type=4 AND event_type IN (7,8))
   OR (subject_type=5 AND event_type IN (9,10)) OR (subject_type=6 AND event_type IN (11,12))),
 ADD CONSTRAINT ck_event_priority CHECK ((event_type=1 AND priority=10) OR (event_type=2 AND priority=20)
   OR (event_type IN (4,6,8,10,12) AND priority=30) OR (event_type IN (3,5,7,9,11) AND priority=40)),
 ADD CONSTRAINT ck_event_peer CHECK ((event_type IN (3,6,9,11) AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id)
   OR (event_type IN (5,7,8,10,12) AND city_id>0 AND peer_city_id=0)
   OR (event_type IN (1,2,4) AND peer_city_id=0));
