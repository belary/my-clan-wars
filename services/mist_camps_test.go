package services

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestMySQLCampLoop(t *testing.T) {
	f := mistFixture(t)
	db, ctx := f.s.DB, t.Context()
	world, err := f.s.CreateMistWorld(ctx, "solo-camps", 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	joined, err := f.s.JoinMist(ctx, world, f.player, f.faction, "Solo")
	if err != nil {
		t.Fatal(err)
	}
	tgt := MarchTarget{world, f.player, joined.CityID}
	f.s.CityActors = true
	exec(t, db, "UPDATE game_world SET march_enabled=1,training_enabled=1 WHERE id=?", tgt.World)
	exec(t, db, "UPDATE city_mist_stock SET wood=warehouse_capacity,clay=warehouse_capacity,iron=warehouse_capacity,crop=granary_capacity WHERE city_id=?", tgt.City)
	startMarchTroops(t, f, TrainingTarget(tgt), 6)

	findCamps := func(t *testing.T) (MapCell, MapCell, MapCell) {
		t.Helper()
		guide, err := f.s.MistGuide(ctx, tgt.World, tgt.Player, tgt.City)
		if err != nil {
			t.Fatal(err)
		}
		var goblin, other, bandit MapCell
		counts := map[string]int{}
		for _, cell := range guide.Cells {
			if cell.Camp == nil {
				continue
			}
			if !campTerrain(cell.Kind) || cell.Village != "" {
				t.Fatal("invalid camp tile", cell)
			}
			counts[cell.Camp.Code]++
			switch cell.Camp.Code {
			case "goblin":
				if goblin.Camp == nil {
					goblin = cell
				} else {
					other = cell
				}
			case "bandit":
				bandit = cell
			}
		}
		if len(counts) != 3 || counts["goblin"] != 2 || counts["bandit"] != 2 || counts["mine"] != 1 {
			t.Fatal(counts)
		}
		return goblin, other, bandit
	}
	goblin, other, bandit := findCamps(t)
	selectCamp := func(cell MapCell, count int64) MarchSelection {
		return MarchSelection{X: cell.X, Y: cell.Y, Code: "obs_shield", Quantity: count, TargetType: "camp", CampCode: cell.Camp.Code}
	}
	send := func(t *testing.T, sel MarchSelection, req string) (MarchCommand, MarchReceipt) {
		t.Helper()
		preview, err := f.s.MarchPreview(ctx, tgt, sel)
		if err != nil || preview.Target != 0 || preview.TargetType != "camp" || preview.CampCode != sel.CampCode || preview.BreaksProtection {
			t.Fatal(preview, err)
		}
		cmd := MarchCommand{MarchSelection: sel, Request: req, Version: preview.Version}
		receipt, err := f.s.March(ctx, tgt, cmd)
		if err != nil || !reflect.DeepEqual(receipt.Preview, preview) {
			t.Fatal(receipt, err)
		}
		return cmd, receipt
	}
	arrive := func(t *testing.T, receipt MarchReceipt) {
		t.Helper()
		id := scalar(t, db, "SELECT id FROM world_event WHERE event_type=5 AND city_id=? AND peer_city_id=0 AND subject_id=?", tgt.City, receipt.MarchID)
		f.clock.Store(receipt.Preview.Arrival.Unix())
		wake := Wake{World: tgt.World, City: tgt.City, Event: id}
		if err := f.s.HandleWake(ctx, wake); err != nil {
			t.Fatal(err)
		}
		if err := f.s.HandleWake(ctx, wake); err != nil {
			t.Fatal(err)
		}
	}

	var first MarchReceipt
	var original MarchCommand
	if !t.Run("protected_solo_departure", func(t *testing.T) {
		sel := selectCamp(goblin, 3)
		sel.CampCode = "mine"
		if _, err := f.s.MarchPreview(ctx, tgt, sel); !errors.Is(err, ErrMarchTarget) {
			t.Fatal("wrong camp code", err)
		}
		original, first = send(t, selectCamp(goblin, 3), "camp-first")
		if scalar(t, db, "SELECT COUNT(*) FROM world_player WHERE world_id=?", tgt.World) != 1 ||
			scalar(t, db, `SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND source_type=3 AND resource_type=1 AND line_no=1
 AND effective_at>TIMESTAMPADD(HOUR,-24,?) AND NOT EXISTS (SELECT 1 FROM army_march WHERE source_city_id=? AND target_city_id IS NOT NULL)`,
				tgt.City, first.Departure, tgt.City) != 1 {
			t.Fatal("expedition did not preserve protection")
		}
		incoming, err := f.s.IncomingMarches(ctx, tgt)
		if err != nil || len(incoming.Items) != 0 {
			t.Fatal(incoming, err)
		}
	}) {
		t.FailNow()
	}
	if !t.Run("victory_loot_and_return", func(t *testing.T) {
		arrive(t, first)
		report, err := f.s.Reports(ctx, tgt, FeedQuery{Limit: 5})
		loot := models.Goods{Wood: 30 * models.Unit, Clay: 10 * models.Unit, Iron: 8 * models.Unit, Crop: 24 * models.Unit}
		if err != nil || len(report.Items) != 1 {
			t.Fatal(report, err)
		}
		battle := report.Items[0]
		if battle.Role != "attacker" || battle.Winner != 1 || battle.Attack != 3 || battle.Defense != 2 ||
			battle.AttackLoss != 0 || battle.DefenseLoss != 2 || battle.Loot != loot {
			t.Fatal(battle)
		}
		n, err := f.s.BattleNotifications(ctx, tgt)
		if err != nil || n.Unread != 1 || n.ReportID != report.Items[0].ID || n.Role != "attacker" {
			t.Fatal(n, err)
		}
		if err = f.s.ReadBattleNotifications(ctx, tgt, []int64{n.ReportID}); err != nil {
			t.Fatal(err)
		}
		if count := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND source_type=2 AND reason=4", tgt.City); count != 0 {
			t.Fatal("loot credited before return", count)
		}
		view, err := f.s.Marches(ctx, tgt, FeedQuery{ID: first.MarchID})
		if err != nil || len(view.Items) != 1 || view.Items[0].Kind != "returning" || view.Items[0].Cargo == nil || *view.Items[0].Cargo != loot {
			t.Fatal(view, err)
		}
		f.clock.Store(first.Preview.ExpectedReturn.Unix())
		if err = f.s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		view, err = f.s.Marches(ctx, tgt, FeedQuery{ID: first.MarchID})
		if err != nil || len(view.Items) != 1 || view.Items[0].Kind != "returned" || view.Items[0].Quantity != "3" ||
			view.Items[0].Received == nil || *view.Items[0].Received != loot ||
			scalar(t, db, "SELECT SUM(delta) FROM resource_ledger WHERE city_id=? AND source_type=2 AND reason=4", tgt.City) != 72*models.Unit {
			t.Fatal(view, err)
		}
	}) {
		t.FailNow()
	}
	if !t.Run("defeat_no_reward_retry", func(t *testing.T) {
		_, failed := send(t, selectCamp(bandit, 1), "camp-defeat")
		arrive(t, failed)
		if scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id=? AND status=2 AND return_at IS NULL AND loot_wood+loot_clay+loot_iron+loot_crop=0", failed.MarchID) != 1 ||
			scalar(t, db, "SELECT COUNT(*) FROM march_troop WHERE march_id=? AND quantity=0", failed.MarchID) != 1 ||
			scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE event_type=4 AND subject_id=?", failed.MarchID) != 0 {
			t.Fatal("defeat must remove the troop and release the slot with no cargo")
		}
		reports, err := f.s.Reports(ctx, tgt, FeedQuery{Limit: 5})
		if err != nil || len(reports.Items) != 2 || reports.Items[0].Winner != 2 || reports.Items[0].AttackLoss != 1 || reports.Items[0].Loot != (models.Goods{}) {
			t.Fatal(reports, err)
		}
		_, retry := send(t, selectCamp(bandit, 2), "camp-retry")
		arrive(t, retry)
		if scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=? AND result=1 AND defender_snapshot->>'$.quantity'='4' AND casualties->>'$.AttackerLoss'='1'", retry.MarchID) != 1 {
			t.Fatal("retry must face the full guard and settle losses")
		}
		f.clock.Store(retry.Preview.ExpectedReturn.Unix())
		if err = f.s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}) {
		t.FailNow()
	}
	t.Run("same_tile_ready_at_four_hours", func(t *testing.T) {
		ready := first.Preview.Arrival.Add(4 * time.Hour)
		f.clock.Store(ready.Unix() - 1)
		got, separate, _ := findCamps(t)
		if got.X != goblin.X || got.Y != goblin.Y || !got.Camp.ReadyAt.Equal(ready) ||
			separate.X != other.X || separate.Y != other.Y || !separate.Camp.ReadyAt.IsZero() {
			t.Fatal(got, separate)
		}
		if _, err := f.s.MarchPreview(ctx, tgt, original.MarchSelection); !errors.Is(err, ErrCampRecovering) {
			t.Fatal(err)
		}
		if replay, err := f.s.March(ctx, tgt, original); err != nil || !reflect.DeepEqual(replay, first) {
			t.Fatal(replay, err)
		}
		original.Request = "camp-during-recovery"
		if _, err := f.s.March(ctx, tgt, original); !errors.Is(err, ErrCampRecovering) {
			t.Fatal(err)
		}
		f.clock.Store(ready.Unix())
		got, _, _ = findCamps(t)
		if !got.Camp.ReadyAt.IsZero() {
			t.Fatal(got.Camp.ReadyAt)
		}
		send(t, original.MarchSelection, "camp-after-recovery")
	})
}

func TestMySQLCampModeAcceptance(t *testing.T) {
	const u = models.Unit
	for _, tc := range []struct {
		mode            string
		loss, guardLoss int64
		loot            models.Goods
	}{
		{modeAttack, 1, 4, models.Goods{Wood: 45454546, Clay: 38181818, Iron: 18181818, Crop: 18181818}},
		{modeRaid, 0, 2, models.Goods{Wood: 50 * u, Clay: 42 * u, Iron: 20 * u, Crop: 20 * u}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			f, base := trainingFixture(t)
			home := MarchTarget(base)
			s, ctx := f.s, t.Context()
			s.CityActors = true
			exec(t, s.DB, "UPDATE game_world SET march_enabled=1 WHERE id=?", home.World)
			seedMarchAttacker(t, f, home.City, 6)
			exec(t, s.DB, "UPDATE city_mist_stock SET wood=300000000,clay=300000000,iron=300000000,crop=300000000 WHERE city_id=?", home.City)
			var bandit MarchSelection
			for _, camp := range scoutCamps(t, f, home) {
				if camp.CampCode == "bandit" {
					bandit = camp
					break
				}
			}
			bandit.Scout, bandit.Quantity, bandit.Mode = false, 6, tc.mode
			cmd := scoutOrder(t, f, home, 0, bandit, "bandit-comparison")
			receipt, err := s.March(ctx, home, cmd)
			hcPrivateOK(t, err)
			scoutAdvance(t, f, receipt.Preview.ExpectedReturn)
			reports, err := s.Reports(ctx, home, FeedQuery{Limit: 1})
			hcPrivateOK(t, err)
			report := reports.Items[0]
			if report.Winner != 1 || report.AttackLoss != tc.loss || report.DefenseLoss != tc.guardLoss || report.Loot != tc.loot {
				t.Fatal(report)
			}
			moves, err := s.Marches(ctx, home, FeedQuery{ID: receipt.MarchID})
			hcPrivateOK(t, err)
			returned := moves.Items[0]
			if returned.Kind != "returned" || returned.Quantity != fmt.Sprint(6-tc.loss) || returned.Received == nil || *returned.Received != tc.loot || returned.Overflow == nil || *returned.Overflow != (models.Goods{}) {
				t.Fatal(returned)
			}
			t.Logf("attack losses=%d, guard losses=%d, received=%v, overflow=%v", report.AttackLoss, report.DefenseLoss, *returned.Received, *returned.Overflow)
			if tc.mode != modeRaid {
				return
			}

			// Wait for the same camp to recover, then verify a failed raid
			// leaves it open for a new request.
			scoutAdvance(t, f, receipt.Preview.Arrival.Add(campRecovery))
			bandit.Quantity = 1
			failed, err := s.March(ctx, home, scoutOrder(t, f, home, 0, bandit, "raid-loss"))
			hcPrivateOK(t, err)
			scoutAdvance(t, f, failed.Preview.Arrival)
			reports, err = s.Reports(ctx, home, FeedQuery{Limit: 1})
			hcPrivateOK(t, err)
			if r := reports.Items[0]; r.Winner != 2 || r.AttackLoss != 1 || r.Loot != (models.Goods{}) {
				t.Fatal(r)
			}

			bandit.Quantity = 3
			raid := scoutOrder(t, f, home, 0, bandit, "raid-retry")
			bandit.Mode = modeAttack
			attack := scoutOrder(t, f, home, 0, bandit, "attack-retry")
			start := make(chan struct{})
			results := make(chan error, 2)
			for _, retry := range []MarchCommand{raid, attack} {
				go func() { <-start; _, err := s.March(ctx, home, retry); results <- err }()
			}
			close(start)
			first, second := <-results, <-results
			if first != nil {
				first, second = second, first
			}
			if first != nil || !errors.Is(second, ErrMarchPending) {
				t.Fatal(first, second)
			}
		})
	}
}
