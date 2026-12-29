-- G06: only the Mist ruleset. Do not rewrite troop IDs, existing orders or snapshots.
-- The existing stable price, effects and time curve remain unchanged.
UPDATE cfg_building b JOIN cfg_ruleset r ON r.id=b.ruleset_id
 SET b.requirements=JSON_OBJECT('main',3,'barracks',1)
 WHERE r.code='mist-economy-v1' AND b.code='stable' AND b.faction_id IS NULL;

-- Add cavalry only to existing military-enabled catalogs with their original infantry.
-- A partially applied migration can be retried without replacing an existing troop.
INSERT INTO cfg_troop (ruleset_id,faction_id,code,name,unit_class,attack,defense,speed_tiles_per_hour,
 carry_capacity,cost,train_seconds,training_building_type_id,requirements,upkeep_crop_per_hour)
 SELECT f.ruleset_id,f.id,v.code,v.name,3,v.attack,v.defense,v.speed,v.carry,
 JSON_OBJECT('wood','80000000','clay','55000000','iron','85000000','crop','50000000'),480,b.id,JSON_OBJECT('stable',1),2000000
 FROM cfg_faction f JOIN cfg_ruleset r ON r.id=f.ruleset_id
 JOIN cfg_building b ON b.ruleset_id=f.ruleset_id AND b.code='stable' AND b.faction_id IS NULL
 JOIN (SELECT 'obsidian' faction,'obs_shield' infantry,'obs_light_cav' code,'岩地轻骑' name,40 attack,22 defense,10 speed,56000000 carry
 UNION ALL SELECT 'forest','for_spear','for_light_cav','林径轻骑',42,20,11,52000000) v ON v.faction=f.code
 JOIN cfg_troop i ON i.ruleset_id=f.ruleset_id AND i.faction_id=f.id AND i.code=v.infantry AND i.unit_class=1
 LEFT JOIN cfg_troop c ON c.ruleset_id=f.ruleset_id AND c.code=v.code
 WHERE r.code='mist-economy-v1' AND c.id IS NULL;
