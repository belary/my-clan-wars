CREATE TABLE gold_wallet (
    world_id BIGINT UNSIGNED NOT NULL COMMENT '世界编号',
    world_player_id BIGINT UNSIGNED NOT NULL COMMENT '世界内成员编号，所有城市共享',
    balance BIGINT NOT NULL DEFAULT 0 COMMENT '金币余额，整数枚',
    PRIMARY KEY (world_id,world_player_id),
    CHECK (balance >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='世界成员金币余额，独立于城市库存';

CREATE TABLE gold_ledger (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '金币流水唯一业务编号',
    world_id BIGINT UNSIGNED NOT NULL COMMENT '世界编号',
    world_player_id BIGINT UNSIGNED NOT NULL COMMENT '世界内成员编号',
    policy_revision BIGINT UNSIGNED NOT NULL COMMENT '采用的世界金币策略版本',
    reason TINYINT UNSIGNED NOT NULL COMMENT '1 首次建城赠送，2 存量补发，3 立即完工消费',
    grant_batch VARCHAR(48) CHARACTER SET ascii COLLATE ascii_bin NULL COMMENT '发放批次，同批每名成员仅一次',
    city_id BIGINT UNSIGNED NOT NULL COMMENT '赠送时的首都或消费城市',
    order_id BIGINT UNSIGNED NULL COMMENT '成功消费对应的原订单',
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL COMMENT '成功消费对应的幂等请求编号',
    delta BIGINT NOT NULL COMMENT '变动枚数，赠送为正，消费为负',
    balance_before BIGINT NOT NULL COMMENT '变动前余额',
    balance_after BIGINT NOT NULL COMMENT '变动后余额',
    effective_at DATETIME NOT NULL COMMENT '生效时间，服务端 UTC 整秒',
    PRIMARY KEY (id),
    UNIQUE KEY uk_gold_grant (world_id,grant_batch,world_player_id),
    UNIQUE KEY uk_gold_charge_order (world_id,order_id),
    UNIQUE KEY uk_gold_charge_request (world_id,world_player_id,request_id),
    KEY ix_gold_history (world_id,world_player_id,id),
    CHECK (balance_before>=0 AND balance_after>=0 AND balance_after-balance_before=delta),
    CHECK (policy_revision>0 AND city_id>0 AND
        ((reason IN (1,2) AND delta>0 AND grant_batch IS NOT NULL AND grant_batch<>'' AND order_id IS NULL AND request_id IS NULL)
        OR (reason=3 AND delta<0 AND grant_batch IS NULL AND order_id IS NOT NULL AND order_id>0 AND request_id IS NOT NULL AND request_id<>'')))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='金币收支流水，仅追加成功变动';

CREATE TABLE gold_backfill (
    world_id BIGINT UNSIGNED NOT NULL COMMENT '目标世界编号',
    grant_batch VARCHAR(48) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '与首次建城共用的赠送批次',
    last_member_id BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '已提交页尾成员编号，0 表示从头扫描',
    PRIMARY KEY (world_id,grant_batch)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='按世界及批次保存金币补发进度';
