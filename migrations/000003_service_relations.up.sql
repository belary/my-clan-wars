-- Relationship checks now live in the game services. Keep every index,
-- unique key and CHECK constraint, including indexes created by MySQL.
ALTER TABLE city_mist_stock
    DROP FOREIGN KEY fk_mist_city;

ALTER TABLE resource_ledger
    DROP FOREIGN KEY fk_ledger_city;

ALTER TABLE command_request
    DROP FOREIGN KEY fk_command_player;

ALTER TABLE world_event
    DROP FOREIGN KEY fk_event_world;

ALTER TABLE alliance_member
    DROP FOREIGN KEY fk_am_alliance,
    DROP FOREIGN KEY fk_am_player;

ALTER TABLE alliance
    DROP FOREIGN KEY fk_alliance_leader;

ALTER TABLE battle_report
    DROP FOREIGN KEY fk_report_world,
    DROP FOREIGN KEY fk_report_march,
    DROP FOREIGN KEY fk_report_attack_city,
    DROP FOREIGN KEY fk_report_defend_city;

ALTER TABLE march_troop
    DROP FOREIGN KEY fk_mt_march,
    DROP FOREIGN KEY fk_mt_troop;

ALTER TABLE army_march
    DROP FOREIGN KEY fk_march_owner,
    DROP FOREIGN KEY fk_march_source,
    DROP FOREIGN KEY fk_march_tile,
    DROP FOREIGN KEY fk_march_target;

ALTER TABLE game_order
    DROP FOREIGN KEY fk_order_city,
    DROP FOREIGN KEY fk_order_building,
    DROP FOREIGN KEY fk_order_troop;

ALTER TABLE city_troop
    DROP FOREIGN KEY fk_ct_city,
    DROP FOREIGN KEY fk_ct_type;

ALTER TABLE city_building
    DROP FOREIGN KEY fk_cb_city,
    DROP FOREIGN KEY fk_cb_type;

ALTER TABLE city_resource
    DROP FOREIGN KEY fk_resource_city;

ALTER TABLE city
    DROP FOREIGN KEY fk_city_owner,
    DROP FOREIGN KEY fk_city_tile;

ALTER TABLE map_tile
    DROP FOREIGN KEY fk_tile_world;

ALTER TABLE world_player
    DROP FOREIGN KEY fk_wp_world,
    DROP FOREIGN KEY fk_wp_player,
    DROP FOREIGN KEY fk_wp_faction;

ALTER TABLE game_world
    DROP FOREIGN KEY fk_world_ruleset;

ALTER TABLE cfg_troop
    DROP FOREIGN KEY fk_troop_ruleset,
    DROP FOREIGN KEY fk_troop_faction,
    DROP FOREIGN KEY fk_troop_training_building;

ALTER TABLE cfg_building_level
    DROP FOREIGN KEY fk_building_level_type;

ALTER TABLE cfg_building
    DROP FOREIGN KEY fk_building_ruleset,
    DROP FOREIGN KEY fk_building_faction;

ALTER TABLE cfg_faction
    DROP FOREIGN KEY fk_faction_ruleset;
