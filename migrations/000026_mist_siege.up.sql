ALTER TABLE city
 ADD occupation_report_id BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '最近成功攻占本城的战报';

ALTER TABLE army_march
 ADD return_city_id BIGINT UNSIGNED NULL COMMENT '失城后归队的原城主首都',
 ADD no_battle_reason VARCHAR(24) NOT NULL DEFAULT '' COMMENT '未交战返程原因',
 MODIFY active_source_city_id BIGINT UNSIGNED GENERATED ALWAYS AS
 (CASE WHEN status IN (0,1) AND return_city_id IS NULL THEN source_city_id ELSE NULL END) STORED COMMENT '未改道的活动队伍出发城';

ALTER TABLE game_order
 DROP CHECK ck_order_completion,
 ADD CONSTRAINT ck_order_completion CHECK (
 finish_at > start_at AND (
   (status=0 AND completed_at IS NULL AND gold_ledger_id IS NULL)
   OR (status=1 AND completed_at IS NOT NULL AND (
       (gold_ledger_id IS NULL AND completed_at=finish_at)
       OR (queue_type=1 AND gold_ledger_id IS NOT NULL AND gold_ledger_id>0 AND completed_at>=start_at AND completed_at<finish_at)))
   OR (status=2 AND queue_type=2 AND completed_at>=start_at AND completed_at<finish_at AND completed_at IS NOT NULL AND gold_ledger_id IS NULL)
 ));

-- v25 could leave a completed founding or return as the capital's projected head.
UPDATE city_mist_stock s
 SET s.next_event_at=(SELECT MIN(ev.due_at) FROM world_event ev WHERE ev.world_id=s.world_id
  AND (ev.city_id=s.city_id OR ev.peer_city_id=s.city_id) AND ev.status IN (0,2)),
  s.read_rev=s.read_rev+1
 WHERE s.next_event_at IS NOT NULL AND EXISTS (
  SELECT 1 FROM world_event done WHERE done.world_id=s.world_id AND done.city_id=s.city_id
   AND done.due_at=s.next_event_at AND done.event_type IN (7,8) AND done.status=1);
