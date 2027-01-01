package services

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"
)

const incomingSiege = " AND m.terms_snapshot->>'$.mode'='siege'"

type defenseWave struct {
	X     int       `json:"x"`
	Y     int       `json:"y"`
	Due   time.Time `json:"due_at"`
	Siege bool      `json:"siege,omitempty"`
	id    int64
}

type defenseCity struct {
	City    int64        `json:"city_id,string"`
	Name    string       `json:"name"`
	Capital bool         `json:"capital"`
	Count   int64        `json:"count,string"`
	First   defenseWave  `json:"first"`
	Siege   *defenseWave `json:"first_siege,omitempty"`
}

func firstDefenseWave(ctx context.Context, tx *sql.Tx, world, city int64, siege bool) (defenseWave, error) {
	var wave defenseWave
	query := `SELECT m.id,t.x,t.y,m.arrival_at,COALESCE(m.terms_snapshot->>'$.mode','')='siege'` + incomingFrom
	if siege {
		query += incomingSiege
	}
	err := tx.QueryRowContext(ctx, query+` ORDER BY m.arrival_at,m.id LIMIT 1`, world, city).
		Scan(&wave.id, &wave.X, &wave.Y, &wave.Due, &wave.Siege)
	return wave, err
}

func (s *GameService) DefenseOverview(ctx context.Context, t MarchTarget) (PrivatePage[defenseCity], error) {
	return privateRead(ctx, s, t, FeedQuery{Limit: 10}, "defense", func(ctx context.Context, tx *sql.Tx, member int64, _ feedAnchor) ([]defenseCity, feedAnchor, error) {
		items, err := defenseCities(ctx, tx, t.World, member)
		return items, feedAnchor{}, err
	})
}

func defenseCities(ctx context.Context, tx *sql.Tx, world, member int64) ([]defenseCity, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,name,is_capital FROM city
 WHERE world_id=? AND world_player_id=? AND status=1 ORDER BY id`, world, member)
	if err != nil {
		return nil, err
	}
	var cities []defenseCity
	for rows.Next() {
		var c defenseCity
		if err = rows.Scan(&c.City, &c.Name, &c.Capital); err != nil {
			rows.Close()
			return nil, err
		}
		cities = append(cities, c)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	alerts := make([]defenseCity, 0, len(cities))
	for _, c := range cities {
		c.First, err = firstDefenseWave(ctx, tx, world, c.City, false)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)`+incomingFrom, world, c.City).Scan(&c.Count); err != nil {
			return nil, err
		}
		if !c.First.Siege {
			wave, err := firstDefenseWave(ctx, tx, world, c.City, true)
			if err == nil {
				c.Siege = &wave
			} else if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		alerts = append(alerts, c)
	}
	sort.SliceStable(alerts, func(i, j int) bool { return alerts[i].First.Due.Before(alerts[j].First.Due) })
	return alerts, nil
}
