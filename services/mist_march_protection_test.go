package services

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestMySQLMarchProtection(t *testing.T) {
	f, first := trainingFixture(t)
	ctx, s := t.Context(), f.s
	exec(t, s.DB, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	a := MarchTarget(first)
	c := MarchTarget(addMarchCity(t, f, "neighbor"))
	founded := s.now()
	f.clock.Add(3600)
	// Five tiles keep the 50-minute return inside the two-hour cooldown.
	b := addMarchAttacker(t, f, a.City, 4)
	seedMarchAttacker(t, f, a.City, 1)
	seedMarchAttacker(t, f, c.City, 4)
	toA := marchSelectionFor(t, f, a.City, 3)
	toB := marchSelectionFor(t, f, b.City, 1)
	cmd := MarchCommand{MarchSelection: toA, Target: a.City, Request: "first-pvp", Version: "not-a-quote"}
	f.clock.Store(founded.Add(24*time.Hour - time.Second).Unix())
	if _, err := s.MarchPreview(ctx, b, toA); !errors.Is(err, ErrMarchProtected) {
		t.Fatal("preview before 24h", err)
	}
	if _, err := s.March(ctx, b, cmd); !errors.Is(err, ErrMarchProtected) {
		t.Fatal("direct order before 24h", err)
	}
	f.clock.Add(1)
	quote, err := s.MarchPreview(ctx, b, toA)
	hcPrivateOK(t, err)
	if !quote.BreaksProtection {
		t.Fatal("no warning for a protected attacker")
	}
	if _, err = s.March(ctx, b, cmd); !errors.Is(err, ErrQuoteChanged) {
		t.Fatal(err)
	}
	if _, err = s.MarchPreview(ctx, a, toB); !errors.Is(err, ErrMarchProtected) {
		t.Fatal("preview or rejection lifted protection", err)
	}
	cmd.Version = quote.Version
	r, err := s.March(ctx, b, cmd)
	hcPrivateOK(t, err)
	// The first accepted attack exposes B immediately, before its arrival at A.
	counter, err := s.MarchPreview(ctx, a, toB)
	hcPrivateOK(t, err)
	if counter.BreaksProtection {
		t.Fatal("24h protection did not expire")
	}
	f.clock.Store(r.Preview.ExpectedReturn.Unix())
	hcPrivateOK(t, s.Tick(ctx))
	replay, err := s.March(ctx, b, cmd)
	if err != nil || !reflect.DeepEqual(replay, r) {
		t.Fatal("original receipt changed", replay, err)
	}
	// A new request is blocked even though the march slot is free.
	cmd.Quantity = 1
	cmd.Request = "repeat"
	if _, err = s.March(ctx, b, cmd); !errors.Is(err, ErrMarchCooldown) {
		t.Fatal("direct repeat after return", err)
	}
	if _, err = s.MarchPreview(ctx, b, marchSelectionFor(t, f, c.City, 1)); err != nil {
		t.Fatal("unrelated city blocked", err)
	}
	if _, err = s.MarchPreview(ctx, c, toA); err != nil {
		t.Fatal("unrelated attacker blocked", err)
	}
	f.clock.Store(r.Preview.Arrival.Add(2*time.Hour - time.Second).Unix())
	if _, err = s.MarchPreview(ctx, b, cmd.MarchSelection); !errors.Is(err, ErrMarchCooldown) {
		t.Fatal("early repeat", err)
	}
	f.clock.Add(1)
	q, err := s.MarchPreview(ctx, b, cmd.MarchSelection)
	hcPrivateOK(t, err)
	cmd.Version = q.Version
	_, err = s.March(ctx, b, cmd)
	hcPrivateOK(t, err)
	if scalar(t, s.DB, "SELECT COUNT(*) FROM army_march") != 2 {
		t.Fatal("unexpected departures")
	}
}
