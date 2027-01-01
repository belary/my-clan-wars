CREATE TABLE mist_defense_request (
 world_id BIGINT UNSIGNED NOT NULL,
 target_city_id BIGINT UNSIGNED NOT NULL,
 target_occupation_report_id BIGINT UNSIGNED NOT NULL,
 alliance_id BIGINT UNSIGNED NOT NULL,
 owner_member_id BIGINT UNSIGNED NOT NULL,
 helper_member_id BIGINT UNSIGNED NOT NULL,
 march_id BIGINT UNSIGNED NOT NULL,
 due_at DATETIME NOT NULL,
 command_id BIGINT UNSIGNED NOT NULL,
 created_at DATETIME NOT NULL,
 closed_at DATETIME NULL,
 PRIMARY KEY (world_id,target_city_id),
 UNIQUE KEY uk_defense_command (command_id),
 KEY idx_defense_alliance (world_id,alliance_id,closed_at)
) ENGINE=InnoDB;
