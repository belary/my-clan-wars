-- A world row is the maintenance barrier. Unconfigured worlds remain MySQL-only.
ALTER TABLE game_world
 ADD cache_mode ENUM('DB_ONLY','GUARDED') NOT NULL DEFAULT 'DB_ONLY' COMMENT '城市读取模式，默认只访问主库',
 ADD cache_gen CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT '本次缓存代号，关闭后保留审计',
 ADD redis_run_id CHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT '专用 Redis 进程标识',
 ADD identity_revision CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT '身份文件字节摘要',
 ADD cache_binding CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT '数据集、规则和进程绑定摘要',
 ADD CONSTRAINT ck_city_cache_guard CHECK (cache_mode='DB_ONLY' OR
 (cache_mode='GUARDED' AND CHAR_LENGTH(cache_gen)=32 AND CHAR_LENGTH(redis_run_id)=40
 AND CHAR_LENGTH(identity_revision)=64 AND CHAR_LENGTH(cache_binding)=64));
