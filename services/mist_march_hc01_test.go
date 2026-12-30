package services

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

// The same seed and the same command sequence create the same city and march
// IDs in each disposable schema. Independent commits can allocate different
// report, return-event and ledger IDs. Compare their business keys instead.
type hcSnapshot struct {
	Cities map[int64]citystate.State
	Rows   map[string][]string
}

func hcRead(t *testing.T, f *fixture, initial map[int64]int64) hcSnapshot {
	t.Helper()
	ctx := t.Context()
	tx, err := f.s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	out := hcSnapshot{map[int64]citystate.State{}, map[string][]string{}}
	for id, seed := range initial {
		if err := hcBalance(tx, id, seed); err != nil {
			t.Fatalf("city %d: %v", id, err)
		}
		var r citystate.Record
		if err = tx.QueryRowContext(ctx, "SELECT "+citystate.Columns+" FROM city_mist_stock s WHERE s.world_id=? AND s.city_id=?", f.world, id).Scan(r.Dest()...); err != nil {
			t.Fatal(err)
		}
		if err = r.Decode(); err != nil {
			t.Fatal(err)
		}
		if err = verifiedMarchCity(ctx, tx, id, r.State); err != nil {
			t.Fatal(err)
		}
		// Publication timestamps belong to each independently seeded database.
		r.Published = time.Time{}
		out.Cities[id] = r.State
	}
	for name, query := range map[string]string{
		"events": `SELECT JSON_ARRAY(city_id,peer_city_id,event_type,subject_id,due_at,priority,status)
 FROM world_event WHERE world_id=? ORDER BY due_at,priority,subject_id,city_id`,
		"reports": `SELECT JSON_ARRAY(march_id,attacker_city_id,defender_city_id,battle_at,result,
 JSON_REMOVE(attacker_snapshot,'$.terms.published_at'),defender_snapshot,casualties,loot,combat_log)
 FROM battle_report WHERE world_id=? ORDER BY march_id`,
		"marches": `SELECT JSON_ARRAY(m.id,m.source_city_id,m.target_city_id,m.status,m.departure_at,m.arrival_at,m.return_at,m.completed_at,
 mt.initial_quantity,mt.quantity,m.loot_wood,m.loot_clay,m.loot_iron,m.loot_crop,m.return_result)
 FROM army_march m JOIN march_troop mt ON mt.march_id=m.id WHERE m.world_id=? ORDER BY m.id,mt.troop_type_id`,
		"ledger": `SELECT JSON_ARRAY(l.city_id,e.event_type,e.subject_id,l.resource_type,l.line_no,l.reason,l.delta,l.balance_before,l.balance_after,l.effective_at)
 FROM resource_ledger l JOIN world_event e ON e.id=l.source_id WHERE l.world_id=? AND l.source_type=2
 ORDER BY l.city_id,e.event_type,e.subject_id,l.resource_type,l.line_no`,
	} {
		rows, err := tx.QueryContext(ctx, query, f.world)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var row string
			if err = rows.Scan(&row); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			out.Rows[name] = append(out.Rows[name], row)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func hcCompare(t *testing.T, expected, actual hcSnapshot) {
	t.Helper()
	if !reflect.DeepEqual(expected, actual) {
		for id, city := range expected.Cities {
			if !reflect.DeepEqual(city, actual.Cities[id]) {
				t.Errorf("city %d: serial %+v, replay %+v", id, city, actual.Cities[id])
			}
		}
		for name, rows := range expected.Rows {
			if !reflect.DeepEqual(rows, actual.Rows[name]) {
				t.Errorf("%s: serial %v, replay %v", name, rows, actual.Rows[name])
			}
		}
		t.Fatal("replay differs from serial execution")
	}
}

func hcSend(t *testing.T, f *fixture, from MarchTarget, to, qty int64, name string) (MarchReceipt, Wake) {
	t.Helper()
	sel := marchSelectionFor(t, f, to, qty)
	preview, err := f.s.MarchPreview(t.Context(), from, sel)
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.s.March(t.Context(), from, MarchCommand{MarchSelection: sel, Request: name, Target: to, Version: preview.Version})
	if err != nil {
		t.Fatal(err)
	}
	return r, hcEvent(t, f, r.MarchID, 3)
}

func hcEvent(t *testing.T, f *fixture, march, kind int64) Wake {
	t.Helper()
	w := Wake{World: f.world}
	if err := f.s.DB.QueryRow("SELECT city_id,id FROM world_event WHERE world_id=? AND event_type=? AND subject_id=?", f.world, kind, march).Scan(&w.City, &w.Event); err != nil {
		t.Fatal(err)
	}
	return w
}

// Distinct service instances share only the database pool and a fixed clock.
// An explicit gate starts the delivery and scan paths together.
func hcReplay(t *testing.T, f *fixture, wakes []Wake, concurrent bool, commands ...func()) {
	t.Helper()
	ctx := t.Context()
	if !concurrent {
		for _, w := range wakes {
			if err := f.s.HandleWake(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	gate := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, len(wakes)*2+1)
	for _, command := range commands {
		wg.Go(func() { <-gate; command() })
	}
	for i := range len(wakes)*2 + 1 {
		wg.Go(func() {
			s := &GameService{DB: f.s.DB, Now: f.s.Now, MaxCatchup: f.s.MaxCatchup, Observer: f.s.Observer}
			<-gate
			if i == 0 {
				errs <- s.Tick(ctx)
				return
			}
			errs <- s.HandleWake(ctx, wakes[len(wakes)-1-(i-1)%len(wakes)])
		})
	}
	close(gate)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestMySQLMarchHC01Waves(t *testing.T) {
	for _, n := range []int64{1, 4} {
		t.Run(fmt.Sprintf("%d+%d", n, n), func(t *testing.T) {
			var ref []hcSnapshot
			for _, parallel := range []bool{false, true} {
				f, a, b, _, r, w := marchBattleWithSize(t, n)
				c := addMarchAttacker(t, f, b.City, n)
				r2, w2 := hcSend(t, f, c, b.City, n, "second")
				if w.Event >= w2.Event || !r.Preview.Arrival.Equal(r2.Preview.Arrival) {
					t.Fatal("invalid wave setup")
				}
				capture := func() hcSnapshot { return hcRead(t, f, map[int64]int64{a.City: 0, b.City: 0, c.City: n}) }
				start := capture()

				f.clock.Store(r.Preview.Arrival.Unix())
				// The serial reference sends both waves. In the replay only
				// the later wave is explicitly delivered, twice, alongside a scan.
				if parallel {
					hcReplay(t, f, []Wake{w2}, true)
				} else {
					hcReplay(t, f, []Wake{w, w2}, false)
				}
				battle := capture()

				if battle.Cities[b.City].Revision != start.Cities[b.City].Revision+2 || len(battle.Rows["reports"]) != 2 {
					t.Fatal("expected two independent battles")
				}
				if scalar(t, f.s.DB, "SELECT march_id FROM battle_report ORDER BY id LIMIT 1") != r.MarchID {
					t.Fatal("second wave overtook first")
				}
				var returns []Wake
				for i, m := range []MarchReceipt{r, r2} {
					src := battle.Cities[m.City]
					if src.Revision != start.Cities[m.City].Revision+1 {
						t.Fatal("wrong source revision")
					}
					winner, left, defenders, loot := int64(2), int64(0), int64(1), int64(0)
					if n == 4 {
						winner, left, defenders, loot = 1, int64(3+i), int64(1-i), 72*models.Unit
						returns = append(returns, hcEvent(t, f, m.MarchID, 4))
					}
					var raw []byte
					var snap battleDefenderSnapshot
					var result, alive, taken int64
					err := f.s.DB.QueryRow(`SELECT b.result,b.defender_snapshot,mt.quantity,m.loot_wood+m.loot_clay+m.loot_iron+m.loot_crop
 FROM battle_report b JOIN army_march m ON b.march_id=m.id JOIN march_troop mt ON mt.march_id=m.id WHERE m.id=?`, m.MarchID).Scan(&result, &raw, &alive, &taken)
					if err != nil {
						t.Fatal(err)
					}
					if err = json.Unmarshal(raw, &snap); err != nil {
						t.Fatal(err)
					}
					if result != winner || alive != left || taken != loot || snap.Troop.Quantity != defenders {
						t.Fatal(m.MarchID, result, alive, taken, snap)
					}
				}
				if n == 1 {
					if scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event WHERE event_type=4") != 0 || len(battle.Cities[b.City].Garrison) != 1 || battle.Cities[b.City].Garrison[0].Quantity != 1 {
						t.Fatal("separate losing attacks were merged")
					}
				} else {
					f.clock.Store(r.Preview.ExpectedReturn.Unix())
					hcReplay(t, f, returns, parallel)
				}
				end := capture()
				if n == 4 {
					for _, id := range []int64{a.City, c.City} {
						if end.Cities[id].Revision != battle.Cities[id].Revision+1 || end.Cities[id].March != nil {
							t.Fatal("incomplete or duplicated return", id)
						}
					}
				}
				if !reflect.DeepEqual(battle.Rows["reports"], end.Rows["reports"]) {
					t.Fatal("reports changed on return")
				}

				if !parallel {
					ref = []hcSnapshot{start, battle, end}
				} else {
					hcCompare(t, ref[0], start)
					hcCompare(t, ref[1], battle)
					hcCompare(t, ref[2], end)
					hcReplay(t, f, append([]Wake{w2, w}, returns...), true)
					hcCompare(t, end, capture())
					if n == 4 {
						hcCorruption(t, f, a.City, r.MarchID)
					}
				}
			}
		})
	}
}

// All fixtures have one troop type per faction. Count casualties from the
// immutable reports, not from the observed change in troop quantities.
func hcBalance(tx *sql.Tx, city, seed int64) error {
	var troops mistMarchTroopAudit
	troops.Initial = seed
	var accepted, pending int64
	err := tx.QueryRow(`SELECT COALESCE(SUM(quantity),0),COALESCE(SUM(IF(status=1,quantity,0)),0),COALESCE(SUM(IF(status=0,quantity,0)),0)
 FROM game_order WHERE city_id=? AND order_type=3`, city).Scan(&accepted, &troops.Trained, &pending)
	if err != nil {
		return err
	}
	if err = checkMistMarchTraining(accepted, troops.Trained, pending); err != nil {
		return err
	}
	if err = tx.QueryRow("SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", city).Scan(&troops.Forces.Garrison); err != nil {
		return err
	}
	if err = tx.QueryRow("SELECT COALESCE(SUM(casualties->>'$.DefenderLoss'),0) FROM battle_report WHERE defender_city_id=?", city).Scan(&troops.DefenseLoss); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT m.status,mt.initial_quantity,mt.quantity,m.loot_wood,m.loot_clay,m.loot_iron,m.loot_crop,b.casualties,b.loot,m.return_result
 FROM army_march m JOIN march_troop mt ON m.id=mt.march_id LEFT JOIN battle_report b ON b.march_id=m.id WHERE m.source_city_id=?`, city)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var status int
		var unit mistMarchAudit
		var cargo mistMarchLootAudit
		var loss, loot, returned []byte
		g := &cargo.Traveling
		if err = rows.Scan(&status, &unit.Sent, &unit.InTransit, &g.Wood, &g.Clay, &g.Iron, &g.Crop, &loss, &loot, &returned); err != nil {
			return err
		}
		if status == 0 {
			troops.Forces.Outbound += unit.InTransit
		} else {
			var result mistBattleResult
			if err = json.Unmarshal(loss, &result); err != nil {
				return err
			}
			if err = json.Unmarshal(loot, &cargo.Taken); err != nil {
				return err
			}
			troops.AttackLoss += result.AttackerLoss
			unit.Lost = result.AttackerLoss
			if status == 1 {
				troops.Forces.Returning += unit.InTransit
			}
			if status == 2 && unit.InTransit != 0 {
				return fmt.Errorf("completed march still active")
			}
			if returned != nil {
				var ret marchReturnResult
				if err = json.Unmarshal(returned, &ret); err != nil {
					return err
				}
				unit.Returned, cargo.Received, cargo.Overflow = ret.Quantity, ret.Received, ret.Overflow
			}
		}
		if err = unit.check(); err != nil {
			return err
		}
		if err = cargo.check(); err != nil {
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return troops.check()
}

func hcCorruption(t *testing.T, f *fixture, city, march int64) {
	t.Helper()
	for _, tc := range []struct {
		sql  string
		id   int64
		want string
	}{
		{"UPDATE city_troop SET quantity=quantity+1 WHERE city_id=?", city, "city troops"},
		{"UPDATE army_march SET return_result=JSON_SET(return_result,'$.received.wood','29999999') WHERE id=?", march, "wood loot"},
	} {
		tx, err := f.s.DB.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(tc.sql, tc.id); err == nil {
			err = hcBalance(tx, city, 0)
		}
		if e := tx.Rollback(); e != nil {
			t.Fatal(e)
		}
		if err == nil || !strings.HasPrefix(err.Error(), tc.want+":") {
			t.Fatal("unexpected detection", err)
		}
		t.Log(err)
	}
	_, err := f.s.DB.Exec(`INSERT INTO battle_report(world_id,march_id,ruleset_id,attacker_id,defender_id,attacker_city_id,defender_city_id,report_type,result,attacker_snapshot,defender_snapshot,casualties,loot,combat_log,random_seed,battle_at)
 SELECT world_id,march_id,ruleset_id,attacker_id,defender_id,attacker_city_id,defender_city_id,report_type,result,attacker_snapshot,defender_snapshot,casualties,loot,combat_log,random_seed,battle_at FROM battle_report WHERE march_id=?`, march)
	var dup *mysql.MySQLError
	if !errors.As(err, &dup) || dup.Number != 1062 || !strings.Contains(dup.Message, "uk_report_march") {
		t.Fatal("missing report uniqueness", err)
	}
	t.Log("duplicate report rejected by uk_report_march")
}

// Place D-A-B-C and E-F on adjacent tiles. All five marches can depart at
// the same second; neither travel time nor event ordering is patched.
func TestMySQLMarchHC01Dependencies(t *testing.T) {
	hcDependencies(t, false)
}

func hcDependencies(t *testing.T, observe bool) {
	hcDependencyRun(t, observe, nil)
}

func hcDependencyRun(t *testing.T, observe bool, scan func(*fixture, string)) {
	var reference []hcSnapshot
	for _, parallel := range []bool{false, true} {
		f, base := trainingFixture(t)
		db, ctx := f.s.DB, t.Context()
		exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
		actors := []MarchTarget{MarchTarget(base)}
		for _, name := range []string{"chain-a", "chain-b", "chain-c", "pair-e", "pair-f"} {
			actors = append(actors, MarchTarget(addMarchCity(t, f, name)))
		}
		var x, y int
		if err := db.QueryRow(`SELECT a.x,a.y FROM map_tile a JOIN map_tile b ON b.world_id=a.world_id AND b.y=a.y AND b.x BETWEEN a.x AND a.x+5
 WHERE a.world_id=? AND b.can_found_city=1 AND NOT EXISTS (SELECT 1 FROM city c WHERE c.tile_id=b.id)
 GROUP BY a.y,a.x HAVING COUNT(*)=6 ORDER BY a.y,a.x LIMIT 1`, f.world).Scan(&x, &y); err != nil {
			t.Fatal(err)
		}
		f.clock.Add(24 * 3600) // All six cities can attack each other.
		var cities []int64
		initial := map[int64]int64{}
		for i, m := range actors {
			cities = append(cities, m.City)
			tile := scalar(t, db, "SELECT id FROM map_tile WHERE world_id=? AND x=? AND y=?", f.world, x+i, y)
			exec(t, db, "UPDATE city SET tile_id=? WHERE id=?", tile, m.City)
			initial[m.City] = 2
			seedMarchAttacker(t, f, m.City, 2)
		}
		var wakes []Wake
		var pairIDs []int64
		var due time.Time
		for i, route := range [][3]int{{0, 1, 1}, {1, 2, 1}, {3, 2, 1}, {4, 5, 2}, {5, 4, 2}} {
			r, w := hcSend(t, f, actors[route[0]], cities[route[1]], int64(route[2]), fmt.Sprintf("route-%d", i))
			if i > 0 && (!r.Preview.Arrival.Equal(due) || w.Event <= wakes[i-1].Event) {
				t.Fatal("different arrival or order")
			}
			due = r.Preview.Arrival
			wakes = append(wakes, w)
			if i >= 3 {
				pairIDs = append(pairIDs, r.MarchID)
			}
		}
		capture := func() hcSnapshot { return hcRead(t, f, initial) }
		before := capture()
		f.clock.Store(due.Unix())
		var recorder *arrivalRecorder
		if observe {
			recorder = recordArrivals(f.s)
		}
		if parallel {
			// A synthetic world head blocks both components until removed.
			exec(t, db, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority) VALUES(?,0,1,1,100006,?,10)`, f.world, due)
			for _, w := range []Wake{wakes[2], wakes[4]} {
				if err := f.s.HandleWake(ctx, w); !errors.Is(err, ErrBlocked) {
					t.Fatal("world barrier", err)
				}
			}
			exec(t, db, "DELETE FROM world_event WHERE world_id=? AND city_id=0 AND subject_id=100006", f.world)
			hcCompare(t, before, capture())
			// The last wave must follow the dependency back to D -> A. Both
			// transient and terminal barriers block only that connected component.
			exec(t, db, "UPDATE world_event SET retry_after=? WHERE id=?", due.Add(time.Hour), wakes[0].Event)
			if err := f.s.HandleWake(ctx, wakes[2]); !errors.Is(err, ErrBlocked) {
				t.Fatal("retry barrier", err)
			}
			if scan != nil {
				scan(f, "retry")
			} else {
				for _, w := range wakes[3:] {
					if err := f.s.HandleWake(ctx, w); err != nil {
						t.Fatal(err)
					}
				}
			}
			exec(t, db, "UPDATE world_event SET retry_after=NULL,status=2 WHERE id=?", wakes[0].Event)
			if err := f.s.HandleWake(ctx, wakes[2]); !errors.Is(err, ErrBlocked) {
				t.Fatal("terminal barrier", err)
			}
			if scan != nil {
				scan(f, "terminal")
			}
			blocked := capture()
			if len(blocked.Rows["reports"]) != 2 {
				t.Fatal("unrelated pair stalled")
			}
			for _, id := range cities[:4] {
				if !reflect.DeepEqual(before.Cities[id], blocked.Cities[id]) {
					t.Fatal("blocked city advanced", id)
				}
			}
			exec(t, db, "UPDATE world_event SET status=0 WHERE id=?", wakes[0].Event)
			f.clock.Add(1)
			if scan != nil {
				scan(f, "released")
			}
		}
		hcReplay(t, f, wakes, parallel)
		if observe {
			recorder.verify(t, f, 5)
			if parallel && recorder.counts["march_result_consumer_blocked"] != 2 {
				t.Fatal("missing blocked chain attempts", recorder.counts)
			}
		}
		battle := capture()
		if len(battle.Rows["reports"]) != 5 || scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE battle_at=? AND result=1 AND casualties->>'$.Defense'=0", due) != 2 {
			t.Fatal("outbound troops defended or wrong battle time")
		}
		if scalar(t, db, `SELECT COUNT(*) FROM battle_report a JOIN battle_report b ON b.attacker_city_id=a.defender_city_id
 JOIN battle_report c ON c.defender_city_id=b.defender_city_id WHERE a.attacker_city_id=? AND c.attacker_city_id=? AND a.id<b.id AND b.id<c.id`, cities[0], cities[3]) != 1 {
			t.Fatal("dependent arrivals committed out of order")
		}
		f.clock.Store(due.Add(600 * time.Second).Unix())
		if parallel && scan != nil {
			scan(f, "return")
		}
		hcReplay(t, f, []Wake{hcEvent(t, f, pairIDs[0], 4), hcEvent(t, f, pairIDs[1], 4)}, parallel)
		end := capture()
		if scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE world_id=? AND status<>1", f.world) != 0 {
			t.Fatal("pending events after replay")
		}
		if !parallel {
			reference = []hcSnapshot{before, battle, end}
		} else {
			hcCompare(t, reference[0], before)
			hcCompare(t, reference[1], battle)
			hcCompare(t, reference[2], end)
		}
	}
}

func TestMySQLMarchHC01Defense(t *testing.T) {
	var reference []hcSnapshot
	for _, parallel := range []bool{false, true} {
		f, a, b, cmd, out, first := marchBattleFixture(t)
		db, ctx := f.s.DB, t.Context()
		f.clock.Store(out.Preview.Arrival.Unix())
		if err := f.s.HandleWake(ctx, first); err != nil {
			t.Fatal(err)
		}
		due := out.Preview.ExpectedReturn
		c := addMarchAttacker(t, f, a.City, 6)
		incoming, attack := hcSend(t, f, c, a.City, 6, "incoming")
		if !incoming.Preview.Arrival.Equal(due) {
			t.Fatal("wrong incoming time")
		}
		// Fund a real wall and one additional trainee after the first battle.
		exec(t, db, "UPDATE city_building SET level=2 WHERE city_id=? AND slot_no=2", a.City)
		exec(t, db, "UPDATE city_mist_stock SET wood=warehouse_capacity,clay=warehouse_capacity,iron=warehouse_capacity,crop=granary_capacity,wood_carry=0,clay_carry=0,iron_carry=0,crop_carry=0 WHERE city_id=?", a.City)
		rebuildBattleFixture(t, f, a.City)
		guide, err := f.s.MistGuide(ctx, a.World, a.Player, a.City)
		if err != nil {
			t.Fatal(err)
		}
		seconds := guide.Catalog["wall"].Levels[0].Seconds[2] // level 3 main building
		f.clock.Store(due.Unix() - seconds)
		wall := trainingBuild(t, f, TrainingTarget(a), SiteCommand{wallSlot, "wall", 1})
		q, err := f.s.TrainingPreview(ctx, TrainingTarget(a), "obs_shield", 1)
		if err != nil || q.UnitSeconds <= 0 {
			t.Fatal(q, err)
		}
		f.clock.Store(due.Unix() - q.UnitSeconds)
		_, train := orderTroops(t, f, TrainingTarget(a), "obs_shield", "last-trainee", 1)
		if !wall.FinishAt.Equal(due) || !train.Order.Finish.Equal(due) {
			t.Fatal("not simultaneous")
		}
		capture := func() hcSnapshot {
			return hcRead(t, f, map[int64]int64{a.City: 0, b.City: 0, c.City: 6})
		}
		before := capture()
		f.clock.Store(due.Unix())
		wakes := []Wake{{World: f.world, City: a.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=1 AND subject_id=?", wall.ID)}, trainingWake(t, f, train), hcEvent(t, f, out.MarchID, 4), attack}
		cmd.Request = "try-before-impact"
		if parallel {
			var commandErr error
			hcReplay(t, f, wakes, true, func() { _, commandErr = f.s.March(ctx, a, cmd) })
			err = commandErr
		} else {
			hcReplay(t, f, wakes, false)
			_, err = f.s.March(ctx, a, cmd)
		}
		if !errors.Is(err, ErrMarchTroops) {
			t.Fatal("new order must see only three surviving defenders", err)
		}
		after := capture()
		var raw []byte
		var d battleDefenderSnapshot
		if err = db.QueryRow("SELECT defender_snapshot FROM battle_report WHERE march_id=?", incoming.MarchID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, &d); err != nil {
			t.Fatal(err)
		}
		// Two stayed, one trained and three returned. The wall raises defense
		// to 269; six attackers deal floor(6*156/269) = 3 casualties.
		if d.Troop.Quantity != 6 || d.Wall.Flat != 10 || d.Wall.Permille != 30 || len(after.Cities[a.City].Garrison) != 1 || after.Cities[a.City].Garrison[0].Quantity != 3 ||
			after.Cities[a.City].Revision != before.Cities[a.City].Revision+4 || len(after.Rows["marches"]) != 2 {
			t.Fatal(d, after.Cities[a.City])
		}
		if !parallel {
			reference = []hcSnapshot{before, after}
		} else {
			hcCompare(t, reference[0], before)
			hcCompare(t, reference[1], after)
		}
	}
}
