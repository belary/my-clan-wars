package services

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/settings"
)

type g16Version29FS struct{ fs.FS }

func (src g16Version29FS) Open(name string) (fs.File, error) {
	if name == "000030_mist_operations.up.sql" {
		return nil, fs.ErrNotExist
	}
	return src.FS.Open(name)
}

func TestMySQLG16Upgrade(t *testing.T) {
	ctx := t.Context()
	source := os.DirFS("../migrations")
	base := mistFixtureWithMigrations(t, func(db *sql.DB) error {
		err := settings.MigrateFS(ctx, db, g16Version29FS{source})
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
	f := prepareAidCities(t, base, governanceTarget(base))
	db := f.s.DB
	if n := scalar(t, db, "SELECT MAX(version) FROM schema_migration"); n != 29 {
		t.Fatal(n)
	}
	f.clock.Add(24 * 3600)
	r := f.send(t, 2)
	attack, wake := hcSend(t, base, MarchTarget(f.c), f.b.City, 5, "g16-legacy-march")
	if err := settings.MigrateFS(ctx, db, source); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT MAX(version) FROM schema_migration"); n != 30 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT target_occupation_report_id IS NULL FROM city_reinforcement WHERE id=?", r.ID); n != 1 {
		t.Fatal(n)
	}
	f.advance(t, attack.Preview.Arrival, wake)
	f.clock.Store(max(attack.Preview.ExpectedReturn.Unix(), r.Return.Unix()))
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT settled_at IS NOT NULL FROM city_reinforcement WHERE id=?", r.ID); n != 1 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT status FROM army_march WHERE id=?", attack.MarchID); n != 2 {
		t.Fatal(n)
	}
}

func TestMySQLG16Operation(t *testing.T) {
	f, from, _ := g15CampFixture(t)
	a := TrainingTarget(from)
	b := addMarchCity(t, f, "g16-partner")
	c := addMarchCity(t, f, "g16-defender")
	ctx := t.Context()
	team := createAlliance(t, f, a, b, "g16")
	if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(team, a)); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(24 * 3600)
	now := time.Unix(f.clock.Load(), 0).UTC()
	sel := marchSelectionFor(t, f, c.City, 0)
	sel.Code = ""
	sel.Troops = []MarchTroopSelection{{"obs_shield", 6}, {"obs_light_cav", 2}}
	target, err := f.s.OperationTarget(ctx, a, sel.X, sel.Y)
	if err != nil || target.City != c.City {
		t.Fatal(target, err)
	}
	view, err := f.s.Operations(ctx, a)
	if err != nil || view.Alliance != team.Alliance || view.Partner == 0 {
		t.Fatal(view, err)
	}
	cmd := OperationCommand{Request: "g16-operation", Action: "create", Alliance: team.Alliance, Partner: view.Partner,
		Target: target.City, Version: target.Version, OwnMode: "attack", PartnerMode: "attack", OwnArrival: now.Add(3 * time.Hour), PartnerArrival: now.Add(4 * time.Hour)}
	plan, err := f.s.ChangeOperation(ctx, a, cmd)
	if err != nil || plan.ID == 0 {
		t.Fatal(plan, err)
	}
	replay, err := f.s.ChangeOperation(ctx, a, cmd)
	if err != nil || !reflect.DeepEqual(plan, replay) {
		t.Fatal(replay, err)
	}
	other, err := f.s.Operations(ctx, b)
	if err != nil || len(other.Plans) != 1 || len(other.Plans[0].Waves) != 2 {
		t.Fatal(other, err)
	}
	outside, err := f.s.Operations(ctx, c)
	if err != nil || len(outside.Plans) != 0 {
		t.Fatal(outside, err)
	}
	if _, err = f.s.OperationTarget(ctx, c, sel.X, sel.Y); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}

	cmd.Request, cmd.OwnArrival = "g16-missed", now.Add(time.Second)
	missed, err := f.s.ChangeOperation(ctx, a, cmd)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Add(1)
	sel.Plan = missed.ID
	if _, err = f.s.MarchPreview(ctx, from, sel); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	sel.Plan = plan.ID
	events := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event")
	q, err := f.s.MarchPreview(ctx, from, sel)
	if err != nil || q.PlannedArrival == nil || q.Quantity != 8 {
		t.Fatal(q, err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event"); n != events {
		t.Fatal(n, events)
	}
	send := MarchCommand{MarchSelection: sel, Target: c.City, Request: "g16-team", Version: q.Version}
	exec(t, f.s.DB, `CREATE TRIGGER g16_bind_error BEFORE UPDATE ON mist_operation_wave
 FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture bind failure'`)
	if _, err = g15Submit(t, f, from, send); err == nil {
		t.Fatal("expected rollback")
	}
	exec(t, f.s.DB, "DROP TRIGGER g16_bind_error")
	if n := scalar(t, f.s.DB, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", a.City); n != 10 {
		t.Fatal(n)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event"); n != events {
		t.Fatal(n, events)
	}
	receipt, err := g15Submit(t, f, from, send)
	if err != nil || receipt.MarchID == 0 {
		t.Fatal(receipt, err)
	}
	cancel := OperationCommand{Request: "g16-cancel", Action: "cancel", Plan: plan.ID, Alliance: team.Alliance}
	if _, err = f.s.ChangeOperation(ctx, b, cancel); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeOperation(ctx, a, cancel); err != nil {
		t.Fatal(err)
	}
	same, err := g15Submit(t, f, from, send)
	if err != nil || !reflect.DeepEqual(receipt, same) {
		t.Fatal(same, err)
	}
	send.Quantity++
	if _, err = f.s.March(ctx, from, send); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	send.Quantity = 0
	send.Troops[0].Quantity--
	if _, err = f.s.March(ctx, from, send); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM mist_operation_wave WHERE plan_id=? AND march_id IS NOT NULL", plan.ID); n != 1 {
		t.Fatal(n)
	}
	if _, err = f.s.ChangeAlliance(ctx, b, AllianceCommand{Request: "g16-leave", Action: "leave", Alliance: team.Alliance, Peer: a.City}); err != nil {
		t.Fatal(err)
	}
	view, err = f.s.Operations(ctx, a)
	if err != nil || len(view.Plans) != 0 {
		t.Fatal(view, err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM mist_operation_plan WHERE membership_ended_at IS NOT NULL"); n != 2 {
		t.Fatal(n)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event WHERE event_type=3 AND subject_id=? AND status=0", receipt.MarchID); n != 1 {
		t.Fatal(n)
	}
}
