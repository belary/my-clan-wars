-- Only new battles create notifications. Existing reports remain readable.
CREATE TABLE battle_notification (
    report_id BIGINT UNSIGNED NOT NULL COMMENT '战报 ID',
    world_player_id BIGINT UNSIGNED NOT NULL COMMENT '接收方世界成员 ID',
    city_id BIGINT UNSIGNED NOT NULL COMMENT '接收方参战城市 ID',
    read_at DATETIME(3) NULL COMMENT '首次阅读的 UTC 时间，空值表示未读',
    PRIMARY KEY (report_id, world_player_id),
    KEY idx_battle_unread (world_player_id, city_id, read_at, report_id)
) ENGINE=InnoDB COMMENT='参战双方私有战报提醒';
