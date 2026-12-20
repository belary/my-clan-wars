package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"my-clan-wars/models"
)

type closureRequestKey struct {
	World, Player int64
	Request       string
}

// Match the persisted build payload contract; no requests are replayed or reissued.
func closurePayloadHash(world, city int64) string {
	payload := struct {
		Type        string
		World, City int64
		Site        struct {
			Slot        int
			Code        string
			TargetLevel int
		}
	}{Type: "build", World: world, City: city}
	payload.Site.Slot, payload.Site.Code, payload.Site.TargetLevel = 2, "crop", 1
	b, _ := json.Marshal(payload)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func closureRequests(ctx context.Context, tx *sql.Tx, prefix string, fixtures []fixture, audited []manifest) (map[string]any, error) {
	worlds := map[int64]fixture{}
	orders := map[int64]bool{}
	claims := map[closureRequestKey]expected{}
	add := func(world int64, c expected) error {
		if c.Request == "" {
			return nil
		}
		f, ok := worlds[world]
		if !ok {
			return fmt.Errorf("closure manifest references unknown world")
		}
		owned := false
		for _, actor := range f.Players {
			if actor.Player == c.Player && actor.City == c.City {
				owned = true
			}
		}
		if !owned {
			return fmt.Errorf("closure manifest player/city ownership mismatch")
		}
		key := closureRequestKey{world, c.Player, c.Request}
		if old, exists := claims[key]; exists {
			if old.City != c.City || (old.Order.ID != 0 && c.Order.ID != 0 && old.Order != c.Order) {
				return fmt.Errorf("closure conflicting manifest request")
			}
			if old.Order.ID != 0 {
				return nil
			}
		}
		claims[key] = c
		return nil
	}
	for _, f := range fixtures {
		worlds[f.World] = f
	}
	for _, m := range audited {
		for _, c := range m.Commands {
			orders[c.Order.ID] = true
			if e := add(m.World, c); e != nil {
				return nil, e
			}
		}
	}
	files, e := filepath.Glob(filepath.Join(prefix, "*", "manifest.json"))
	if e != nil {
		return nil, e
	}
	reservedEntries := 0
	for _, file := range files {
		var m manifest
		if e = closureRead(file, &m); e != nil {
			return nil, e
		}
		if _, ok := worlds[m.World]; !ok {
			return nil, fmt.Errorf("closure found unrelated manifest; inspect ownership")
		}
		for _, c := range m.Commands {
			if c.Request == "" {
				reservedEntries++
			}
			if e = add(m.World, c); e != nil {
				return nil, e
			}
		}
	}
	resolved := []map[string]any{}
	seenCommands := map[int64]bool{}
	committed, unknownCommitted, notCommitted := 0, 0, 0
	for key, claim := range claims {
		var id, member int64
		var hash string
		var raw []byte
		e = tx.QueryRowContext(ctx, `SELECT r.id,r.world_player_id,r.payload_hash,r.result FROM command_request r
 JOIN world_player wp ON wp.world_id=r.world_id AND wp.id=r.world_player_id
 JOIN city c ON c.world_id=wp.world_id AND c.world_player_id=wp.id
 WHERE r.world_id=? AND wp.player_id=? AND c.id=? AND r.request_id=? AND r.command_type=1`, key.World, key.Player, claim.City, key.Request).Scan(&id, &member, &hash, &raw)
		state := "committed"
		if errors.Is(e, sql.ErrNoRows) && claim.Order.ID == 0 {
			state = "verified_not_committed"
			notCommitted++
		} else {
			if e != nil {
				return nil, fmt.Errorf("closure expected command missing")
			}
			var saved models.Order
			if hash != closurePayloadHash(key.World, claim.City) || json.Unmarshal(raw, &saved) != nil || saved.ID <= 0 || !orders[saved.ID] || (claim.Order.ID > 0 && saved != claim.Order) || (claim.Before.Member > 0 && member != claim.Before.Member) {
				return nil, fmt.Errorf("closure command digest, result or owner mismatch")
			}
			if seenCommands[id] {
				return nil, fmt.Errorf("closure command claimed by two identities")
			}
			seenCommands[id] = true
			committed++
			if claim.Order.ID == 0 {
				state = "unknown_response_resolved_committed"
				unknownCommitted++
			}
		}
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%d/%s", key.World, key.Player, key.Request))))
		resolved = append(resolved, map[string]any{"world": key.World, "city": claim.City, "request_digest": digest, "state": state})
	}
	rows, e := tx.QueryContext(ctx, "SELECT id FROM command_request ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		if !seenCommands[id] {
			return nil, fmt.Errorf("closure database command absent from expected request manifests")
		}
		count++
	}
	if e = rows.Err(); e != nil || count != committed || count != len(orders) {
		return nil, fmt.Errorf("closure request/order coverage mismatch")
	}
	return map[string]any{"manifest_files": len(files), "committed": committed, "resolved_unknown_committed": unknownCommitted, "verified_not_committed": notCommitted, "reserved_manifest_entries_never_submitted": reservedEntries, "unresolved": 0, "requests": resolved}, nil
}

func closureEvents(ctx context.Context, tx *sql.Tx) (map[string]int64, error) {
	queries := map[string]string{
		"total":                            "SELECT COUNT(*) FROM world_event",
		"completed":                        "SELECT COUNT(*) FROM world_event WHERE status=1",
		"pending":                          "SELECT COUNT(*) FROM world_event WHERE status=0",
		"due_pending":                      "SELECT COUNT(*) FROM world_event WHERE status=0 AND due_at<=UTC_TIMESTAMP(3)",
		"terminal_failed":                  "SELECT COUNT(*) FROM world_event WHERE status=2",
		"retry_backoff_pending":            "SELECT COUNT(*) FROM world_event WHERE status=0 AND retry_after>UTC_TIMESTAMP(3)",
		"future_orders":                    "SELECT COUNT(*) FROM game_order WHERE status=0 AND finish_at>UTC_TIMESTAMP(3)",
		"future_events":                    "SELECT COUNT(*) FROM world_event WHERE status=0 AND due_at>UTC_TIMESTAMP(3)",
		"publishable_unpublished_pending":  "SELECT COUNT(*) FROM world_event WHERE status=0 AND published_at IS NULL AND (publish_after IS NULL OR publish_after<=UTC_TIMESTAMP(3))",
		"publish_after_future_unpublished": "SELECT COUNT(*) FROM world_event WHERE status=0 AND published_at IS NULL AND publish_after>UTC_TIMESTAMP(3)",
		"published_pending":                "SELECT COUNT(*) FROM world_event WHERE status=0 AND published_at IS NOT NULL",
		"completed_unpublished":            "SELECT COUNT(*) FROM world_event WHERE status=1 AND published_at IS NULL",
		"publish_attempt_total":            "SELECT COALESCE(SUM(publish_attempts),0) FROM world_event",
		"incomplete_orders":                "SELECT COUNT(*) FROM game_order WHERE status<>1",
		"incomplete_command_results":       "SELECT COUNT(*) FROM command_request WHERE JSON_LENGTH(result)=0",
		"orphan_events":                    "SELECT COUNT(*) FROM world_event e LEFT JOIN game_order o ON o.id=e.subject_id AND o.world_id=e.world_id AND o.city_id=e.city_id WHERE e.subject_type<>1 OR e.event_type<>1 OR o.id IS NULL",
	}
	out := map[string]int64{}
	for name, query := range queries {
		var n int64
		if e := tx.QueryRowContext(ctx, query).Scan(&n); e != nil {
			return nil, e
		}
		out[name] = n
		if name != "total" && name != "completed" && name != "completed_unpublished" && name != "publish_attempt_total" && n != 0 {
			return nil, fmt.Errorf("closure nonempty unresolved category %s", name)
		}
	}
	return out, nil
}
