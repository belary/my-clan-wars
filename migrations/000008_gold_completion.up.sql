-- Retain every original finish_at and due_at. Only a paid completion has a receipt.
ALTER TABLE game_order
    DROP CHECK ck_order_time,
    MODIFY COLUMN completed_at DATETIME NULL DEFAULT NULL COMMENT '订单逻辑生效秒，自然完工等于原定时间，金币完工等于消费秒',
    ADD COLUMN gold_ledger_id BIGINT UNSIGNED NULL COMMENT '提前完工的唯一金币消费凭证，未完工和自然完工均为空' AFTER completed_at,
    ADD UNIQUE KEY uk_order_gold_ledger (gold_ledger_id),
    ADD CONSTRAINT ck_order_completion CHECK (
        finish_at > start_at AND (
            (status=0 AND completed_at IS NULL AND gold_ledger_id IS NULL)
            OR (status=1 AND completed_at IS NOT NULL AND (
                (gold_ledger_id IS NULL AND completed_at=finish_at)
                OR (queue_type=1 AND gold_ledger_id IS NOT NULL AND gold_ledger_id>0
                    AND completed_at>=start_at AND completed_at<finish_at)
            ))
        )
    );
