ALTER TABLE city_mist_stock
    ADD COLUMN governance_mode VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'none',
    ADD COLUMN governance_effective_at DATETIME NULL,
    ADD COLUMN governance_version BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ADD CONSTRAINT ck_city_governance CHECK (
        (governance_mode='none' AND governance_effective_at IS NULL AND governance_version=0)
        OR (governance_mode<>'' AND governance_mode<>'none' AND governance_effective_at IS NOT NULL AND governance_version>0)
    );

ALTER TABLE gold_ledger
    DROP CHECK gold_ledger_chk_2,
    MODIFY COLUMN reason TINYINT UNSIGNED NOT NULL COMMENT '1 founding grant, 2 backfill, 3 finish now, 4 governance switch',
    ADD CONSTRAINT ck_gold_ledger_source CHECK (policy_revision>0 AND city_id>0 AND
        ((reason IN (1,2) AND delta>0 AND grant_batch IS NOT NULL AND grant_batch<>'' AND order_id IS NULL AND request_id IS NULL)
        OR (reason=3 AND delta<0 AND grant_batch IS NULL AND order_id IS NOT NULL AND order_id>0 AND request_id IS NOT NULL AND request_id<>'')
        OR (reason=4 AND delta<0 AND grant_batch IS NULL AND order_id IS NULL AND request_id IS NOT NULL AND request_id<>'')));
