package services

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"
)

func seasonFixture(t *testing.T) (*fixture, []TrainingTarget) {
	t.Helper()
	f := mistFixture(t)
	ordinary := governanceTarget(f)
	guide, err := f.s.MistGuide(t.Context(), ordinary.World, ordinary.Player, ordinary.City)
	if err != nil || guide.Season != nil {
		t.Fatal(guide.Season, err)
	}
	startSettlementAt := f.clock.Load()
	config := MistSeasonConfig{72, [3]int{10, 12, 16}}
	world, err := f.s.CreateMistSeasonWorld(t.Context(), "season-test", 42, os.DirFS("../docs/design"), config)
	if err != nil {
		t.Fatal(err)
	}
	f.world = world
	homes := make([]TrainingTarget, 4)
	for i := range homes {
		homes[i] = addMarchCity(t, f, fmt.Sprint("season-player-", i))
		settlementResidence(t, f, homes[i])
	}
	if scalar(t, f.s.DB, "SELECT UNIX_TIMESTAMP(starts_at) FROM mist_season WHERE world_id=?", world) != startSettlementAt ||
		scalar(t, f.s.DB, "SELECT TIMESTAMPDIFF(HOUR,starts_at,ends_at) FROM mist_season WHERE world_id=?", world) != 72 {
		t.Fatal("wrong season clock")
	}
	same, err := f.s.CreateMistSeasonWorld(t.Context(), "season-test", 42, nil, config)
	if err != nil || same != world {
		t.Fatal(same, err)
	}
	config.DurationHours++
	if _, err := f.s.CreateMistSeasonWorld(t.Context(), "season-test", 42, nil, config); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	return f, homes
}

func TestMySQLSeasonStrategicCities(t *testing.T) {
	f, homes := seasonFixture(t)
	ctx, db := t.Context(), f.s.DB
	type founding struct {
		home    TrainingTarget
		site    MapCell
		seconds int64
		trip    SettlementExpedition
		wake    Wake
	}
	var trips []founding
	used := map[[2]int]bool{}
	for _, home := range homes {
		for _, site := range settlementCells(t, f, home) {
			key := [2]int{site.X, site.Y}
			if used[key] {
				continue
			}
			quote, err := f.s.PreviewSettlement(ctx, home, site.X, site.Y)
			if err != nil {
				t.Fatal(err)
			}
			used[key] = true
			trips = append(trips, founding{home: home, site: site, seconds: int64(quote.Return.Sub(quote.Arrival) / time.Second)})
			break
		}
	}
	if len(trips) != 4 {
		t.Fatalf("found only %d distinct sites", len(trips))
	}
	sort.SliceStable(trips, func(i, j int) bool { return trips[i].seconds > trips[j].seconds })
	team := createAlliance(t, f, trips[0].home, trips[1].home, "pair")
	if _, err := f.s.ChangeAlliance(ctx, trips[1].home, acceptAllianceCmd(team, trips[0].home)); err != nil {
		t.Fatal(err)
	}
	due := f.clock.Load() + trips[0].seconds
	for i := range trips {
		p := &trips[i]
		f.clock.Store(due - p.seconds)
		p.trip = startSettlement(t, f, p.home, p.site)
		p.wake = settlementWake(t, f, p.home, p.trip.ID, settlementArrivalEvent)
	}
	f.clock.Store(due)
	if err := f.s.HandleWake(ctx, trips[3].wake); !errors.Is(err, ErrBacklog) {
		t.Fatal(err)
	}
	for _, p := range trips {
		if err := f.s.HandleWake(ctx, p.wake); err != nil {
			t.Fatal(err)
		}
	}
	last := trips[3]
	guide, err := f.s.MistGuide(ctx, last.home.World, last.home.Player, last.home.City)
	if err != nil || guide.Season == nil || guide.Objective != nil || len(guide.Season.Cities) != 3 {
		t.Fatal(guide.Season, err)
	}
	if len(guide.Season.Ranks) != 1 || guide.Season.Ranks[0].Rate != 22 {
		t.Fatal(guide.Season.Ranks)
	}
	f.clock.Store(last.trip.Return.Unix())
	if err := f.s.HandleWake(ctx, settlementWake(t, f, last.home, last.trip.ID, settlementReturnEvent)); err != nil {
		t.Fatal(err)
	}
	view, err := f.s.Settlement(ctx, last.home)
	if err != nil || view.Expedition.Status != 3 || view.HasBranch {
		t.Fatal(view, err)
	}
	if _, err := f.s.StartSettlement(ctx, last.home, "full", last.site.X, last.site.Y); !errors.Is(err, ErrStrategicCitiesFull) {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	member := scalar(t, db, "SELECT world_player_id FROM city WHERE id=?", last.home.City)
	for i, city := range guide.Season.Cities {
		want := trips[i]
		if city.SiegeObjective == nil || city.X != want.site.X || city.Y != want.site.Y || city.Rate != [3]int{10, 12, 16}[i] {
			t.Fatal(city, want.site)
		}
		if err := siegeEligibility(ctx, tx, MarchTarget(last.home), member, city.ID, time.Unix(due, 0).Add(3*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMySQLSeasonControlScores(t *testing.T) {
	f, homes := seasonFixture(t)
	a, b, c, d := homes[0], homes[1], homes[2], homes[3]
	ctx, db := t.Context(), f.s.DB
	teamA := createAlliance(t, f, a, b, "AAA")
	teamB := createAlliance(t, f, c, d, "BBB")
	if _, err := f.s.ChangeAlliance(ctx, d, acceptAllianceCmd(teamB, c)); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(24 * 3600)
	trip := startSettlement(t, f, b, settlementCells(t, f, b)[0])
	f.clock.Store(trip.Arrival.Unix())
	if err := f.s.HandleWake(ctx, settlementWake(t, f, b, trip.ID, settlementArrivalEvent)); err != nil {
		t.Fatal(err)
	}
	branch := b
	branch.City = scalar(t, db, "SELECT new_city_id FROM mist_settlement WHERE id=?", trip.ID)
	prepareSeasonAttacker(t, f, d)
	target := marchSelectionFor(t, f, branch.City, 5)
	target.Mode = modeSiege
	f.clock.Add(2 * 3600)
	quote, err := f.s.MarchPreview(ctx, MarchTarget(d), target)
	if err != nil {
		t.Fatal(err)
	}
	depart := trip.Arrival.Unix() + max(7200, 9000-int64(quote.Seconds))
	arrived := depart + int64(quote.Seconds)
	f.clock.Store(arrived - 9000)
	if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(teamA, a)); err != nil {
		t.Fatal(err)
	}
	f.clock.Store(depart)
	cmd := siegeCommand(t, siegeFixture{fixture: f, branch: branch}, d, 5, "score-siege")
	march, err := f.s.March(ctx, MarchTarget(d), cmd)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(arrived)
	leave := AllianceCommand{Request: "leave-after-siege", Action: "leave", Alliance: teamA.Alliance, Peer: a.City}
	if _, err := f.s.ChangeAlliance(ctx, b, leave); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ChangeAlliance(ctx, b, leave); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=? AND result=1", march.MarchID) != 1 {
		t.Fatal("expected one occupation")
	}
	score := func(id int64) int64 {
		return scalar(t, db, "SELECT score_units FROM mist_alliance_score WHERE world_id=? AND alliance_id=?", f.world, id)
	}
	if score(teamA.Alliance) != 90000 || score(teamB.Alliance) != 0 {
		t.Fatal(score(teamA.Alliance), score(teamB.Alliance))
	}
	f.clock.Add(5400)
	for range 2 {
		guide, err := f.s.MistGuide(ctx, d.World, d.Player, d.City)
		if err != nil || len(guide.Season.Ranks) != 2 || guide.Season.Ranks[1].Units != 54000 {
			t.Fatal(guide.Season, err)
		}
	}
	if score(teamB.Alliance) != 0 {
		t.Fatal("read wrote score")
	}
	removed := AllianceCommand{Request: "kick-occupier", Action: "remove", Alliance: teamB.Alliance, Peer: d.City}
	if _, err := f.s.ChangeAlliance(ctx, c, removed); err != nil {
		t.Fatal(err)
	}
	if score(teamB.Alliance) != 54000 {
		t.Fatal(score(teamB.Alliance))
	}
	f.clock.Add(900)
	if _, err := f.s.ChangeAlliance(ctx, a, AllianceCommand{Request: "invite-d", Action: "invite", Alliance: teamA.Alliance, Peer: d.City}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ChangeAlliance(ctx, d, acceptAllianceCmd(teamA, a)); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(1)
	if _, err := f.s.ChangeAlliance(ctx, d, AllianceCommand{Request: "leave-one-second", Action: "leave", Alliance: teamA.Alliance, Peer: a.City}); err != nil {
		t.Fatal(err)
	}
	if score(teamA.Alliance) != 90010 || score(teamB.Alliance) != 54000 {
		t.Fatal(score(teamA.Alliance), score(teamB.Alliance))
	}
	if _, err := f.s.ChangeAlliance(ctx, c, AllianceCommand{Request: "disband-b", Action: "disband", Alliance: teamB.Alliance}); err != nil {
		t.Fatal(err)
	}
	guide, err := f.s.MistGuide(ctx, d.World, d.Player, d.City)
	if err != nil || !guide.Season.Ranks[1].Disbanded || guide.Season.Ranks[1].Units != 54000 {
		t.Fatal(guide.Season, err)
	}
}

func prepareSeasonAttacker(t *testing.T, f *fixture, d TrainingTarget) {
	t.Helper()
	db := f.s.DB
	exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,30,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='rally'`, d.City, f.world)
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,5 FROM cfg_troop t
 JOIN city c ON c.id=? JOIN world_player w ON c.world_player_id=w.id AND w.faction_id=t.faction_id AND w.ruleset_id=t.ruleset_id
 WHERE t.code='obs_shield'`, d.City, d.City)
	rebuildAidCity(t, f, d.City)
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
}

func TestMySQLSeasonFinalization(t *testing.T) {
	f, homes := seasonFixture(t)
	a, b, c, d := homes[0], homes[1], homes[2], homes[3]
	ctx, db := t.Context(), f.s.DB
	teamA := createAlliance(t, f, a, b, "AAA")
	teamB := createAlliance(t, f, d, c, "BBB")
	f.clock.Add(24 * 3600)
	trial := startSettlement(t, f, a, settlementCells(t, f, a)[0])
	f.clock.Store(trial.Arrival.Unix())
	if err := f.s.HandleWake(ctx, settlementWake(t, f, a, trial.ID, settlementArrivalEvent)); err != nil {
		t.Fatal(err)
	}
	branch := a
	branch.City = scalar(t, db, "SELECT new_city_id FROM mist_settlement WHERE id=?", trial.ID)
	prepareSeasonAttacker(t, f, d)
	target := marchSelectionFor(t, f, branch.City, 5)
	target.Mode = modeSiege
	f.clock.Add(3 * 3600)
	quote, err := f.s.MarchPreview(ctx, MarchTarget(d), target)
	if err != nil {
		t.Fatal(err)
	}
	ends := scalar(t, db, "SELECT UNIX_TIMESTAMP(ends_at) FROM mist_season WHERE world_id=?", f.world)
	site := settlementCells(t, f, c)[0]
	foundQuote, err := f.s.PreviewSettlement(ctx, c, site.X, site.Y)
	if err != nil {
		t.Fatal(err)
	}
	oneWay := int64(foundQuote.Return.Sub(foundQuote.Arrival) / time.Second)
	f.clock.Store(ends - oneWay)
	if _, err := f.s.PreviewSettlement(ctx, c, site.X, site.Y); !errors.Is(err, ErrSeasonClosed) {
		t.Fatal(err)
	}
	f.clock.Add(-1)
	if q, err := f.s.PreviewSettlement(ctx, c, site.X, site.Y); err != nil || q.Arrival.Unix() != ends-1 || q.Return.Unix() <= ends {
		t.Fatal(q, err)
	}
	f.clock.Store(ends - int64(quote.Seconds))
	if _, err := f.s.MarchPreview(ctx, MarchTarget(d), target); !errors.Is(err, ErrSeasonClosed) {
		t.Fatal(err)
	}
	f.clock.Add(-1)
	cmd := siegeCommand(t, siegeFixture{fixture: f, branch: branch}, d, 5, "last-siege")
	march, err := f.s.March(ctx, MarchTarget(d), cmd)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(max(ends+1, march.Preview.ExpectedReturn.Unix()))
	restarted := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
	if err := restarted.CloseDueMistSeasons(ctx); err != nil {
		t.Fatal(err)
	}
	guide, err := restarted.MistGuide(ctx, d.World, d.Player, d.City)
	if err != nil || guide.Season.Result != nil || !guide.Season.Finalizing {
		t.Fatal(guide.Season, err)
	}
	disband := AllianceCommand{Request: "disband-a", Action: "disband", Alliance: teamA.Alliance}
	if _, err := restarted.ChangeAlliance(ctx, a, disband); !errors.Is(err, ErrSeasonFinalizing) {
		t.Fatal(err)
	}
	if err := restarted.HandleWake(ctx, Wake{World: f.world, City: branch.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE world_id=? AND event_type=3 AND subject_id=?", f.world, march.MarchID)}); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `CREATE TRIGGER g13_final_fault BEFORE UPDATE ON mist_season FOR EACH ROW
 SIGNAL SQLSTATE '40001' SET MYSQL_ERRNO=1213,MESSAGE_TEXT='rollback final standings'`)
	err = restarted.CloseDueMistSeasons(ctx)
	exec(t, db, "DROP TRIGGER g13_final_fault")
	if !Transient(err) || scalar(t, db, "SELECT score_units FROM mist_alliance_score WHERE world_id=? AND alliance_id=?", f.world, teamB.Alliance) != 0 {
		t.Fatal("failed close wrote score", err)
	}
	for range 2 {
		if err := restarted.CloseDueMistSeasons(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := restarted.ChangeAlliance(ctx, a, disband); err != nil {
		t.Fatal(err)
	}
	guide, err = restarted.MistGuide(ctx, d.World, d.Player, d.City)
	if err != nil || guide.Season.Result == nil {
		t.Fatal(guide.Season, err)
	}
	result := guide.Season.Result
	if len(result.Winners) != 1 || result.Winners[0] != fmt.Sprint(teamA.Alliance) || result.Ranks[0].Disbanded ||
		result.Ranks[0].Units != (ends-1-trial.Arrival.Unix())*10 || result.Ranks[1].Units != 10 {
		t.Fatal(result)
	}
	if err := restarted.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id=? AND status=2", march.MarchID) != 1 {
		t.Fatal("return after cutoff not settled")
	}
}

func TestMySQLSeasonFinalRanking(t *testing.T) {
	for _, units := range []int64{0, 3600} {
		t.Run(fmt.Sprint(units), func(t *testing.T) {
			f, homes := seasonFixture(t)
			a := createAlliance(t, f, homes[0], homes[1], "AAA")
			b := createAlliance(t, f, homes[2], homes[3], "BBB")
			exec(t, f.s.DB, "UPDATE mist_alliance_score SET score_units=? WHERE world_id=?", units, f.world)
			f.clock.Add(72 * 3600)
			if err := f.s.CloseDueMistSeasons(t.Context()); err != nil {
				t.Fatal(err)
			}
			guide, err := f.s.MistGuide(t.Context(), f.world, homes[0].Player, homes[0].City)
			if err != nil || guide.Season.Result == nil {
				t.Fatal(guide.Season, err)
			}
			result := guide.Season.Result
			if units == 0 && len(result.Winners) != 0 || units > 0 && fmt.Sprint(result.Winners) != fmt.Sprint([]string{fmt.Sprint(a.Alliance), fmt.Sprint(b.Alliance)}) {
				t.Fatal(result)
			}
		})
	}
}
