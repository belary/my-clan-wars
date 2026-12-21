package services

import (
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCatalogConcurrency(t *testing.T) {
	var cache catalogCache
	key := catalogKey{1, 2, time.Now()}
	failure := errors.New("cold failure")
	if _, err := cache.get(t.Context(), key, func() (*readCatalog, error) { return nil, failure }); err != failure {
		t.Fatal(err)
	}
	var runs atomic.Int32
	first := make(chan struct{})
	release := make(chan struct{})
	var group sync.WaitGroup
	result := &readCatalog{}
	load := func() (*readCatalog, error) {
		if runs.Add(1) == 1 {
			close(first)
		}
		<-release
		return result, nil
	}
	for range 16 {
		group.Go(func() {
			v, err := cache.get(t.Context(), key, load)
			if err != nil || v != result {
				t.Error("different catalog")
			}
		})
	}
	<-first
	close(release)
	group.Wait()
	if runs.Load() != 1 {
		t.Fatal(runs.Load())
	}
	for _, other := range []catalogKey{{1, 3, key.published}, {2, 2, key.published}, {1, 2, key.published.Add(time.Second)}, {}, {}} {
		if _, err := cache.get(t.Context(), other, load); err != nil {
			t.Fatal(err)
		}
	}
	if runs.Load() != 6 {
		t.Fatal("cross-revision, cross-faction or unpublished reuse")
	}
}

func TestMySQLReadCatalog(t *testing.T) {
	f := mistFixture(t)
	ctx := t.Context()
	guide := func(s *GameService) MistGuide {
		v, err := s.MistGuide(ctx, f.world, f.player, f.joined.CityID)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	other := &GameService{DB: f.s.DB, Now: f.s.Now}
	first := guide(other)
	first.Catalog["crop"].Levels[0].Seconds[0] = 0
	first.Catalog["market"].Requirements["main"] = 99
	if !reflect.DeepEqual(guide(other), guide(f.s)) {
		t.Fatal("a caller changed the shared catalog")
	}
	exec(t, f.s.DB, "UPDATE city SET name='new name' WHERE id=?", f.joined.CityID)
	if guide(other).Home.Village != "new name" {
		t.Fatal("cached village")
	}
	f.s.DB.SetMaxOpenConns(6)
	s := &GameService{DB: f.s.DB, Now: f.s.Now}
	expected := f.city(t)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			city, err := s.City(ctx, f.world, f.player, f.joined.CityID)
			if err != nil || !reflect.DeepEqual(city, expected) {
				t.Error("cold and warm city differ", err)
			}
		})
	}
	wg.Wait()
}
