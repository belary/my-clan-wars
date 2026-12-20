package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"my-clan-wars/services"
)

type e1Actor struct {
	Actor  actor
	World  int64
	Before before
}

var e1Identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type e1Dataset struct {
	Run, State, Directory string
	ReadRate, WriteRate   int
	Worlds                []int64
	Actors                [][]e1Actor
	Limits                map[string]e1Limit
	OriginalWatermarks    map[int64]time.Time
}
type e1Limit struct {
	Key    string
	Max    int64
	Digest closureDigest
}

// Freeze the existing primary-key prefixes, including all previous evidence rows.
// New fixture rows have larger auto IDs; original worlds' background watermarks
// are recorded separately and do not count as business changes.
func e1Preservation(ctx context.Context, db *sql.DB, limits map[string]e1Limit) (map[string]e1Limit, error) {
	tx, e := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if limits == nil {
		limits = map[string]e1Limit{}
		rows, e := tx.QueryContext(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema=DATABASE() AND table_type='BASE TABLE' ORDER BY table_name")
		if e != nil {
			return nil, e
		}
		var tables []string
		for rows.Next() {
			var name string
			if e = rows.Scan(&name); e != nil {
				rows.Close()
				return nil, e
			}
			tables = append(tables, name)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return nil, e
		}
		for _, t := range tables {
			if !e1Identifier.MatchString(t) {
				return nil, fmt.Errorf("unsafe table")
			}
			var key string
			if e = tx.QueryRowContext(ctx, "SELECT column_name FROM information_schema.key_column_usage WHERE table_schema=DATABASE() AND table_name=? AND constraint_name='PRIMARY' ORDER BY ordinal_position LIMIT 1", t).Scan(&key); e != nil || !e1Identifier.MatchString(key) {
				return nil, fmt.Errorf("invalid primary key")
			}
			var max int64
			if e = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(`"+key+"`),0) FROM `"+t+"`").Scan(&max); e != nil {
				return nil, e
			}
			limits[t] = e1Limit{Key: key, Max: max}
		}
	}
	out := map[string]e1Limit{}
	for t, l := range limits {
		if !e1Identifier.MatchString(t) || !e1Identifier.MatchString(l.Key) {
			return nil, fmt.Errorf("invalid preservation identifier")
		}
		keys, e := tx.QueryContext(ctx, "SELECT column_name FROM information_schema.key_column_usage WHERE table_schema=DATABASE() AND table_name=? AND constraint_name='PRIMARY' ORDER BY ordinal_position", t)
		if e != nil {
			return nil, e
		}
		var order []string
		for keys.Next() {
			var k string
			if e = keys.Scan(&k); e != nil {
				keys.Close()
				return nil, e
			}
			if !e1Identifier.MatchString(k) {
				keys.Close()
				return nil, fmt.Errorf("bad key")
			}
			order = append(order, "`"+k+"`")
		}
		e = keys.Err()
		keys.Close()
		if e != nil {
			return nil, e
		}
		rows, e := tx.QueryContext(ctx, "SELECT * FROM `"+t+"` WHERE `"+l.Key+"`<=? ORDER BY "+strings.Join(order, ","), l.Max)
		if e != nil {
			return nil, e
		}
		cols, e := rows.Columns()
		if e != nil {
			rows.Close()
			return nil, e
		}
		h := sha256.New()
		enc := json.NewEncoder(h)
		_ = enc.Encode(cols)
		var n int64
		for rows.Next() {
			v := make([]any, len(cols))
			ptr := make([]any, len(cols))
			for i := range v {
				ptr[i] = &v[i]
			}
			if e = rows.Scan(ptr...); e != nil {
				rows.Close()
				return nil, e
			}
			for i, col := range cols {
				if t == "game_world" && (col == "processed_through_at" || col == "updated_at") {
					v[i] = "background-watermark-excluded"
				}
			}
			if e = enc.Encode(v); e != nil {
				rows.Close()
				return nil, e
			}
			n++
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return nil, e
		}
		l.Digest = closureDigest{Rows: n, SHA256: fmt.Sprintf("%x", h.Sum(nil))}
		out[t] = l
	}
	return out, tx.Commit()
}

func prepareE1(config, directory string, reads, writes int) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	root := filepath.Dir(r.c.Prefix)
	directory, e = closureOwned(root, directory)
	if e != nil {
		return e
	}
	if reads < 1 || writes < 1 || writes > 40 {
		return fmt.Errorf("E1 preparation rate out of local fixture bounds")
	}
	path := filepath.Join(directory, "dataset-private.json")
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		return fmt.Errorf("dataset already exists; never initialize again")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	d := e1Dataset{Run: fmt.Sprintf("e1-%d", time.Now().UnixNano()), Directory: directory, State: "preparing", ReadRate: reads, WriteRate: writes}
	defer func() {
		if ret != nil {
			d.State = "failed_preparation_retained"
		}
		_ = save(path, d)
	}()
	d.Limits, e = e1Preservation(ctx, r.db, nil)
	if e != nil {
		return e
	}
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return e
	}
	d.OriginalWatermarks, e = closureWatermarks(ctx, tx)
	tx.Rollback()
	if e != nil {
		return e
	}
	if e = save(path, d); e != nil {
		return e
	}
	game := &services.GameService{DB: r.db, Now: time.Now, MaxCatchup: 64}
	perTrial := writes * 720
	for trial := 0; trial < 3; trial++ {
		// Keep the three repetitions' initial city/stock/slot distributions identical.
		var all []e1Actor
		for len(all) < perTrial {
			size := perTrial - len(all)
			if size > 2000 {
				size = 2000
			}
			world, e := game.CreateMistWorld(ctx, fmt.Sprintf("%s-r%d-%d", d.Run, trial+1, len(all)), time.Now().UnixNano(), os.DirFS("docs/design"))
			if e != nil {
				return e
			}
			d.Worlds = append(d.Worlds, world)
			if e = save(path, d); e != nil {
				return e
			}
			var legal int
			if e = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM map_tile WHERE world_id=? AND can_found_city=1 AND resource_bonus->>'$.kind'='meadow'", world).Scan(&legal); e != nil {
				return e
			}
			if legal < len(r.f.Players) {
				return fmt.Errorf("not enough legal founding tiles for normal capitals")
			}
			if size > legal {
				size = legal
			}
			var faction int64
			if e = r.db.QueryRowContext(ctx, "SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=?", world).Scan(&faction); e != nil {
				return e
			}
			templates := make([]e1Actor, 0, len(r.f.Players))
			for i, a := range r.f.Players {
				if i >= size {
					break
				}
				joined, e := game.JoinMist(ctx, world, a.Player, faction, fmt.Sprintf("e1-owner-%d", i))
				if e != nil {
					return e
				}
				a.City = joined.CityID
				tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
				if e != nil {
					return e
				}
				opening, e := loadEconomy(ctx, tx, a.City)
				if e != nil {
					tx.Rollback()
					return e
				}
				if e = tx.Commit(); e != nil {
					return e
				}
				templates = append(templates, e1Actor{Actor: a, World: world, Before: before{Economy: opening, Carry: opening.Carry, Member: joined.WorldPlayerID}})
			}
			cities := append([]e1Actor{}, templates...)
			for len(cities) < size {
				batch := size - len(cities)
				if batch > 100 {
					batch = 100
				}
				tx, e := r.db.BeginTx(ctx, nil)
				if e != nil {
					return e
				}
				rows, e := tx.QueryContext(ctx, "SELECT t.id FROM map_tile t LEFT JOIN city c ON c.tile_id=t.id WHERE t.world_id=? AND t.can_found_city=1 AND t.resource_bonus->>'$.kind'='meadow' AND c.id IS NULL ORDER BY t.id LIMIT ?", world, batch)
				if e != nil {
					tx.Rollback()
					return e
				}
				var tiles []int64
				for rows.Next() {
					var id int64
					if e = rows.Scan(&id); e != nil {
						rows.Close()
						tx.Rollback()
						return e
					}
					tiles = append(tiles, id)
				}
				e = rows.Err()
				rows.Close()
				if e != nil || len(tiles) != batch {
					tx.Rollback()
					return fmt.Errorf("not enough legal E1 fixture tiles")
				}
				var additions []e1Actor
				for _, tile := range tiles {
					template := templates[(len(cities)+len(additions))%len(templates)]
					a := template
					result, e := tx.ExecContext(ctx, "INSERT INTO city(world_id,world_player_id,tile_id,name,is_capital) VALUES(?,?,?,?,0)", world, a.Before.Member, tile, fmt.Sprintf("%s-fixture-%d", d.Run, len(cities)+len(additions)))
					if e != nil {
						tx.Rollback()
						return e
					}
					a.Actor.City, e = result.LastInsertId()
					if e != nil {
						tx.Rollback()
						return e
					}
					// Fixture-only founding, cloned from a fresh normal JoinMist capital;
					// no production colonization capability or resource refill is introduced.
					queries := []struct {
						q    string
						args []any
					}{
						{"INSERT INTO city_building(city_id,building_type_id,slot_no,instance_no,level) SELECT ?,building_type_id,slot_no,instance_no,level FROM city_building WHERE city_id=?", []any{a.Actor.City, template.Actor.City}},
						{"INSERT INTO city_mist_stock(city_id,wood,clay,iron,crop,wood_carry,clay_carry,iron_carry,crop_carry,settled_at) SELECT ?,wood,clay,iron,crop,wood_carry,clay_carry,iron_carry,crop_carry,settled_at FROM city_mist_stock WHERE city_id=?", []any{a.Actor.City, template.Actor.City}},
						{"INSERT INTO resource_ledger(world_id,city_id,resource_type,source_type,source_id,line_no,reason,delta,balance_before,balance_after,effective_at) SELECT world_id,?,resource_type,3,?,line_no,reason,delta,balance_before,balance_after,effective_at FROM resource_ledger WHERE city_id=? AND source_type=3", []any{a.Actor.City, a.Actor.City, template.Actor.City}},
					}
					for _, q := range queries {
						if _, e = tx.ExecContext(ctx, q.q, q.args...); e != nil {
							tx.Rollback()
							return e
						}
					}
					additions = append(additions, a)
				}
				if e = tx.Commit(); e != nil {
					return e
				}
				cities = append(cities, additions...)
			}
			all = append(all, cities...)
			fmt.Printf("E1 prepared trial=%d world=%d cities=%d\n", trial+1, world, len(cities))
		}
		d.Actors = append(d.Actors, all)
		if e = save(path, d); e != nil {
			return e
		}
	}
	after, e := e1Preservation(ctx, r.db, d.Limits)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(d.Limits, after) {
		return fmt.Errorf("original business rows changed during E1 preparation")
	}
	d.State = "prepared_retained"
	return save(path, d)
}
