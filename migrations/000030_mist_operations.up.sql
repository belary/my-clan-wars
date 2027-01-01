CREATE TABLE mist_operation_plan (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 world_id BIGINT UNSIGNED NOT NULL,
 alliance_id BIGINT UNSIGNED NOT NULL,
 creator_member_id BIGINT UNSIGNED NOT NULL,
 target_city_id BIGINT UNSIGNED NOT NULL,
 target_occupation_report_id BIGINT UNSIGNED NOT NULL,
 created_at DATETIME NOT NULL,
 cancelled_at DATETIME NULL,
 membership_ended_at DATETIME NULL,
 KEY idx_operation_alliance (world_id,alliance_id,membership_ended_at,id)
) ENGINE=InnoDB;

CREATE TABLE mist_operation_wave (
 plan_id BIGINT UNSIGNED NOT NULL,
 world_player_id BIGINT UNSIGNED NOT NULL,
 mode ENUM('attack','raid','siege') NOT NULL,
 planned_arrival_at DATETIME NOT NULL,
 march_id BIGINT UNSIGNED NULL,
 PRIMARY KEY (plan_id,world_player_id),
 UNIQUE KEY uk_operation_march (march_id)
) ENGINE=InnoDB;

ALTER TABLE city_reinforcement ADD COLUMN target_occupation_report_id BIGINT UNSIGNED NULL;
