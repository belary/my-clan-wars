package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"my-clan-wars/internal/citycache"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
)

var ErrCacheGuard = citycache.ErrGuard

func (s *GameService) invalidateCity(ctx context.Context, g citycache.Guard, world, city int64) error {
	if g.Mode == "DB_ONLY" {
		return nil
	}
	if s.CityCache == nil || s.CityCache.Binding().World != world || !g.Matches(s.CityCache.Binding()) {
		return ErrCacheGuard
	}
	return s.CityCache.Invalidate(ctx, city)
}

func (s *GameService) commitCity(ctx context.Context, tx *sql.Tx, start time.Time, w world, worldID, city int64) error {
	return s.commitCities(ctx, tx, start, w, worldID, city)
}

// Invalidate every changed city before the one SQL commit. Never publish
// a partially committed pair when one cache operation fails.
func (s *GameService) commitCities(ctx context.Context, tx *sql.Tx, start time.Time, w world, worldID int64, cities ...int64) error {
	return s.commitCitiesTimed(ctx, tx, start, w, worldID, nil, cities...)
}

func (s *GameService) commitCitiesTimed(ctx context.Context, tx *sql.Tx, start time.Time, w world, worldID int64, timer *marchTimer, cities ...int64) error {
	timer.step("invalidate")
	seen := map[int64]bool{}
	for _, city := range cities {
		if city == 0 || seen[city] {
			continue
		}
		seen[city] = true
		if w.Guard.Mode == "GUARDED" {
			s.count("city_before_invalidate")
		}
		if err := s.invalidateCity(ctx, w.Guard, worldID, city); err != nil {
			tx.Rollback()
			return err
		}
		if w.Guard.Mode == "GUARDED" {
			s.count("city_invalidated")
		}
	}
	return s.commitAtTimed(ctx, tx, start, timer)
}

type rebuildKey struct{}

// Only a miss observed by the bounded HTTP path is eligible for rebuilding.
func OnCityMiss(ctx context.Context) context.Context {
	return context.WithValue(ctx, rebuildKey{}, true)
}

// Carry is not part of the public Economy JSON. It must survive projection.
type snapshot struct {
	Format int   `json:"format"`
	City   int64 `json:"city,string"`
	Base   citystate.State
	Carry  [4]int64
	Global sql.NullTime
}

func (s *GameService) CachedCity(ctx context.Context, player, city int64, at time.Time) (models.City, bool, bool) {
	body, rev, err := s.CityCache.Read(ctx, city, player)
	if err != nil {
		return models.City{}, false, false
	}
	if len(body) == 0 {
		return models.City{}, false, true
	}
	var v snapshot
	b := s.CityCache.Binding()
	if json.Unmarshal(body, &v) != nil || v.Format != 3 || v.City != city || v.Base.Player != player || v.Base.World != b.World ||
		v.Base.Revision != rev || citycache.Revision(v.Base.Rule, v.Base.Published) != b.Rule || v.Base.Validate() != nil {
		return models.City{}, false, false
	}
	v.Base.Economy.Carry = v.Carry
	out, e := projectState(city, v.Base, v.Global, at)
	return out, e == nil, false
}

func (s *GameService) rebuildCity(ctx context.Context, world, player, city int64) (models.City, bool) {
	c := s.CityCache
	ticket, err := c.Claim(ctx, city)
	if err != nil || ticket == "" {
		return models.City{}, false
	}
	s.count("city_claimed")
	v, ref, err := s.lockSnapshot(ctx, world, player, city)
	if err != nil {
		c.Release(ctx, city, ticket)
		return models.City{}, false
	}
	// All locks and the database connection have already been released.
	out, err := projectState(city, v.Base, v.Global, ref)
	if err != nil {
		c.Release(ctx, city, ticket)
		return models.City{}, false
	}
	body, err := json.Marshal(v)
	if err == nil {
		s.count("city_before_publish")
		err = c.Publish(ctx, city, player, v.Base.Revision, ticket, body)
	}
	if err != nil {
		s.count("city_publish_rejected")
	} else {
		s.count("city_rebuilt")
	}
	return out, true
}

func (s *GameService) lockSnapshot(ctx context.Context, world, player, city int64) (snapshot, time.Time, error) {
	var v snapshot
	var ref time.Time
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return v, ref, err
	}
	defer tx.Rollback()
	var g citycache.Guard
	err = tx.QueryRowContext(sqlstats.Stage(ctx, "cache_world"), "SELECT "+citycache.Columns+" FROM game_world w WHERE w.id=? FOR SHARE NOWAIT", world).Scan(g.Dest()...)
	b := s.CityCache.Binding()
	if err != nil || !g.Matches(b) || b.World != world {
		return v, ref, ErrCacheGuard
	}
	var row citystate.Record
	start := s.Now()
	// Membership, global events and rules are frozen for this generation.
	// Never publish from an ordinary MVCC snapshot while a writer holds c,s.
	err = tx.QueryRowContext(sqlstats.Stage(ctx, "cache_city"), stateReadSQL+" FOR SHARE OF c,s NOWAIT", world, MistRuleset, city, world, player).Scan(append([]any{&ref, &v.Global}, row.Dest()...)...)
	if err != nil {
		return v, ref, err
	}
	end := s.Now()
	if err = tx.Commit(); err != nil {
		return v, ref, err
	}
	if s.CheckUTC == nil {
		ref = start
	} else if s.CheckUTC(start, ref, end) != nil {
		return v, ref, ErrClock
	}
	if err = row.Decode(); err != nil {
		return v, ref, err
	}
	if b.Rule != citycache.Revision(row.Rule, row.Published) {
		return v, ref, ErrCacheGuard
	}
	v.Format = 3
	v.City, v.Base, v.Carry = city, row.State, row.Economy.Carry
	return v, ref, nil
}
