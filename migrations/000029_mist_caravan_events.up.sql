ALTER TABLE world_event
 DROP CHECK ck_event_type,
 DROP CHECK ck_event_priority,
 DROP CHECK ck_event_peer,
 ADD CONSTRAINT ck_event_type CHECK ((subject_type=1 AND event_type IN (1,2)) OR (subject_type=2 AND event_type IN (3,4,5))
   OR (subject_type=3 AND event_type=6) OR (subject_type=4 AND event_type IN (7,8))
   OR (subject_type=5 AND event_type IN (9,10))),
 ADD CONSTRAINT ck_event_priority CHECK ((event_type=1 AND priority=10) OR (event_type=2 AND priority=20)
   OR (event_type IN (4,6,8,10) AND priority=30) OR (event_type IN (3,5,7,9) AND priority=40)),
 ADD CONSTRAINT ck_event_peer CHECK ((event_type IN (3,6,9) AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id)
   OR (event_type IN (5,7,8,10) AND city_id>0 AND peer_city_id=0)
   OR (event_type IN (1,2,4) AND peer_city_id=0));

ALTER TABLE resource_ledger
 DROP CHECK ck_ledger_params_v2,
 ADD CONSTRAINT ck_ledger_params_v2 CHECK (
 resource_type BETWEEN 1 AND 6 AND source_type IN (1,2,3)
 AND (reason BETWEEN 1 AND 5
 OR (reason=6 AND source_type=1 AND resource_type IN (1,4) AND delta>0)
 OR (reason=7 AND source_type=1 AND resource_type IN (1,6,3,4) AND delta<0)
 OR (reason=8 AND source_type=2 AND resource_type IN (1,6,3,4) AND delta>0))
 AND line_no>0 AND delta<>0);
