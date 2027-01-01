package services

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"sync"
	"testing"

	"my-clan-wars/models"
	"my-clan-wars/settings"
)

func TestMySQLG18Overview(t *testing.T) {
	f := g17Fixture(t)
	db, ctx := f.s.DB, t.Context()
	f.clock.Add(7200)
	g17Place(t, f.fixture, f.first, 36, 30)
	g17Place(t, f.fixture, f.second, 34, 30)
	siege, err := f.s.March(ctx, MarchTarget(f.first), siegeCommand(t, f, f.first, 4, "g18-overview-siege"))
	if err != nil {
		t.Fatal(err)
	}
	ordinary, _ := hcSend(t, f.fixture, MarchTarget(f.second), f.branch.City, 1, "g18-overview-first")
	hcSend(t, f.fixture, MarchTarget(f.first), f.owner.City, 1, "g18-overview-home")
	revision := scalar(t, db, "SELECT SUM(read_rev) FROM city_mist_stock")
	page, err := f.s.DefenseOverview(ctx, MarchTarget(f.owner))
	if err != nil || len(page.Items) != 2 {
		t.Fatal(page, err)
	}
	branch := page.Items[0]
	if branch.City != f.branch.City || branch.Count != 2 || branch.First.Siege || !branch.First.Due.Equal(ordinary.Preview.Arrival) ||
		branch.Siege == nil || !branch.Siege.Due.Equal(siege.Preview.Arrival) || page.Items[1].City != f.owner.City {
		t.Fatalf("bad overview %+v", page.Items)
	}
	q, err := f.s.PreviewTroopTransfer(ctx, f.owner, g17Selection(f.branch.City, 0, 1))
	if err != nil || q.Incoming == nil || q.Siege == nil || !q.Incoming.Equal(ordinary.Preview.Arrival) || !q.Siege.Equal(siege.Preview.Arrival) {
		t.Fatal(q, err)
	}
	if _, err = f.s.DefenseOverview(ctx, MarchTarget{World: f.world, Player: f.first.Player, City: f.branch.City}); !errors.Is(err, ErrPrivateMissing) {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT SUM(read_rev) FROM city_mist_stock"); n != revision {
		t.Fatal("overview changed revision", revision, n)
	}
	exec(t, db, "UPDATE city SET occupation_report_id=1 WHERE id=?", f.branch.City)
	page, err = f.s.DefenseOverview(ctx, MarchTarget(f.owner))
	if err != nil || len(page.Items) != 1 || page.Items[0].City != f.owner.City {
		t.Fatal("old occupation waves", page, err)
	}
}

func TestMySQLG18Aid(t *testing.T) {
	for _, scenario := range []string{"same-second", "race", "late", "ends-at-arrival", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			f, homes := seasonFixture(t)
			a, b, c := homes[0], homes[1], homes[2]
			db, ctx := f.s.DB, t.Context()
			al := createAlliance(t, f, a, b, "G18aid")
			if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(al, a)); err != nil {
				t.Fatal(err)
			}
			f.clock.Add(24 * 3600)
			g16Found(t, f, a)
			fort := g16Found(t, f, b)
			f.clock.Add(7200)
			g17Place(t, f, a, 60, 58)
			g17Place(t, f, b, 63, 60)
			g17Place(t, f, c, 57, 60)
			g17Place(t, f, fort, 60, 60)
			exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
			exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", c.City)
			g16Roster(t, f, a, 4, 0)
			g16Roster(t, f, fort, 2, 0)
			g16Roster(t, f, c, 7, 2)
			if scenario == "ends-at-arrival" {
				g17Place(t, f, c, 46, 60)
			}
			sel := marchSelectionFor(t, f, fort.City, 0)
			sel.Code, sel.Mode = "", modeSiege
			sel.Troops = []MarchTroopSelection{{"obs_shield", 6}, {"obs_light_cav", 2}}
			attack, wake := g16Attack(t, f, c, sel, "g18-siege")
			homeHit, _ := hcSend(t, f, MarchTarget(c), b.City, 1, "g18-hit-home")
			page, err := f.s.DefenseOverview(ctx, MarchTarget(b))
			if err != nil || len(page.Items) != 2 {
				t.Fatal(page, err)
			}
			for _, city := range page.Items {
				cmd := DefenseRequestCommand{Request: "g18-help-home", Action: "publish", Target: city.City, Token: city.First.Token}
				if city.City == fort.City {
					cmd.Request = "g18-help-fort"
				}
				if _, err = f.s.ChangeDefenseRequest(ctx, b, cmd); err != nil {
					t.Fatal(err)
				}
			}
			page, err = f.s.DefenseOverview(ctx, MarchTarget(a))
			if err != nil || len(page.Requests) != 2 {
				t.Fatal(page, err)
			}
			makeCommand := func(r defenseRequest) ReinforcementCommand {
				return ReinforcementCommand{Request: "g18-send-" + strconv.FormatInt(r.Version, 10), Action: "send", Alliance: al.Alliance, Peer: r.City,
					Code: "obs_shield", Quantity: 4, Defense: r.Version}
			}
			fortRequest, homeRequest := page.Requests[0], page.Requests[1]
			cmd := makeCommand(fortRequest)
			net := scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", a.City)
			secondsUntilSend := attack.Preview.Arrival.Unix() - 1200
			if scenario != "ends-at-arrival" {
				f.clock.Store(secondsUntilSend)
			}
			q, err := f.s.PreviewReinforcement(ctx, a, cmd)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "ends-at-arrival" {
				if q.Coverage != "left" || q.Version != "" || !q.Leave.Equal(attack.Preview.Arrival) {
					t.Fatal(q)
				}
				cmd.Quote = "stale-quote"
				_, err = f.s.ChangeReinforcement(ctx, a, cmd)
			} else {
				if q.Coverage != "covered" || !q.Arrival.Equal(attack.Preview.Arrival) || q.Version == "" {
					t.Fatal(q)
				}
				cmd.Quote = q.Version
				switch scenario {
				case "late":
					f.clock.Add(1)
					_, err = f.s.ChangeReinforcement(ctx, a, cmd)
				case "cancelled":
					cancel := DefenseRequestCommand{Request: "g18-cancel-aid", Action: "cancel", Target: fort.City, Version: fortRequest.Version}
					if _, err = f.s.ChangeDefenseRequest(ctx, b, cancel); err != nil {
						t.Fatal(err)
					}
					_, err = f.s.ChangeReinforcement(ctx, a, cmd)
				}
			}
			if scenario == "same-second" {
				team, err := f.s.ChangeReinforcement(ctx, a, cmd)
				if err != nil {
					t.Fatal(err)
				}
				verifyG18FortAid(t, f, a, b, fort, cmd, team, attack, wake, net)
				return
			}
			if scenario != "race" {
				want := ErrDefenseWindow
				if scenario == "cancelled" {
					want = ErrQuoteChanged
				}
				if !errors.Is(err, want) || scalar(t, db, "SELECT COUNT(*) FROM city_reinforcement") != 0 ||
					scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", a.City) != 4 {
					t.Fatal(scenario, err)
				}
				return
			}
			// Confirm two offers against the one slot. Use a separate quote for each city.
			capital := makeCommand(homeRequest)
			hq, err := f.s.PreviewReinforcement(ctx, a, capital)
			if err != nil || hq.Coverage != "covered" || !hq.DefenseDue.Equal(homeHit.Preview.Arrival) {
				t.Fatal(hq, err)
			}
			capital.Quote = hq.Version
			var teams [2]ReinforcementTeam
			var results [2]error
			var wg sync.WaitGroup
			for i, order := range []ReinforcementCommand{cmd, capital} {
				wg.Go(func() { teams[i], results[i] = f.s.ChangeReinforcement(ctx, a, order) })
			}
			wg.Wait()
			if (results[0] == nil) == (results[1] == nil) || scalar(t, db, "SELECT COUNT(*) FROM city_reinforcement") != 1 {
				t.Fatal(teams, results)
			}
			for _, err := range results {
				if err != nil && !errors.Is(err, ErrConflict) {
					t.Fatal(err)
				}
			}
		})
	}
}

func verifyG18FortAid(t *testing.T, f *fixture, a, b, fort TrainingTarget, cmd ReinforcementCommand, team ReinforcementTeam, attack MarchReceipt, wake Wake, net int64) {
	t.Helper()
	ctx, db := t.Context(), f.s.DB
	cancel := DefenseRequestCommand{Request: "g18-cancel-after-send", Action: "cancel", Target: fort.City, Version: cmd.Defense}
	if _, err := f.s.ChangeDefenseRequest(ctx, b, cancel); err != nil {
		t.Fatal(err)
	}
	if replay, err := f.s.ChangeReinforcement(ctx, a, cmd); err != nil || replay.ID != team.ID ||
		scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE subject_type=3 AND subject_id=? AND event_type=6", team.ID) != 1 {
		t.Fatal(replay, err)
	}
	f.clock.Store(attack.Preview.Arrival.Unix())
	if err := f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, db, "SELECT quantity FROM city_reinforcement WHERE id=?", team.ID); got != 1 ||
		scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", a.City) != net ||
		scalar(t, db, "SELECT reinforcement_id FROM battle_report WHERE march_id=?", attack.MarchID) != team.ID {
		t.Fatal(got)
	}
	if n := scalar(t, db, "SELECT CAST(casualties->>'$.Defense' AS UNSIGNED) FROM battle_report WHERE march_id=?", attack.MarchID); n != 273 {
		t.Fatal(n)
	}
	f.clock.Store(team.Return.Unix())
	if err := f.s.HandleWake(ctx, hcEvent(t, f, team.ID, 6)); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", a.City); n != net+3*models.Unit {
		t.Fatal(n)
	}
}

type g18Version31FS struct{ fs.FS }

func (f g18Version31FS) Open(name string) (fs.File, error) {
	if name == "000032_mist_defense_request.up.sql" {
		return nil, fs.ErrNotExist
	}
	return f.FS.Open(name)
}

func TestMySQLG18Upgrade(t *testing.T) {
	source := os.DirFS("../migrations")
	ctx := t.Context()
	f := mistFixtureWithMigrations(t, func(db *sql.DB) error {
		err := settings.MigrateFS(ctx, db, g18Version31FS{source})
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
	db := f.s.DB
	owner := governanceTarget(f)
	before := scalar(t, db, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", owner.City)
	if n := scalar(t, db, "SELECT MAX(version) FROM schema_migration"); n != 31 {
		t.Fatal(n)
	}
	for range 2 {
		if err := settings.MigrateFS(ctx, db, source); err != nil {
			t.Fatal(err)
		}
	}
	if n := scalar(t, db, "SELECT MAX(version) FROM schema_migration"); n != 32 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", owner.City); n != before {
		t.Fatal(n, before)
	}
	if view, err := f.s.DefenseOverview(ctx, MarchTarget(owner)); err != nil || len(view.Requests) != 0 {
		t.Fatal(view, err)
	}
}

func TestMySQLG18Request(t *testing.T) {
	f := g17Fixture(t)
	db, ctx := f.s.DB, t.Context()
	ally := f.second
	f.clock.Add(7200)
	alliance := createAlliance(t, f.fixture, f.owner, ally, "g18-help")
	if _, err := f.s.ChangeAlliance(ctx, ally, acceptAllianceCmd(alliance, f.owner)); err != nil {
		t.Fatal(err)
	}
	g17Place(t, f.fixture, f.first, 36, 30)
	siege, err := f.s.March(ctx, MarchTarget(f.first), siegeCommand(t, f, f.first, 4, "g18-request-siege"))
	if err != nil {
		t.Fatal(err)
	}
	hcSend(t, f.fixture, MarchTarget(f.first), f.owner.City, 1, "g18-request-home")
	read := func(viewer TrainingTarget) defenseOverview {
		t.Helper()
		page, err := f.s.DefenseOverview(ctx, MarchTarget(viewer))
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	page := read(f.owner)
	if len(page.Items) != 2 || page.Items[0].First.Token != "" || page.Items[1].First.Token == "" {
		t.Fatal("ordinary branch must not expose a token", page)
	}
	home := DefenseRequestCommand{Request: "g18-help-home", Action: "publish", Target: f.owner.City, Token: page.Items[1].First.Token}
	mismatch := home
	mismatch.Target = f.branch.City
	if _, err = f.s.ChangeDefenseRequest(ctx, f.owner, mismatch); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	exec(t, db, `INSERT INTO mist_strategic_city(world_id,slot,city_id,vp_per_hour,settled_at) VALUES(?,2,?,12,?)`, f.world, f.branch.City, f.founded)
	page = read(f.owner)
	fort := DefenseRequestCommand{Request: "g18-help-fort", Action: "publish", Target: f.branch.City, Token: page.Items[0].First.Token}
	for _, cmd := range []DefenseRequestCommand{home, fort, fort} {
		if out, err := f.s.ChangeDefenseRequest(ctx, f.owner, cmd); err != nil || !out.OK {
			t.Fatal(out, err)
		}
	}
	seen := read(ally).Requests
	if len(seen) != 2 || seen[0].Own || seen[0].City != f.branch.City || !seen[0].Siege || len(read(f.first).Requests) != 0 {
		t.Fatal(seen)
	}
	cancel := DefenseRequestCommand{Request: "g18-cancel", Action: "cancel", Target: f.branch.City, Version: seen[0].Version}
	if _, err = f.s.ChangeDefenseRequest(ctx, f.owner, cancel); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeDefenseRequest(ctx, f.owner, fort); err != nil || len(read(ally).Requests) != 1 {
		t.Fatal("replay reopened request", err)
	}
	fort.Request = "g18-help-fort-again"
	if _, err = f.s.ChangeDefenseRequest(ctx, f.owner, fort); err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE city SET occupation_report_id=1 WHERE id=?", f.branch.City)
	if len(read(ally).Requests) != 1 {
		t.Fatal("old occupation request")
	}
	if _, err = f.s.ChangeAlliance(ctx, ally, AllianceCommand{Request: "g18-leave", Action: "leave", Peer: f.owner.City, Alliance: alliance.Alliance}); err != nil {
		t.Fatal(err)
	}
	if len(read(ally).Requests) != 0 || scalar(t, db, "SELECT COUNT(*) FROM mist_defense_request WHERE closed_at IS NULL") != 0 {
		t.Fatal("request after leave")
	}
	f.clock.Store(siege.Preview.Arrival.Unix())
	seen = read(f.owner).Requests
	if len(seen) != 0 {
		t.Fatal(seen)
	}
}
