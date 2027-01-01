package services

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/health"
	"my-clan-wars/models"
)

// Run the same opening with either a discrete event clock or genuine UTC.
// Each direction owns its database. Never hold a transaction while waiting.
func TestMySQLMarchFirstWar(t *testing.T) {
	m15Opening(t, os.Getenv("SLG_M15_REALTIME") == "1", false)
}

func TestMySQLMarchRepeatRaid(t *testing.T) {
	m15Opening(t, false, true)
}

func m15Opening(t *testing.T, live, repeat bool) {
	for _, reverse := range []bool{false, true} {
		t.Run(fmt.Sprintf("forestAttack=%v", reverse), func(t *testing.T) {
			if live {
				t.Parallel()
			}
			f := setup(t)
			s, ctx := f.s, t.Context()
			if live {
				s.Now = time.Now
				s.CheckUTC = (&health.Clock{}).Check
			}
			var err error
			f.world, err = s.CreateMistWorld(ctx, "m15", 42, os.DirFS("../docs/design"))
			m15Check(t, err)
			if scalar(t, s.DB, "SELECT march_enabled FROM game_world WHERE id=?", f.world) != 0 {
				t.Fatal("expected closed world")
			}
			exec(t, s.DB, "UPDATE game_world SET training_enabled=1,march_enabled=1 WHERE id=?", f.world)
			var players [2]TrainingTarget
			codes := [2]string{"obs_shield", "for_spear"}
			for i, code := range codes {
				player, e := s.CreateDevPlayer(ctx, "m15-"+code)
				m15Check(t, e)
				faction := scalar(t, s.DB, "SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code=?", f.world, []string{"obsidian", "forest"}[i])
				joined, e := s.JoinMist(ctx, f.world, player, faction, code)
				m15Check(t, e)
				players[i] = TrainingTarget{f.world, player, joined.CityID}
			}
			if reverse {
				players[0], players[1] = players[1], players[0]
				codes[0], codes[1] = codes[1], codes[0]
			}
			a, d := players[0], players[1]
			sel := marchSelectionFor(t, f, d.City, 3)
			sel.Code = codes[0]
			src := marchSelectionFor(t, f, a.City, 0)
			t.Logf("live=%v troop=%s from=(%d,%d) to=(%d,%d)", live, codes[0], src.X, src.Y, sel.X, sel.Y)
			start := s.now()
			wait := func(at time.Time) {
				t.Logf("due=%s elapsed=%s", at, at.Sub(start))
				if live {
					select {
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					case <-time.After(time.Until(at) + 150*time.Millisecond):
					}
				} else {
					f.clock.Store(at.Unix())
				}
				m15Check(t, s.Tick(ctx))
			}
			var marches []MarchReceipt
			var previous [2]models.MistEconomy
			var production [2][4]int64
			audit := func(stage string) {
				t.Helper()
				previous = m15Snapshot(t, f, players, marches, previous, &production, stage)
			}
			audit("opening")
			build := func(c SiteCommand) {
				var end time.Time
				for _, p := range players {
					o := trainingBuild(t, f, p, c)
					t.Logf("city=%d build=%v order=%d start=%s finish=%s", p.City, c, o.ID, o.StartAt, o.FinishAt)
					if o.FinishAt.After(end) {
						end = o.FinishAt
					}
				}
				audit(c.Code + "-paid")
				wait(end)
				audit(c.Code + "-done")
			}
			for _, c := range []SiteCommand{{29, "main", 2}, {29, "main", 3}, {30, "rally", 1}, {19, "barracks", 1}} {
				build(c)
			}
			var finish time.Time
			for i, p := range players {
				_, r := orderTroops(t, f, p, codes[i], "first-train", []int64{3, 1}[i])
				t.Logf("city=%d train=%+v", p.City, r.Order)
				if r.Order.Finish.After(finish) {
					finish = r.Order.Finish
				}
			}
			audit("training")
			wait(finish)
			audit("ready")
			attack := func(n int64) {
				sel.Quantity = n
				q, e := s.MarchPreview(ctx, MarchTarget(a), sel)
				m15Check(t, e)
				cmd := MarchCommand{MarchSelection: sel, Target: d.City, Request: fmt.Sprintf("attack-%d", len(marches)), Version: q.Version}
				var r MarchReceipt
				if repeat {
					r = m15ConcurrentDeparture(t, s, players, cmd, len(marches))
				} else {
					r, e = s.March(ctx, MarchTarget(a), cmd)
					m15Check(t, e)
				}
				marches = append(marches, r)
				t.Logf("march=%d departure=%s duration=%ds", r.MarchID, r.Departure, r.Preview.Seconds)
				audit("outbound")
				wait(r.Preview.Arrival)
				audit("battle")
				wait(r.Preview.ExpectedReturn)
				audit("home")
				for _, p := range players {
					list, err := s.Reports(ctx, MarchTarget(p), FeedQuery{Limit: 10})
					m15Check(t, err)
					if len(list.Items) != len(marches) || !list.Items[0].At.Equal(r.Preview.Arrival) {
						t.Fatal("report count or time", list)
					}
					item := list.Items[0]
					if item.Attack != n || item.Winner != 1 || (p == a && item.MarchID != r.MarchID) || (p == d && item.MarchID != 0) {
						t.Fatal("role projection", item)
					}
				}
			}
			// Keep the historical M15 opening as the economic baseline, then wait for PvP.
			wait(start.Add(24 * time.Hour))
			attack(3)
			for i, p := range players {
				q, e := s.TrainingPreview(ctx, p, codes[i], 1)
				m15Check(t, e)
				if q.Max < 1 {
					t.Fatal("cannot replace after first return", p, q)
				}
				t.Logf("first return city=%d can train=%d", p.City, q.Max)
			}
			if repeat {
				wait(marches[0].Preview.Arrival.Add(2 * time.Hour))
				attack(1)
			}
			build(SiteCommand{2, "crop", 1})
			m15Recovery(t, f, players, codes, previous, live, wait)
		})
	}
}

func m15Check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Both cities, all orders, reports, receipts and ledger entries share one
// committed snapshot. This test has exactly one troop type per faction.
func m15Snapshot(t *testing.T, f *fixture, players [2]TrainingTarget, marches []MarchReceipt, prev [2]models.MistEconomy, production *[2][4]int64, stage string) [2]models.MistEconomy {
	t.Helper()
	ctx := t.Context()
	tx, e := f.s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	m15Check(t, e)
	defer tx.Rollback()
	var dead [2]int64
	var taken, received [4]int64
	for _, r := range marches {
		var m mistMarchAudit
		m.Sent = r.Preview.Quantity
		var g mistMarchLootAudit
		var reportID int64
		var losses, loot, ret []byte
		var status int
		m15Check(t, tx.QueryRowContext(ctx, `SELECT m.status,t.quantity,m.loot_wood,m.loot_clay,m.loot_iron,m.loot_crop,m.return_result,COALESCE(b.id,0),b.casualties,b.loot
 FROM army_march m JOIN march_troop t ON t.march_id=m.id LEFT JOIN battle_report b ON b.march_id=m.id
 WHERE m.id=? AND m.source_city_id=? AND m.target_city_id=?`, r.MarchID, players[0].City, players[1].City).Scan(&status, &m.InTransit, &g.Traveling.Wood, &g.Traveling.Clay, &g.Traveling.Iron, &g.Traveling.Crop, &ret, &reportID, &losses, &loot))
		if status > 0 {
			var b mistBattleResult
			m15Check(t, json.Unmarshal(losses, &b))
			m15Check(t, json.Unmarshal(loot, &g.Taken))
			wantLoss := int64(0)
			if m.Sent == 3 {
				wantLoss = 1
			}
			if b.Winner != 1 || b.AttackerLoss != wantLoss || b.DefenderLoss != wantLoss {
				t.Fatal("unexpected casualties", b)
			}
			m.Lost = b.AttackerLoss
			dead[0] += m.Lost
			dead[1] += b.DefenderLoss
		} else if reportID != 0 {
			t.Fatal("premature report")
		}
		if status == 2 {
			var result marchReturnResult
			m15Check(t, json.Unmarshal(ret, &result))
			m.Returned = result.Quantity
			g.Received = result.Received
			g.Overflow = result.Overflow
			if !result.At.Equal(r.Preview.ExpectedReturn) {
				t.Fatal("wrong return time")
			}
		}
		if r.MarchID == marches[len(marches)-1].MarchID && (stage == "outbound" && status != 0 || stage == "battle" && status != 1 || stage == "home" && status != 2) {
			t.Fatal(stage, status)
		}
		m15Check(t, m.check())
		m15Check(t, g.check())
		for j, v := range g.Taken.Array() {
			taken[j] += v
			received[j] += g.Received.Array()[j]
		}
		t.Logf("%s march=%d report=%d troops=%+v goods=%+v", stage, r.MarchID, reportID, m, g)
	}
	for i, p := range players {
		id := p.City
		var row citystate.Record
		var now time.Time
		var due sql.NullTime
		m15Check(t, tx.QueryRowContext(ctx, stateReadSQL, p.World, MistRuleset, id, p.World, p.Player).Scan(append([]any{&now, &due}, row.Dest()...)...))
		m15Check(t, row.Decode())
		raw, err := models.LoadMist(ctx, tx, id)
		m15Check(t, err)
		rebuilt, err := citystate.Derive(ctx, tx, id, raw)
		m15Check(t, err)
		raw = rebuilt.Economy
		rebuilt.Revision = row.State.Revision
		if !reflect.DeepEqual(row.State, rebuilt) {
			t.Fatalf("state mismatch stored=%+v rebuilt=%+v", row.State, rebuilt)
		}
		var accepted, trained, pending int64
		m15Check(t, tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(quantity),0),COALESCE(SUM(IF(status=1,quantity,0)),0),COALESCE(SUM(IF(status=0,quantity,0)),0) FROM game_order WHERE order_type=3 AND city_id=?`, id).Scan(&accepted, &trained, &pending))
		m15Check(t, checkMistMarchTraining(accepted, trained, pending))
		forces := mistMarchForces{}
		for _, v := range rebuilt.Garrison {
			forces.Garrison += v.Quantity
		}
		if v := rebuilt.March; v != nil {
			if v.Status == 0 {
				forces.Outbound = v.Quantity
			} else {
				forces.Returning = v.Quantity
			}
		}
		a := mistMarchTroopAudit{Trained: trained, Forces: forces}
		if i == 0 {
			a.AttackLoss = dead[i]
		} else {
			a.DefenseLoss = dead[i]
		}
		m15Check(t, a.check())
		var sums [6][4]int64
		var ids []int64
		rows, err := tx.QueryContext(ctx, "SELECT id,reason,resource_type,delta FROM resource_ledger WHERE city_id=? ORDER BY id", id)
		m15Check(t, err)
		for rows.Next() {
			var key, v int64
			var reason, kind int
			m15Check(t, rows.Scan(&key, &reason, &kind, &v))
			j, ok := map[int]int{1: 0, 6: 1, 3: 2, 4: 3}[kind]
			if !ok || reason < 1 || reason > 5 {
				t.Fatal(kind, reason)
			}
			sums[reason][j] += v
			ids = append(ids, key)
		}
		m15Check(t, rows.Err())
		m15Check(t, rows.Close())
		var cost [4]int64
		for j := range cost {
			cost[j] = -sums[2][j]
		}
		stock := mistMarchStockAudit{Initial: models.GoodsFrom(sums[5]), Produced: models.GoodsFrom(sums[1]), Spent: models.GoodsFrom(cost), Final: raw.Balance}
		if i == 0 {
			stock.Received = models.GoodsFrom(received)
		} else {
			stock.Taken = models.GoodsFrom(taken)
		}
		for j, v := range stock.Taken.Array() {
			if sums[3][j] != -v || sums[4][j] != stock.Received.Array()[j] {
				t.Fatal("loot ledger", sums)
			}
		}
		m15Check(t, stock.check())
		if raw.Rate.Crop < models.Unit {
			t.Fatal("insufficient food", raw)
		}
		if !prev[i].SettledAt.IsZero() {
			projected, e := prev[i].At(raw.SettledAt)
			m15Check(t, e)
			for j, v := range raw.Carry {
				production[i][j] += projected.Balance.Array()[j] - prev[i].Balance.Array()[j]
				if production[i][j] != sums[1][j] {
					t.Fatal("production differs", stage, id, j, production[i], sums[1])
				}
				cap := raw.Warehouse
				if j == 3 {
					cap = raw.Granary
				}
				want := projected.Carry[j]
				if raw.Balance.Array()[j] == cap {
					want = 0
				}
				if v != want {
					t.Fatal("carry", stage, j, v, want)
				}
			}
		}
		prev[i] = raw
		var orders, events string
		m15Check(t, tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT GROUP_CONCAT(id ORDER BY id) FROM game_order WHERE city_id=?),''),COALESCE((SELECT GROUP_CONCAT(id ORDER BY id) FROM world_event WHERE city_id=?),'')`, id, id).Scan(&orders, &events))
		t.Logf("%s city=%d settled=%s balance=%v carry=%v net=%d spent=%v trained=%d pending=%d forces=%+v dead=%d orders=%s events=%s ledger=%v", stage, id, raw.SettledAt, raw.Balance.Array(), raw.Carry, raw.Rate.Crop, cost, trained, pending, forces, dead[i], orders, events, ids)
	}
	m15Check(t, tx.Commit())
	return prev
}

// The repeat-raid scenario also races eight copies of a single command
// against eight private reads. A reader can see either committed version.
func m15ConcurrentDeparture(t *testing.T, s *GameService, players [2]TrainingTarget, cmd MarchCommand, prior int) MarchReceipt {
	t.Helper()
	ctx := t.Context()
	const copies = 8
	var revisions [2]int64
	for i, p := range players {
		city, e := s.City(ctx, p.World, p.Player, p.City)
		m15Check(t, e)
		revisions[i] = city.ReadRevision
	}
	var orders [copies]MarchReceipt
	var errors [copies * 2]error
	start := make(chan struct{})
	var group sync.WaitGroup
	for i := range copies {
		group.Go(func() {
			<-start
			orders[i], errors[i] = s.March(ctx, MarchTarget(players[0]), cmd)
		})
		group.Go(func() {
			<-start
			n := i % 2
			p := MarchTarget(players[n])
			var err error
			if i%4 < 2 {
				page, e := s.Marches(ctx, p, FeedQuery{Limit: 10})
				err = e
				if err == nil {
					delta := page.Revision - revisions[n]
					if delta < 0 || delta > 1 || int64(len(page.Items)) != delta {
						err = fmt.Errorf("partial departure at revision %d: %+v", revisions[n], page)
					} else if delta == 1 && (n == 0 && page.Items[0].Kind != "outbound" || n == 1 && (page.Items[0].Kind != "incoming" || page.Items[0].ID != 0)) {
						err = fmt.Errorf("wrong activity role: %+v", page)
					}
				}
			} else {
				page, e := s.Reports(ctx, p, FeedQuery{Limit: 10})
				err = e
				if err == nil && len(page.Items) != prior {
					err = fmt.Errorf("unexpected reports: %+v", page)
				}
			}
			errors[copies+i] = err
		})
	}
	close(start)
	group.Wait()
	for _, e := range errors {
		m15Check(t, e)
	}
	for _, o := range orders {
		if !reflect.DeepEqual(o, orders[0]) {
			t.Fatal("divergent receipts", orders)
		}
	}
	t.Logf("request=%s copies=%d reads=%d march=%d", cmd.Request, copies, copies, orders[0].MarchID)
	return orders[0]
}

func m15Recovery(t *testing.T, f *fixture, players [2]TrainingTarget, codes [2]string, previous [2]models.MistEconomy, live bool, wait func(time.Time)) {
	ctx, s := t.Context(), f.s
	var err error
	// Sample both cities before advancing the simulated clock again.
	var previews [2]TrainingPreview
	for i, p := range players {
		previews[i], err = s.TrainingPreview(ctx, p, codes[i], 1)
		m15Check(t, err)
	}
	for i, p := range players {
		q := previews[i]
		// Building the farm can consume iron needed for replacement.
		var delay int64
		for j, v := range q.Option.Cost.Array() {
			stock := previous[i]
			missing := v - stock.Balance.Array()[j]
			if missing <= 0 {
				continue
			}
			rate := stock.Rate.Array()[j]
			if rate <= 0 {
				t.Fatal("unrecoverable", p, j)
			}
			delay = max(delay, (missing*3600-stock.Carry[j]+rate-1)/rate)
		}
		ready := previous[i].SettledAt.Add(time.Duration(delay) * time.Second)
		t.Logf("city=%d can train=%d after farm at=%s earliest replacement=%s", p.City, q.Max, previous[i].SettledAt, ready)
		if (delay == 0) != (q.Max >= 1) {
			t.Fatal("unexpected replacement eligibility", p, q, delay)
		}
		if q.Max < 1 && !live {
			wait(ready.Add(-time.Second))
			before, e := s.TrainingPreview(ctx, p, codes[i], 1)
			m15Check(t, e)
			if before.Max != 0 {
				t.Fatal("early replacement", before)
			}
			wait(ready)
			after, e := s.TrainingPreview(ctx, p, codes[i], 1)
			m15Check(t, e)
			if after.Max < 1 {
				t.Fatal("late replacement", after)
			}
		}
	}
}
