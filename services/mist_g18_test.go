package services

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"testing"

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
