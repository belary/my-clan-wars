CREATE TABLE mist_season (
 world_id BIGINT UNSIGNED PRIMARY KEY,
 duration_hours SMALLINT UNSIGNED NOT NULL CHECK (duration_hours BETWEEN 1 AND 8760),
 starts_at DATETIME NULL,
 ends_at DATETIME NULL,
 finalized_at DATETIME NULL,
 final_result JSON NULL,
 KEY idx_season_due (finalized_at,ends_at),
 CHECK ((starts_at IS NULL AND ends_at IS NULL) OR (starts_at IS NOT NULL AND ends_at IS NOT NULL AND ends_at>starts_at)),
 CHECK ((finalized_at IS NULL)=(final_result IS NULL))
) ENGINE=InnoDB;

CREATE TABLE mist_strategic_city (
 world_id BIGINT UNSIGNED NOT NULL,
 slot TINYINT UNSIGNED NOT NULL CHECK (slot BETWEEN 1 AND 3),
 city_id BIGINT UNSIGNED NULL,
 vp_per_hour SMALLINT UNSIGNED NOT NULL CHECK (vp_per_hour BETWEEN 1 AND 10000),
 beneficiary_alliance_id BIGINT UNSIGNED NULL,
 settled_at DATETIME NULL,
 PRIMARY KEY (world_id,slot),
 UNIQUE KEY uk_strategic_city (world_id,city_id),
 CHECK ((city_id IS NULL AND settled_at IS NULL AND beneficiary_alliance_id IS NULL)
     OR (city_id IS NOT NULL AND settled_at IS NOT NULL))
) ENGINE=InnoDB;

CREATE TABLE mist_alliance_score (
 world_id BIGINT UNSIGNED NOT NULL,
 alliance_id BIGINT UNSIGNED NOT NULL,
 score_units BIGINT NOT NULL DEFAULT 0 CHECK (score_units>=0),
 PRIMARY KEY (world_id,alliance_id)
) ENGINE=InnoDB;
