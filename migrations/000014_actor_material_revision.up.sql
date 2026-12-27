-- Durable version of building material. 0 is the global catalog generation.
-- Run with all writers stopped, including maintenance and older binaries.
CREATE TABLE IF NOT EXISTS city_actor_material_revision (
 city_id BIGINT UNSIGNED NOT NULL COMMENT '0=global building catalog; otherwise city.id',
 revision BIGINT UNSIGNED NOT NULL COMMENT 'Monotonic transactional generation',
 PRIMARY KEY (city_id)
) ENGINE=InnoDB COMMENT='Actor building material authority generation';

INSERT INTO city_actor_material_revision(city_id,revision) VALUES(0,1)
 ON DUPLICATE KEY UPDATE revision=revision;

INSERT INTO city_actor_material_revision(city_id,revision)
 SELECT DISTINCT city_id,1 FROM city_building
 ON DUPLICATE KEY UPDATE revision=city_actor_material_revision.revision;

DROP TRIGGER IF EXISTS actor_material_city_insert;
CREATE TRIGGER actor_material_city_insert AFTER INSERT ON city_building FOR EACH ROW
 INSERT INTO city_actor_material_revision(city_id,revision) VALUES(NEW.city_id,1)
 ON DUPLICATE KEY UPDATE revision=revision+1;

DROP TRIGGER IF EXISTS actor_material_city_update;
CREATE TRIGGER actor_material_city_update AFTER UPDATE ON city_building FOR EACH ROW
 INSERT INTO city_actor_material_revision(city_id,revision) VALUES(OLD.city_id,1),(NEW.city_id,1)
 ON DUPLICATE KEY UPDATE revision=revision+1;

DROP TRIGGER IF EXISTS actor_material_city_delete;
CREATE TRIGGER actor_material_city_delete AFTER DELETE ON city_building FOR EACH ROW
 INSERT INTO city_actor_material_revision(city_id,revision) VALUES(OLD.city_id,1)
 ON DUPLICATE KEY UPDATE revision=revision+1;

DROP TRIGGER IF EXISTS actor_material_catalog_insert;
CREATE TRIGGER actor_material_catalog_insert AFTER INSERT ON cfg_building FOR EACH ROW
 UPDATE city_actor_material_revision SET revision=revision+1 WHERE city_id=0;

DROP TRIGGER IF EXISTS actor_material_catalog_update;
CREATE TRIGGER actor_material_catalog_update AFTER UPDATE ON cfg_building FOR EACH ROW
 UPDATE city_actor_material_revision SET revision=revision+1 WHERE city_id=0;

DROP TRIGGER IF EXISTS actor_material_catalog_delete;
CREATE TRIGGER actor_material_catalog_delete AFTER DELETE ON cfg_building FOR EACH ROW
 UPDATE city_actor_material_revision SET revision=revision+1 WHERE city_id=0;

DROP TRIGGER IF EXISTS actor_material_level_insert;
CREATE TRIGGER actor_material_level_insert AFTER INSERT ON cfg_building_level FOR EACH ROW
 UPDATE city_actor_material_revision SET revision=revision+1 WHERE city_id=0;

DROP TRIGGER IF EXISTS actor_material_level_update;
CREATE TRIGGER actor_material_level_update AFTER UPDATE ON cfg_building_level FOR EACH ROW
 UPDATE city_actor_material_revision SET revision=revision+1 WHERE city_id=0;

DROP TRIGGER IF EXISTS actor_material_level_delete;
CREATE TRIGGER actor_material_level_delete AFTER DELETE ON cfg_building_level FOR EACH ROW
 UPDATE city_actor_material_revision SET revision=revision+1 WHERE city_id=0;
