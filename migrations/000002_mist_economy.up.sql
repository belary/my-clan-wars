-- Existing and new dev-economy-v1 buildings retain instance_no = 0.
-- Repeated field and storage types in mist-economy-v1 use their own slot.
ALTER TABLE city_building
    ADD COLUMN instance_no SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    DROP INDEX uk_city_building_type,
    ADD UNIQUE KEY uk_city_building_instance (city_id, building_type_id, instance_no),
    ADD CONSTRAINT ck_instance_slot CHECK (instance_no = 0 OR instance_no = slot_no);

-- Keep type 2 for stone. Clay has a distinct ledger identity.
ALTER TABLE resource_ledger
    DROP CHECK ck_ledger_params,
    MODIFY resource_type TINYINT UNSIGNED NOT NULL COMMENT '1木材 2石料 3铁矿 4粮食 5魔晶 6黏土',
    ADD CONSTRAINT ck_ledger_params_v2 CHECK (resource_type BETWEEN 1 AND 6 AND source_type IN (1,2,3) AND reason BETWEEN 1 AND 5 AND line_no > 0 AND delta <> 0);

-- Carry is in 1/3600 micro-units. Rates and capacities derive from completed sites.
CREATE TABLE city_mist_stock (
    city_id BIGINT UNSIGNED NOT NULL,
    wood BIGINT UNSIGNED NOT NULL,
    clay BIGINT UNSIGNED NOT NULL,
    iron BIGINT UNSIGNED NOT NULL,
    crop BIGINT UNSIGNED NOT NULL,
    wood_carry SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    clay_carry SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    iron_carry SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    crop_carry SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    settled_at DATETIME NOT NULL,
    PRIMARY KEY (city_id),
    CONSTRAINT fk_mist_city FOREIGN KEY (city_id) REFERENCES city(id),
    CONSTRAINT ck_mist_carry CHECK (wood_carry<3600 AND clay_carry<3600 AND iron_carry<3600 AND crop_carry<3600)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
