package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"my-clan-wars/models"
)

type closureCityResult struct {
	Cities, Built, Unused, LedgerRows int
	Economies                         map[int64]models.MistEconomy `json:"-"`
}

func closureCities(ctx context.Context, tx *sql.Tx, fixtures []fixture, manifests []manifest) (closureCityResult, error) {
	out := closureCityResult{Economies: map[int64]models.MistEconomy{}}
	seen := map[int64]bool{}
	for index, f := range fixtures {
		m := manifests[index]
		commands := map[int64]expected{}
		for _, c := range m.Commands {
			if _, exists := commands[c.City]; exists {
				return out, fmt.Errorf("closure duplicate expected city")
			}
			commands[c.City] = c
		}
		var worldCities int
		if e := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM city WHERE world_id=?", f.World).Scan(&worldCities); e != nil || worldCities != len(f.Players) {
			return out, fmt.Errorf("closure fixture city coverage mismatch")
		}
		for _, actor := range f.Players {
			if seen[actor.City] {
				return out, fmt.Errorf("closure cross-world fixture duplicate")
			}
			seen[actor.City] = true
			var member, player int64
			if e := tx.QueryRowContext(ctx, "SELECT c.world_player_id,wp.player_id FROM city c JOIN world_player wp ON wp.world_id=c.world_id AND wp.id=c.world_player_id WHERE c.world_id=? AND c.id=?", f.World, actor.City).Scan(&member, &player); e != nil || player != actor.Player {
				return out, fmt.Errorf("closure city ownership mismatch")
			}
			var at, last time.Time
			var initialRows int
			if e := tx.QueryRowContext(ctx, "SELECT MIN(effective_at),MAX(effective_at),COUNT(*) FROM resource_ledger WHERE world_id=? AND city_id=? AND source_type=3", f.World, actor.City).Scan(&at, &last, &initialRows); e != nil || initialRows != 4 || !at.Equal(last) {
				return out, fmt.Errorf("closure initial ledger mismatch")
			}
			initial := m.Commands[0].Before.Economy
			initial.SettledAt, initial.Carry = at, [4]int64{}
			if initial.Balance != (models.Goods{Wood: 750 * models.Unit, Clay: 750 * models.Unit, Iron: 750 * models.Unit, Crop: 750 * models.Unit}) {
				return out, fmt.Errorf("closure opening balance mismatch")
			}
			c, built := commands[actor.City]
			var command, event int64
			var fees models.Goods
			if built {
				before := c.Before.Economy
				before.Carry = c.Before.Carry
				if c.Player != actor.Player || c.Before.Member != member || before != initial {
					return out, fmt.Errorf("closure saved opening city state mismatch")
				}
				var raw, catalog []byte
				e := tx.QueryRowContext(ctx, `SELECT r.id,e.id,o.cost_snapshot,l.cost FROM command_request r
 JOIN game_order o ON o.world_id=r.world_id AND o.id=? AND o.city_id=?
 JOIN world_event e ON e.world_id=o.world_id AND e.city_id=o.city_id AND e.subject_id=o.id AND e.event_type=1 AND e.subject_type=1
 JOIN city_building b ON b.id=o.building_id AND b.city_id=o.city_id
 JOIN cfg_building_level l ON l.building_type_id=b.building_type_id AND l.level=o.target_level
 WHERE r.world_id=? AND r.world_player_id=? AND r.request_id=? AND r.command_type=1`, c.Order.ID, actor.City, f.World, member, c.Request).Scan(&command, &event, &raw, &catalog)
				if e != nil {
					return out, e
				}
				var expectedFees models.Goods
				if json.Unmarshal(raw, &fees) != nil || json.Unmarshal(catalog, &expectedFees) != nil || fees != expectedFees {
					return out, fmt.Errorf("closure fee catalog mismatch")
				}
				out.Built++
			} else {
				out.Unused++
			}
			if e := closureBuildings(ctx, tx, actor.City, built); e != nil {
				return out, e
			}
			want, finish, e := closureLedgerExpected(actor.City, command, event, initial, c.Order, fees)
			if e != nil {
				return out, e
			}
			rows, e := tx.QueryContext(ctx, "SELECT resource_type,source_type,line_no,reason,source_id,delta,balance_before,balance_after,effective_at FROM resource_ledger WHERE world_id=? AND city_id=? ORDER BY id", f.World, actor.City)
			if e != nil {
				return out, e
			}
			var actual []closureLedger
			for rows.Next() {
				var row closureLedger
				if e = rows.Scan(&row.Resource, &row.Kind, &row.Line, &row.Reason, &row.Source, &row.Delta, &row.Before, &row.After, &row.At); e != nil {
					rows.Close()
					return out, e
				}
				actual = append(actual, row)
			}
			e = rows.Err()
			rows.Close()
			if e != nil {
				return out, e
			}
			if e = verifyClosureLedger(actual, want); e != nil {
				return out, fmt.Errorf("world=%d city=%d: %w", f.World, actor.City, e)
			}
			stock, e := loadEconomy(ctx, tx, actor.City)
			if e != nil {
				return out, e
			}
			if stock.Balance != finish.Balance || stock.Carry != finish.Carry || !stock.SettledAt.Equal(finish.SettledAt) || stock.Warehouse != initial.Warehouse || stock.Granary != initial.Granary {
				return out, fmt.Errorf("closure exact stock, cap, carry or watermark mismatch")
			}
			if !built && stock != initial {
				return out, fmt.Errorf("closure unused city state changed")
			}
			out.Economies[actor.City] = stock
			out.Cities++
			out.LedgerRows += len(actual)
		}
	}
	var cities, ledgerRows int
	if e := tx.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM city),(SELECT COUNT(*) FROM resource_ledger)").Scan(&cities, &ledgerRows); e != nil || cities != out.Cities || ledgerRows != out.LedgerRows {
		return out, fmt.Errorf("closure extra city or ledger rows not covered")
	}
	return out, nil
}

func closureBuildings(ctx context.Context, tx *sql.Tx, city int64, built bool) error {
	fields := []string{"wood", "crop", "iron", "wood", "clay", "wood", "crop", "iron", "crop", "clay", "iron", "clay", "wood", "crop", "crop", "iron", "clay", "crop"}
	rows, e := tx.QueryContext(ctx, "SELECT b.slot_no,c.code,b.level FROM city_building b JOIN cfg_building c ON c.id=b.building_type_id JOIN city owner ON owner.id=b.city_id JOIN game_world w ON w.id=owner.world_id WHERE b.city_id=? AND c.ruleset_id=w.ruleset_id ORDER BY b.slot_no", city)
	if e != nil {
		return e
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var slot, level int
		var code, want string
		if e = rows.Scan(&slot, &code, &level); e != nil {
			return e
		}
		expectedLevel := 0
		if slot >= 1 && slot <= 18 {
			want = fields[slot-1]
			if slot == 2 && built {
				expectedLevel = 1
			}
		} else {
			want = map[int]string{24: "warehouse", 25: "granary", 29: "main"}[slot]
			expectedLevel = 1
		}
		if want == "" || code != want || level != expectedLevel {
			return fmt.Errorf("closure unexpected building layout or level")
		}
		n++
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if n != 21 {
		return fmt.Errorf("closure building count mismatch")
	}
	return nil
}

func (r *runner) closureLiveReads(ctx context.Context, fixtures []fixture, economies map[int64]models.MistEconomy) (int, error) {
	r.m.Run = fmt.Sprintf("d65-read-%d", time.Now().UnixNano())
	count := 0
	for _, f := range fixtures {
		r.f = f
		for i, actor := range f.Players {
			b, status, _, e := r.request(ctx, i, "closure", "read", "", false, time.Time{})
			if e != nil || status != 200 {
				return count, fmt.Errorf("closure HTTPS city read failed (%d)", status)
			}
			var response struct{ Data models.City }
			if e = json.Unmarshal(b, &response); e != nil || response.Data.ID != actor.City || response.Data.PendingEvents || response.Data.Economy == nil {
				return count, fmt.Errorf("closure city read identity or pending state mismatch")
			}
			want, e := closureSettle(economies[actor.City], response.Data.EstimatedAt)
			if e != nil {
				return count, e
			}
			actual := *response.Data.Economy
			want.Carry, actual.Carry = [4]int64{}, [4]int64{}
			if actual != want {
				return count, fmt.Errorf("closure live resource projection differs from exact arithmetic")
			}
			count++
		}
	}
	return count, nil
}
