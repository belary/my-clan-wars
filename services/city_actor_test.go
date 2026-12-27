package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
)

func TestCityActorTurns(t *testing.T) {
	s := GameService{CityActors: true}
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()
	enter := func(city, peer int64) *actorTurn {
		t.Helper()
		turn, err := s.enterCities(ctx, 1, city, peer)
		if err != nil {
			t.Fatal(err)
		}
		return turn
	}
	first := enter(1, 2)
	other := enter(3, 4)
	other.finish(true)
	wait, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if _, err := s.enterCities(wait, 1, 2, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("reverse pair admitted", err)
	}
	first.finish(true)
	second := enter(2, 1)
	second.finish(false)
	for i := int64(5); i < maxCityActors+10; i++ {
		enter(i, 0).finish(false)
	}
	if len(s.actors.cities) != maxCityActors || s.actors.idle.Len() != maxCityActors {
		t.Fatal("idle leak")
	}
}

func TestMySQLCityActor(t *testing.T) {
	f, from, to, _, r, wake := marchBattleFixture(t)
	f.s.CityActors = true
	f.clock.Store(r.Preview.Arrival.Unix())
	if err := f.s.HandleWake(t.Context(), wake); err != nil {
		t.Fatal(err)
	}
	pair, err := f.s.enterCities(t.Context(), f.world, to.City, from.City)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{from.City, to.City} {
		if *pair.memory(id) == (citystate.Memory{}) {
			t.Fatal("missing committed state", id)
		}
	}
	pair.finish(false)
	next, err := f.s.enterCities(t.Context(), f.world, from.City, to.City)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{from.City, to.City} {
		if *next.memory(id) != (citystate.Memory{}) {
			t.Fatal("failed pair retained", id)
		}
	}
	next.finish(false)
	if err = f.s.HandleWake(t.Context(), wake); err != nil {
		t.Fatal(err)
	}
}

func TestCityActorDrainAndLease(t *testing.T) {
	s := GameService{CityActors: true}
	ctx := t.Context()
	active, err := s.enterCities(ctx, 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer active.finish(false)
	parent, stop := context.WithCancel(ctx)
	drain, cleanup := DrainContext(parent, time.Second)
	defer cleanup()
	stop()
	if _, err = s.enterCities(WorkContext(drain), 1, 1, 2); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	lost := errors.New("lost lease")
	visit := &scanVisit{admit: func() error { return lost }}
	if _, err = s.enterCities(context.WithValue(ctx, scanVisitKey{}, visit), 1, 2, 3); err != lost {
		t.Fatal(err)
	}
}
