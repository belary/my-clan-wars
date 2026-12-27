-- Per-city durable ownership. World/city pairs are globally ordered by city id.
CREATE TABLE IF NOT EXISTS city_actor_fence (
 city_id BIGINT UNSIGNED NOT NULL,
 world_id BIGINT UNSIGNED NOT NULL,
 owner VARCHAR(96) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
 epoch BIGINT UNSIGNED NOT NULL DEFAULT 0,
 lease_until DATETIME(6) NOT NULL DEFAULT '1970-01-01 00:00:00',
 PRIMARY KEY(city_id),
 KEY idx_actor_world(world_id,city_id)
) ENGINE=InnoDB COMMENT='MySQL actor ownership and fencing';

INSERT INTO city_actor_fence(city_id,world_id) SELECT id,world_id FROM city
 ON DUPLICATE KEY UPDATE city_id=city_actor_fence.city_id;

DROP TRIGGER IF EXISTS actor_fence_city_insert;
CREATE TRIGGER actor_fence_city_insert AFTER INSERT ON city FOR EACH ROW
 INSERT INTO city_actor_fence(city_id,world_id) VALUES(NEW.id,NEW.world_id)
 ON DUPLICATE KEY UPDATE world_id=NEW.world_id,owner='',epoch=epoch+1,lease_until='1970-01-01 00:00:00';
