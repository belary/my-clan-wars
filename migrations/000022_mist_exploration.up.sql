CREATE TABLE IF NOT EXISTS mist_exploration (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    world_id BIGINT UNSIGNED NOT NULL,
    world_player_id BIGINT UNSIGNED NOT NULL,
    city_id BIGINT UNSIGNED NOT NULL,
    tile_id BIGINT UNSIGNED NOT NULL,
    x SMALLINT UNSIGNED NOT NULL,
    y SMALLINT UNSIGNED NOT NULL,
    departed_at DATETIME NOT NULL,
    ready_at DATETIME NOT NULL,
    discovery VARCHAR(32) NOT NULL,
    reward_wood BIGINT UNSIGNED NOT NULL,
    reward_crop BIGINT UNSIGNED NOT NULL,
    choice VARCHAR(8) NULL,
    resolved_at DATETIME NULL,
    result JSON NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_exploration_member (world_id, world_player_id),
    CONSTRAINT ck_exploration_terms CHECK (
        x < 128 AND y < 128 AND ready_at > departed_at
        AND discovery = 'ghost_merchant' AND reward_wood > 0 AND reward_crop > 0
    ),
    CONSTRAINT ck_exploration_resolution CHECK (
        (choice IS NULL AND resolved_at IS NULL AND result IS NULL)
        OR (choice IS NOT NULL AND choice IN ('recover','leave')
            AND resolved_at IS NOT NULL AND resolved_at >= ready_at AND result IS NOT NULL)
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

ALTER TABLE resource_ledger
    DROP CHECK ck_ledger_params_v2,
    ADD CONSTRAINT ck_ledger_params_v2 CHECK (
        resource_type BETWEEN 1 AND 6 AND source_type IN (1,2,3)
        AND (reason BETWEEN 1 AND 5 OR (reason = 6 AND source_type = 1 AND resource_type IN (1,4) AND delta > 0))
        AND line_no > 0 AND delta <> 0
    );
