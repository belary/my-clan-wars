-- Zero identifies the original world queue. Only four-resource building
-- completions move to a city queue. publish_after is the outbox lease.
ALTER TABLE world_event
    ADD COLUMN city_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ADD COLUMN publish_after DATETIME(3) NULL,
    ADD COLUMN publish_attempts INT UNSIGNED NOT NULL DEFAULT 0,
    ADD COLUMN published_at DATETIME(3) NULL,
    ADD KEY idx_city_head (world_id,city_id,status,due_at,priority,id),
    ADD KEY idx_event_scan (status,due_at,world_id,city_id),
    ADD KEY idx_event_publish (status,publish_after,id);

UPDATE world_event e
JOIN game_order o ON o.id=e.subject_id AND o.world_id=e.world_id
JOIN game_world w ON w.id=e.world_id
JOIN cfg_ruleset r ON r.id=w.ruleset_id
SET e.city_id=o.city_id, e.publish_after=IF(e.status=0,UTC_TIMESTAMP(3),NULL)
WHERE r.code='mist-economy-v1' AND e.event_type=1 AND e.subject_type=1;
