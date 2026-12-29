-- Personal resource sites use single-city arrival (event 5), not a combat target.
ALTER TABLE army_march
 DROP CHECK ck_march_params,
 DROP CHECK ck_march_target_type,
 MODIFY march_type TINYINT UNSIGNED NOT NULL COMMENT '1攻击 2掠夺 3侦察 4建城 5讨伐营地 6采集',
 ADD CONSTRAINT ck_march_params CHECK (march_type IN (1,2,3,4,5,6) AND status IN (0,1,2)
 AND arrival_at > departure_at AND (return_at IS NULL OR return_at > arrival_at)),
 ADD CONSTRAINT ck_march_target_type CHECK ((march_type IN (4,5,6) AND target_city_id IS NULL)
 OR (march_type IN (1,2) AND target_city_id IS NOT NULL) OR march_type=3);
