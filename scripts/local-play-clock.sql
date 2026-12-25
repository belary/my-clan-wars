-- Optional local single-world sandbox only. Run once with the game stopped.
-- This table opts the development server into virtual game time across restarts.
CREATE TABLE dev_play_clock (
    world_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
    real_at DATETIME(6) NOT NULL,
    game_at DATETIME(6) NOT NULL,
    rate SMALLINT UNSIGNED NOT NULL,
    CHECK (rate IN (1, 2, 5, 10, 30, 60))
) ENGINE=InnoDB;
INSERT INTO dev_play_clock (world_id,real_at,game_at,rate)
SELECT id,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6),1 FROM game_world
WHERE status=1 AND cache_mode='DB_ONLY' AND speed_multiplier=1 AND end_at IS NULL
AND (SELECT COUNT(*) FROM game_world)=1;
