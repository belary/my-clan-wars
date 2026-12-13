-- Empty means disabled. Configuration changes append a version under the world write lock.
CREATE TABLE world_gold_policy (
    world_id BIGINT UNSIGNED NOT NULL COMMENT '适用的四资源世界编号，由服务校验',
    revision BIGINT UNSIGNED NOT NULL COMMENT '世界内递增的配置版本，从 1 开始',
    grant_enabled TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '1 允许新发放，0 停发',
    spend_enabled TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '1 允许新消费，0 停止消费',
    grant_batch VARCHAR(48) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '新老成员共用的发放批次，开关切换不重置',
    quote_version VARCHAR(48) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '服务端立即完工报价版本',
    applied_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '配置变更记录时间，UTC 毫秒，提交后生效',
    PRIMARY KEY (world_id,revision),
    CONSTRAINT ck_gold_policy_revision CHECK (revision > 0),
    CONSTRAINT ck_gold_policy_switches CHECK (grant_enabled IN (0,1) AND spend_enabled IN (0,1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='世界金币策略历史，按世界取最大版本，无记录时全部关闭';
