-- Durable dynamic asset generations. City 0 is the shared troop catalog.
CREATE TABLE IF NOT EXISTS city_actor_asset_revision (
 city_id BIGINT UNSIGNED NOT NULL,
 garrison_rev BIGINT UNSIGNED NOT NULL DEFAULT 1,
 order_rev BIGINT UNSIGNED NOT NULL DEFAULT 1,
 march_rev BIGINT UNSIGNED NOT NULL DEFAULT 1,
 PRIMARY KEY (city_id)
) ENGINE=InnoDB COMMENT='Actor dynamic asset authority generations';

INSERT INTO city_actor_asset_revision(city_id) VALUES(0)
 ON DUPLICATE KEY UPDATE city_id=city_id;
INSERT INTO city_actor_asset_revision(city_id) SELECT id FROM city
 ON DUPLICATE KEY UPDATE city_id=city_actor_asset_revision.city_id;

DROP TRIGGER IF EXISTS actor_asset_city_insert;
CREATE TRIGGER actor_asset_city_insert AFTER INSERT ON city FOR EACH ROW
 INSERT INTO city_actor_asset_revision(city_id) VALUES(NEW.id)
 ON DUPLICATE KEY UPDATE garrison_rev=garrison_rev+1,order_rev=order_rev+1,march_rev=march_rev+1;
DROP TRIGGER IF EXISTS actor_asset_city_troop_insert;
CREATE TRIGGER actor_asset_city_troop_insert AFTER INSERT ON city_troop FOR EACH ROW
 UPDATE city_actor_asset_revision SET garrison_rev=garrison_rev+1 WHERE city_id IN (NEW.city_id);

DROP TRIGGER IF EXISTS actor_asset_city_troop_update;
CREATE TRIGGER actor_asset_city_troop_update AFTER UPDATE ON city_troop FOR EACH ROW
 UPDATE city_actor_asset_revision SET garrison_rev=garrison_rev+1 WHERE city_id IN (OLD.city_id,NEW.city_id);

DROP TRIGGER IF EXISTS actor_asset_city_troop_delete;
CREATE TRIGGER actor_asset_city_troop_delete AFTER DELETE ON city_troop FOR EACH ROW
 UPDATE city_actor_asset_revision SET garrison_rev=garrison_rev+1 WHERE city_id IN (OLD.city_id);

DROP TRIGGER IF EXISTS actor_asset_game_order_insert;
CREATE TRIGGER actor_asset_game_order_insert AFTER INSERT ON game_order FOR EACH ROW
 UPDATE city_actor_asset_revision SET order_rev=order_rev+1 WHERE city_id IN (NEW.city_id);

DROP TRIGGER IF EXISTS actor_asset_game_order_update;
CREATE TRIGGER actor_asset_game_order_update AFTER UPDATE ON game_order FOR EACH ROW
 UPDATE city_actor_asset_revision SET order_rev=order_rev+1 WHERE city_id IN (OLD.city_id,NEW.city_id);

DROP TRIGGER IF EXISTS actor_asset_game_order_delete;
CREATE TRIGGER actor_asset_game_order_delete AFTER DELETE ON game_order FOR EACH ROW
 UPDATE city_actor_asset_revision SET order_rev=order_rev+1 WHERE city_id IN (OLD.city_id);

DROP TRIGGER IF EXISTS actor_asset_army_march_insert;
CREATE TRIGGER actor_asset_army_march_insert AFTER INSERT ON army_march FOR EACH ROW
 UPDATE city_actor_asset_revision SET march_rev=march_rev+1 WHERE city_id IN (NEW.source_city_id);

DROP TRIGGER IF EXISTS actor_asset_army_march_update;
CREATE TRIGGER actor_asset_army_march_update AFTER UPDATE ON army_march FOR EACH ROW
 UPDATE city_actor_asset_revision SET march_rev=march_rev+1 WHERE city_id IN (OLD.source_city_id,NEW.source_city_id);

DROP TRIGGER IF EXISTS actor_asset_army_march_delete;
CREATE TRIGGER actor_asset_army_march_delete AFTER DELETE ON army_march FOR EACH ROW
 UPDATE city_actor_asset_revision SET march_rev=march_rev+1 WHERE city_id IN (OLD.source_city_id);

DROP TRIGGER IF EXISTS actor_asset_world_event_insert;
CREATE TRIGGER actor_asset_world_event_insert AFTER INSERT ON world_event FOR EACH ROW
 UPDATE city_actor_asset_revision SET order_rev=order_rev+1 WHERE city_id IN (NEW.city_id) AND NEW.event_type=2;

DROP TRIGGER IF EXISTS actor_asset_world_event_update;
CREATE TRIGGER actor_asset_world_event_update AFTER UPDATE ON world_event FOR EACH ROW
 UPDATE city_actor_asset_revision SET order_rev=order_rev+1 WHERE city_id IN (OLD.city_id,NEW.city_id) AND (OLD.event_type=2 OR NEW.event_type=2);

DROP TRIGGER IF EXISTS actor_asset_world_event_delete;
CREATE TRIGGER actor_asset_world_event_delete AFTER DELETE ON world_event FOR EACH ROW
 UPDATE city_actor_asset_revision SET order_rev=order_rev+1 WHERE city_id IN (OLD.city_id) AND OLD.event_type=2;

DROP TRIGGER IF EXISTS actor_asset_cfg_troop_insert;
CREATE TRIGGER actor_asset_cfg_troop_insert AFTER INSERT ON cfg_troop FOR EACH ROW
 UPDATE city_actor_asset_revision SET garrison_rev=garrison_rev+1 WHERE city_id IN (0);

DROP TRIGGER IF EXISTS actor_asset_cfg_troop_update;
CREATE TRIGGER actor_asset_cfg_troop_update AFTER UPDATE ON cfg_troop FOR EACH ROW
 UPDATE city_actor_asset_revision SET garrison_rev=garrison_rev+1 WHERE city_id IN (0);

DROP TRIGGER IF EXISTS actor_asset_cfg_troop_delete;
CREATE TRIGGER actor_asset_cfg_troop_delete AFTER DELETE ON cfg_troop FOR EACH ROW
 UPDATE city_actor_asset_revision SET garrison_rev=garrison_rev+1 WHERE city_id IN (0);

