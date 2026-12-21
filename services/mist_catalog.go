package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"my-clan-wars/internal/sqlstats"
)

// One cache per GameService/database. Published definitions are immutable;
// a new publication must have a new revision. Never use this for payments.
type catalogKey struct {
	ruleset, faction int64
	published        time.Time
}
type readCatalog struct {
	codes       map[int64]string
	definitions map[string]*MistBlueprint
}

func (c *readCatalog) copyDefinitions() map[string]*MistBlueprint {
	out := make(map[string]*MistBlueprint, len(c.definitions))
	for code, b := range c.definitions {
		out[code] = &MistBlueprint{Requirements: maps.Clone(b.Requirements), Levels: slices.Clone(b.Levels)}
	}
	return out
}

type catalogEntry struct {
	ready   chan struct{}
	catalog *readCatalog
	err     error
}
type catalogCache struct {
	mu      sync.Mutex
	entries map[catalogKey]*catalogEntry
}

func (c *catalogCache) get(ctx context.Context, key catalogKey, load func() (*readCatalog, error)) (*readCatalog, error) {
	if key.published.IsZero() {
		return load()
	}
	c.mu.Lock()
	if e := c.entries[key]; e != nil {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-e.ready:
			return e.catalog, e.err
		}
	}
	if c.entries == nil {
		c.entries = make(map[catalogKey]*catalogEntry)
	}
	// Evict only a completed load. If all slots are loading, bypass the cache.
	if len(c.entries) >= 8 {
		for k, v := range c.entries {
			if v.catalog != nil {
				delete(c.entries, k)
				break
			}
		}
		if len(c.entries) >= 8 {
			c.mu.Unlock()
			return load()
		}
	}
	e := &catalogEntry{ready: make(chan struct{})}
	c.entries[key] = e
	c.mu.Unlock()
	catalog, err := load()
	c.mu.Lock()
	e.catalog, e.err = catalog, err
	if err != nil {
		delete(c.entries, key)
	}
	close(e.ready)
	c.mu.Unlock()
	return catalog, err
}

func (s *GameService) loadReadCatalog(ctx context.Context, tx *sql.Tx, key catalogKey) (*readCatalog, error) {
	return s.catalogs.get(ctx, key, func() (*readCatalog, error) {
		rows, err := tx.QueryContext(sqlstats.Stage(ctx, "catalog"), `SELECT b.id,b.code,b.requirements,b.max_level,l.level,l.cost,l.effects
 FROM cfg_building b LEFT JOIN cfg_building_level l ON l.building_type_id=b.id
 WHERE b.ruleset_id=? AND (b.faction_id IS NULL OR b.faction_id=?) ORDER BY b.id,l.level`, key.ruleset, key.faction)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := &readCatalog{codes: make(map[int64]string), definitions: make(map[string]*MistBlueprint)}
		bytes, levels, expected := 0, 0, 0
		for rows.Next() {
			var id int64
			var code string
			var req, cost, effects []byte
			var info MistLevelInfo
			var maxLevel int
			if err = rows.Scan(&id, &code, &req, &maxLevel, &info.Level, &cost, &effects); err != nil {
				return nil, err
			}
			bytes += len(req) + len(cost) + len(effects) + len(code)
			levels++
			if bytes > 1<<20 || levels > 1024 {
				return nil, fmt.Errorf("mist read catalog exceeds limits")
			}
			def := out.definitions[code]
			if def == nil {
				expected += maxLevel
				def = &MistBlueprint{}
				if err = json.Unmarshal(req, &def.Requirements); err != nil {
					return nil, err
				}
				out.codes[id] = code
				out.definitions[code] = def
			}
			if info.Level > maxLevel || info.Level != len(def.Levels)+1 {
				return nil, fmt.Errorf("non-contiguous mist levels")
			}
			if err = decode(cost, &info.Cost); err != nil {
				return nil, err
			}
			var effect mistEffect
			if err = decode(effects, &effect); err != nil {
				return nil, err
			}
			info.Population, info.Value, info.Seconds = effect.Population, effect.Value, effect.Seconds
			def.Levels = append(def.Levels, info)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if levels == 0 || levels != expected {
			return nil, fmt.Errorf("incomplete mist catalog")
		}
		return out, nil
	})
}
