package services

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"my-clan-wars/settings"
)

func createAlliance(t *testing.T, f *fixture, a, b TrainingTarget, tag string) AllianceReceipt {
	t.Helper()
	out, err := f.s.ChangeAlliance(t.Context(), a, AllianceCommand{Request: "create-" + tag, Action: "create", Peer: b.City, Name: "联盟 " + tag, Tag: tag})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func acceptAllianceCmd(a AllianceReceipt, leader TrainingTarget) AllianceCommand {
	return AllianceCommand{Request: fmt.Sprintf("accept-%d", a.Alliance), Action: "accept", Peer: leader.City, Alliance: a.Alliance}
}

func TestMySQLG10Alliance(t *testing.T) {
	f, a := trainingFixture(t)
	b := addMarchCity(t, f, "g10-b")
	c := addMarchCity(t, f, "g10-c")
	db := f.s.DB
	startMarchTroops(t, f, a, 1)
	f.clock.Add(86400)
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	beforeTroops := scalar(t, db, "SELECT SUM(quantity) FROM city_troop")
	beforeEvents := scalar(t, db, "SELECT COUNT(*) FROM world_event")
	beforeCities := scalar(t, db, "SELECT COUNT(*) FROM city")
	before := f.city(t)
	restoreMistV23(t, f)
	for range 2 {
		if err := settings.MigrateMist(t.Context(), db, "../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(before, f.city(t)) || scalar(t, db, "SELECT SUM(quantity) FROM city_troop") != beforeTroops || scalar(t, db, "SELECT COUNT(*) FROM world_event") != beforeEvents || scalar(t, db, "SELECT COUNT(*) FROM city") != beforeCities {
		t.Fatal("migration changed preexisting rows")
	}
	al := createAlliance(t, f, a, b, "G10")
	cmd := acceptAllianceCmd(al, a)
	otherFaction := scalar(t, db, "SELECT id FROM cfg_faction WHERE ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?) AND id<>? LIMIT 1", f.world, f.faction)
	player, err := f.s.CreateDevPlayer(t.Context(), "g10-other-faction")
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.s.JoinMist(t.Context(), f.world, player, otherFaction, "g10-other-faction")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeAlliance(t.Context(), a, AllianceCommand{Request: "wrong-faction", Action: "invite", Alliance: al.Alliance, Peer: other.CityID}); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := f.s.ChangeAlliance(t.Context(), c, cmd); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	invalid := cmd
	invalid.Peer = scalar(t, db, "SELECT id FROM city WHERE world_id<>? LIMIT 1", f.world)
	if _, err := f.s.ChangeAlliance(t.Context(), b, invalid); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}

	change := func(target TrainingTarget, request, action string, peer int64) {
		t.Helper()
		if _, err := f.s.ChangeAlliance(t.Context(), target, AllianceCommand{Request: request, Action: action, Alliance: al.Alliance, Peer: peer}); err != nil {
			t.Fatal(action, err)
		}
	}
	change(a, "replace", "invite", c.City)
	if _, err := f.s.ChangeAlliance(t.Context(), b, cmd); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	change(a, "again", "invite", b.City)
	view, err := f.s.Alliance(t.Context(), b)
	if err != nil || len(view.Invitations) != 1 || view.Invitations[0].Partner.City != a.City {
		t.Fatal(view, err)
	}
	if _, err = f.s.ChangeAlliance(t.Context(), b, cmd); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeAlliance(t.Context(), b, cmd); err != nil {
		t.Fatal("replay", err)
	}
	for _, mode := range []string{modeAttack, modeRaid} {
		sel := marchSelectionFor(t, f, b.City, 1)
		sel.Mode = mode
		if _, err = f.s.MarchPreview(t.Context(), MarchTarget(a), sel); !errors.Is(err, ErrForbidden) {
			t.Fatal(mode, err)
		}
		if _, err = f.s.March(t.Context(), MarchTarget(a), MarchCommand{MarchSelection: sel, Target: b.City, Request: "direct-" + mode, Version: "fake"}); !errors.Is(err, ErrForbidden) {
			t.Fatal(mode, err)
		}
	}
	sel := marchSelectionFor(t, f, b.City, 1)
	sel.Scout = true
	if _, err = f.s.MarchPreview(t.Context(), MarchTarget(a), sel); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	change(b, "leave", "leave", a.City)
	change(a, "reinvite", "invite", b.City)
	cmd.Request = "new-accept"
	if _, err = f.s.ChangeAlliance(t.Context(), b, cmd); err != nil {
		t.Fatal(err)
	}
	change(a, "remove", "remove", b.City)
	change(a, "disband", "disband", 0)
	if scalar(t, db, "SELECT COUNT(*) FROM alliance_member") != 0 {
		t.Fatal("orphan member")
	}
}

func TestMySQLG10AllianceConcurrency(t *testing.T) {
	f, a := trainingFixture(t)
	b := addMarchCity(t, f, "g10-race-b")
	c := addMarchCity(t, f, "g10-race-c")
	startMarchTroops(t, f, a, 1)
	f.clock.Add(86400)
	exec(t, f.s.DB, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	first := createAlliance(t, f, a, b, "A")
	second := createAlliance(t, f, c, b, "C")
	ctx := t.Context()
	var errs [2]error
	var wg sync.WaitGroup
	sel := marchSelectionFor(t, f, b.City, 1)
	p, err := f.s.MarchPreview(ctx, MarchTarget(a), sel)
	if err != nil {
		t.Fatal(err)
	}
	wg.Go(func() { _, errs[0] = f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(first, a)) })
	wg.Go(func() {
		_, errs[1] = f.s.March(ctx, MarchTarget(a), MarchCommand{MarchSelection: sel, Target: b.City, Request: "race-march", Version: p.Version})
	})
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatal(errs)
	}
	if errs[0] == nil {
		if _, err = f.s.ChangeAlliance(ctx, b, AllianceCommand{Request: "leave", Action: "leave", Alliance: first.Alliance, Peer: a.City}); err != nil {
			t.Fatal(err)
		}
		if _, err = f.s.ChangeAlliance(ctx, a, AllianceCommand{Request: "invite", Action: "invite", Alliance: first.Alliance, Peer: b.City}); err != nil {
			t.Fatal(err)
		}
	} else {
		f.clock.Store(p.Arrival.Unix())
		if err = f.s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	cmd := acceptAllianceCmd(first, a)
	cmd.Request = "race-accept"
	wg.Go(func() { _, errs[0] = f.s.ChangeAlliance(ctx, b, cmd) })
	wg.Go(func() { _, errs[1] = f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(second, c)) })
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatal(errs)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM alliance_member WHERE role=3") != 1 {
		t.Fatal("multiple memberships")
	}
}

func restoreMistV23(t *testing.T, f *fixture) {
	t.Helper()
	restoreMistV24(t, f)
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM schema_migration WHERE version=24") == 0 {
		return
	}
	for _, q := range []string{
		"ALTER TABLE battle_report DROP INDEX idx_report_reinforcement, DROP COLUMN reinforcement_id",
		"DROP TABLE city_reinforcement",
		"ALTER TABLE alliance DROP INDEX idx_alliance_invitation, DROP COLUMN invited_member_id",
		`ALTER TABLE world_event DROP CHECK ck_event_type, DROP CHECK ck_event_priority, DROP CHECK ck_event_peer,
 ADD CONSTRAINT ck_event_type CHECK ((subject_type=1 AND event_type IN (1,2)) OR (subject_type=2 AND event_type IN (3,4,5))),
 ADD CONSTRAINT ck_event_priority CHECK ((event_type=1 AND priority=10) OR (event_type=2 AND priority=20) OR (event_type=4 AND priority=30) OR (event_type IN (3,5) AND priority=40)),
 ADD CONSTRAINT ck_event_peer CHECK ((event_type=3 AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id)
 OR (event_type=5 AND city_id>0 AND peer_city_id=0) OR (event_type NOT IN (3,5) AND peer_city_id=0))`,
		"DELETE FROM schema_migration WHERE version=24",
	} {
		exec(t, f.s.DB, q)
	}
}
