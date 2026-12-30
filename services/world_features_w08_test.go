package services

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"my-clan-wars/models"
)

// Two real marches share an arrival second and defender. A one-queue page
// makes the page boundary observable without a capacity run.
func TestWorldFeaturesSettlementIsolation(t *testing.T) {
	if os.Getenv("SLG_W08") != "1" {
		t.Skip("set SLG_W08=1 with independent MySQL for paired settlement checks")
	}
	type result struct {
		firstPage, lastBattle, unrelatedCity time.Duration
		outcome                              [9]int64
	}
	run := func(t *testing.T, enabled bool) result {
		t.Helper()
		f, from, defender, command, first, _ := marchBattleFixture(t)
		db, ctx := f.s.DB, t.Context()
		secondSource := addMarchAttacker(t, f, defender.City, 4)
		observer := addMarchCity(t, f, "w08-unrelated")
		sel := marchSelectionFor(t, f, defender.City, 4)
		quote, err := f.s.MarchPreview(ctx, MarchTarget(secondSource), sel)
		if err != nil || !quote.Arrival.Equal(first.Preview.Arrival) {
			t.Fatal("expected shared arrival second", quote, err)
		}
		second, err := f.s.March(ctx, MarchTarget(secondSource), MarchCommand{
			MarchSelection: sel, Target: defender.City, Request: "w08-second", Version: quote.Version,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !first.Preview.ExpectedReturn.Equal(second.Preview.ExpectedReturn) {
			t.Fatal("expected shared return second")
		}
		reader, err := NewNoticeReader(db, bytes.Repeat([]byte{1}, 32))
		if err != nil {
			t.Fatal(err)
		}
		read := func() error {
			if !enabled {
				return nil
			}
			if _, err := reader.Brief(ctx, f.world, from.Player, ""); err != nil {
				return err
			}
			_, err := f.s.Encyclopedia(ctx, TrainingTarget{from.World, from.Player, from.City})
			return err
		}
		// Reuse two open connections in both modes. The measurement is
		// steady-state interference, not a cold connection handshake.
		db.SetMaxOpenConns(6)
		connection, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = db.PingContext(ctx); err != nil {
			connection.Close()
			t.Fatal(err)
		}
		if err = connection.Close(); err != nil {
			t.Fatal(err)
		}
		scanner := NewScanner(f.s, 1, 1, 1)
		page := func(after QueueID) (QueueID, error) {
			return scanner.CityPage(ctx, after, func() error { return nil })
		}
		f.clock.Store(first.Preview.Arrival.Unix())
		readDone := make(chan error, 1)
		go func() { readDone <- read() }()
		start := time.Now()
		cursor, err := page(QueueID{})
		if err != nil || cursor.City == 0 {
			t.Fatal("first page did not commit", cursor, err)
		}
		r := result{firstPage: time.Since(start)}
		city, err := f.s.City(ctx, observer.World, observer.Player, observer.City)
		if err != nil || city.PendingEvents || city.ID != observer.City {
			t.Fatal("unrelated city unavailable during remaining battle", err)
		}
		r.unrelatedCity = time.Since(start)
		if n := scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id IN (?,?)", first.MarchID, second.MarchID); n != 1 {
			t.Fatal("second battle must remain for the next page", n)
		}
		readNext := make(chan error, 1)
		go func() { readNext <- read() }()
		cursor, err = page(cursor)
		if err != nil || cursor.City != 0 {
			t.Fatal("the defender queue should wrap after the page cursor", cursor, err)
		}
		cursor, err = page(cursor)
		r.lastBattle = time.Since(start)
		if err != nil || cursor.City == 0 {
			t.Fatal("next visit to the defender queue did not commit", cursor, err)
		}
		for _, done := range []<-chan error{readDone, readNext} {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		secondLoot := scalar(t, db, "SELECT loot_wood+loot_clay+loot_iron+loot_crop FROM army_march WHERE id=?", second.MarchID)
		if secondLoot != 72*models.Unit {
			t.Fatal("wrong same-second battle order", secondLoot)
		}
		f.clock.Store(first.Preview.ExpectedReturn.Unix())
		cursor, err = page(QueueID{})
		if err != nil || cursor.City == 0 {
			t.Fatal("first return", cursor, err)
		}
		if _, err = page(cursor); err != nil {
			t.Fatal("second return", err)
		}
		ids := [2]int64{first.MarchID, second.MarchID}
		for i, tgt := range []MarchTarget{from, MarchTarget(secondSource)} {
			v, err := f.s.Marches(ctx, tgt, FeedQuery{ID: ids[i]})
			if err != nil || len(v.Items) != 1 || v.Items[0].Kind != "returned" {
				t.Fatal("return missing", v, err)
			}
		}
		replay, err := f.s.March(ctx, from, command)
		if err != nil || replay.MarchID != first.MarchID {
			t.Fatal("original receipt not replayed", replay, err)
		}
		build, err := f.s.Build(ctx, secondSource.World, secondSource.Player, secondSource.City, SiteCommand{2, "crop", 1}, "w08-after-war")
		if err != nil {
			t.Fatal("post-battle build", err)
		}
		f.clock.Store(build.FinishAt.Unix())
		if _, err = page(QueueID{}); err != nil {
			t.Fatal("post-battle build completion", err)
		}
		r.outcome = [9]int64{
			scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id IN (?,?) AND result=1", first.MarchID, second.MarchID),
			scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE world_id=? AND status<>1", f.world),
			scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE id=? AND status=1", build.ID),
			scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id IN (?,?)", from.City, secondSource.City),
			scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE world_id=?", f.world),
			scalar(t, db, "SELECT wood FROM city_mist_stock WHERE city_id=?", from.City),
			scalar(t, db, "SELECT clay FROM city_mist_stock WHERE city_id=?", from.City),
			scalar(t, db, "SELECT crop FROM city_mist_stock WHERE city_id=?", from.City),
			secondLoot,
		}
		if r.outcome[0] != 2 || r.outcome[1] != 0 || r.outcome[2] != 1 || r.outcome[3] != 9 {
			t.Fatal("unexpected settlement", r.outcome)
		}
		return r
	}
	var firstPages, lastBattles, unrelated []float64
	for pair := 0; pair < 6; pair++ {
		var outcomes [2]result
		for ii := 0; ii < 2; ii++ {
			mode := (pair + ii) % 2
			t.Run(fmt.Sprintf("pair%d-enabled%t", pair, mode == 1), func(t *testing.T) {
				outcomes[mode] = run(t, mode == 1)
				t.Logf("W08 settlement %+v", outcomes[mode])
			})
		}
		if t.Failed() {
			return
		}
		off, on := outcomes[0], outcomes[1]
		if off.firstPage == 0 || on.firstPage == 0 {
			continue
		}
		if off.outcome != on.outcome {
			t.Fatalf("settlement differs: off %v on %v", off.outcome, on.outcome)
		}
		if pair == 0 {
			continue
		}
		diff := func(a, b time.Duration) float64 { return 100 * (float64(b)/float64(a) - 1) }
		firstPages = append(firstPages, diff(off.firstPage, on.firstPage))
		lastBattles = append(lastBattles, diff(off.lastBattle, on.lastBattle))
		unrelated = append(unrelated, diff(off.unrelatedCity, on.unrelatedCity))
	}
	for _, metric := range []struct {
		name    string
		samples []float64
	}{
		{"first page", firstPages}, {"last battle", lastBattles}, {"unrelated city", unrelated},
	} {
		if len(metric.samples) == 0 {
			continue
		}
		slices.Sort(metric.samples)
		median := metric.samples[len(metric.samples)/2]
		t.Logf("W08 settlement paired %s delta percent %.2f all=%v", metric.name, median, metric.samples)
		if median > 10 {
			t.Errorf("%s median regression %.2f%% exceeds the 10%% budget", metric.name, median)
		}
	}
}
