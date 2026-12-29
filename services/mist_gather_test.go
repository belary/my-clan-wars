package services

import (
	"errors"
	"my-clan-wars/models"
	"testing"
	"time"
)

func gatherFixture(t *testing.T) (*fixture, MarchTarget, map[string]MarchSelection) {
	t.Helper()
	f, base := trainingFixture(t)
	home := MarchTarget(base)
	db := f.s.DB
	f.s.CityActors = true
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", home.World)
	exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", home.City)
	seedMarchAttacker(t, f, home.City, 6)
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,2 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_light_cav'`, home.City, home.World)
	rebuildBattleFixture(t, f, home.City)
	guide, err := f.s.MistGuide(t.Context(), home.World, home.Player, home.City)
	if err != nil {
		t.Fatal(err)
	}
	sites := map[string]MarchSelection{}
	for _, c := range guide.Cells {
		if r := c.Resource; r != nil {
			if c.Camp != nil || c.Village != "" || r.Cap != 96*models.Unit {
				t.Fatal(c)
			}
			sites[r.Code] = MarchSelection{X: c.X, Y: c.Y, TargetType: "resource", Mode: modeGather, ResourceCode: r.Code, Code: "obs_shield", Quantity: 3}
		}
	}
	if len(sites) != 4 {
		t.Fatal(sites)
	}
	return f, home, sites
}

func TestMySQLG07Dispatch(t *testing.T) {
	f, home, sites := gatherFixture(t)
	ctx := t.Context()
	type attempt struct {
		cmd MarchCommand
		r   MarchReceipt
		err error
	}
	results := make(chan attempt, 2)
	gate := make(chan struct{})
	for _, code := range []string{"iron", "wood"} {
		cmd := scoutOrder(t, f, home, 0, sites[code], "g07-"+code)
		go func() {
			<-gate
			s := &GameService{DB: f.s.DB, Now: f.s.Now, MaxCatchup: 64}
			r, err := s.March(ctx, home, cmd)
			results <- attempt{cmd, r, err}
		}()
	}
	close(gate)
	win, other := <-results, <-results
	if win.err != nil {
		win, other = other, win
	}
	if win.err != nil || !errors.Is(other.err, ErrGatherBusy) {
		t.Fatal(win.err, other.err)
	}
	r := win.r
	if replay, err := f.s.March(ctx, home, win.cmd); err != nil || replay.MarchID != r.MarchID {
		t.Fatal(replay, err)
	}
	for _, scout := range []bool{true, false} {
		sel := scoutCamps(t, f, home)[0]
		sel.Scout = scout
		p, err := f.s.MarchPreview(ctx, home, sel)
		if err != nil || scout && (p.Used != 0 || p.Limit != 3) || !scout && (p.Used != 1 || p.Limit != 5) {
			t.Fatal(p, err)
		}
	}
	scoutAdvance(t, f, r.Preview.Arrival)
	if c := f.city(t); c.Garrison[0].Quantity != 3 || c.ActiveMarch.Find(r.MarchID).Status != 1 || c.TroopUpkeep != 10*models.Unit {
		t.Fatal(c)
	}
	if _, err := f.s.March(ctx, home, other.cmd); !errors.Is(err, ErrGatherBusy) {
		t.Fatal(err)
	}
	scoutAdvance(t, f, r.Preview.ExpectedReturn)
	if c := f.city(t); c.ActiveMarch != nil || c.Garrison[0].Quantity != 6 || c.TroopUpkeep != 10*models.Unit {
		t.Fatal(c)
	}
	if _, err := f.s.MarchPreview(ctx, home, win.cmd.MarchSelection); !errors.Is(err, ErrGatherRecovering) {
		t.Fatal(err)
	}
	f.clock.Store(r.Preview.Arrival.Add(4 * time.Hour).Unix())
	if _, err := f.s.MarchPreview(ctx, home, win.cmd.MarchSelection); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLG07Preview(t *testing.T) {
	f, home, sites := gatherFixture(t)
	sel := sites["iron"]
	inf, err := f.s.MarchPreview(t.Context(), home, sel)
	if err != nil || inf.GatherAmount != 72*models.Unit || inf.BreaksProtection {
		t.Fatal(inf, err)
	}
	sel.Code, sel.Quantity = "obs_light_cav", 2
	cav, err := f.s.MarchPreview(t.Context(), home, sel)
	if err != nil || cav.GatherAmount != 96*models.Unit || cav.MaxCarry != 112*models.Unit || cav.Seconds >= inf.Seconds || cav.Version == inf.Version {
		t.Fatal(cav, err)
	}
	t.Logf("iron (%d,%d) infantry 72/%ds cavalry 96/%ds one way", sel.X, sel.Y, inf.Seconds, cav.Seconds)
}
