ALTER TABLE cfg_troop
 ADD upkeep_crop_per_hour BIGINT UNSIGNED NULL COMMENT '每兵每小时耗粮微单位',
 MODIFY cost JSON NOT NULL COMMENT '单兵资源成本，按规则版本记录整数微单位',
 ADD CONSTRAINT ck_troop_upkeep CHECK (upkeep_crop_per_hour IS NULL OR upkeep_crop_per_hour>0);

ALTER TABLE game_world
 ADD training_enabled TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '是否接收新训练指令，默认关闭',
 ADD CONSTRAINT ck_world_training CHECK (training_enabled IN (0,1));

ALTER TABLE game_order
 ADD training_snapshot JSON NULL COMMENT '下单时设施、时长、军粮和规则修订快照',
 ADD CONSTRAINT ck_order_training CHECK ((queue_type=1 AND training_snapshot IS NULL) OR
   (queue_type=2 AND training_snapshot IS NOT NULL AND JSON_TYPE(training_snapshot)='OBJECT' AND quantity BETWEEN 1 AND 20));

ALTER TABLE city_mist_stock
 ADD active_training JSON NULL COMMENT '在训批次投影，空时为NULL',
 ADD garrison JSON NOT NULL DEFAULT (JSON_ARRAY()) COMMENT '按兵种排序的本城驻军快照',
 ADD CONSTRAINT ck_city_training CHECK (active_training IS NULL OR JSON_TYPE(active_training)='OBJECT'),
 ADD CONSTRAINT ck_city_garrison CHECK (JSON_TYPE(garrison)='ARRAY' AND JSON_LENGTH(garrison)<=2);
