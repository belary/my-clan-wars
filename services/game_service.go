package services

import (
	"context"
	"crypto/cipher"
	"database/sql"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"my-clan-wars/internal/citycache"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
	"sync"
	"time"
)

var (
	ErrUnavailable = errors.New("world unavailable")
	ErrBlocked     = errors.New("event head blocked; retry later")
	ErrEarly       = errors.New("event not due")
	ErrBacklog     = errors.New("world backlog; retry later")
	ErrForbidden   = errors.New("city or player unavailable")
	ErrConflict    = errors.New("request_id payload conflict")
	ErrTime        = errors.New("logical time reversal")
	ErrInvalid     = errors.New("invalid command")
	ErrPending     = errors.New("building already has a pending order")
	ErrFunds       = errors.New("insufficient resources")
	ErrNameTaken   = errors.New("village name already taken")
)

type GameService struct {
	feedKey         cipher.AEAD
	PlayWorld       int64
	CityCache       *citycache.Client
	CheckUTC        func(time.Time, time.Time, time.Time) error
	Ready           func(context.Context) error
	DatabaseTimeout time.Duration
	CityActors      bool
	FenceChecks     bool
	ActorOwner      string
	actors          cityActors
	catalogs        catalogCache
	scanOnce        sync.Once
	scanner         *Scanner
	DB              *sql.DB
	Now             func() time.Time
	MaxCatchup      int
	Observer        Observer

	WorldNotices        *NoticeReader
	EncyclopediaEnabled bool
}

func New(db *gorm.DB) (*GameService, error) {
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	return &GameService{DB: pool, Now: time.Now, MaxCatchup: 64}, nil
}
func (s *GameService) now() time.Time { return s.Now().UTC().Truncate(time.Second) }

type world struct {
	Ruleset      int64
	Code         string
	Status       int
	Speed        string
	Start        time.Time
	End, Through sql.NullTime
	State        citystate.State
	Guard        citycache.Guard
}

// City writes take a shared world lock (maintenance barrier), then one
// exclusive city lock. World commands and legacy writes stay exclusive.
func lockScope(ctx context.Context, tx *sql.Tx, id, city int64) (world, error) {
	w, err := lockWorld(ctx, tx, id, city != 0)
	if err != nil || city == 0 {
		return w, err
	}
	w.State, err = lockMistCity(ctx, tx, w, id, city)
	if err == nil {
		w.Through = sql.NullTime{Time: w.State.Economy.SettledAt, Valid: true}
	}
	return w, err
}

func lockWorld(ctx context.Context, tx *sql.Tx, id int64, shared bool) (world, error) {
	lock := " FOR UPDATE OF w"
	if shared {
		lock = " FOR SHARE OF w"
	}
	var w world
	fields := "w.ruleset_id,w.status,w.speed_multiplier,w.start_at,w.end_at,w.processed_through_at,r.code"
	dest := []any{&w.Ruleset, &w.Status, &w.Speed, &w.Start, &w.End, &w.Through, &w.Code}
	if shared {
		fields += "," + citycache.Columns
		dest = append(dest, w.Guard.Dest()...)
	}
	err := tx.QueryRowContext(ctx, "SELECT "+fields+" FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE w.id=?"+lock, id).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrUnavailable
	}
	return w, err
}

func lockMistCity(ctx context.Context, tx *sql.Tx, w world, id, city int64) (citystate.State, error) {
	return lockMistRecord(ctx, tx, w, id, city, false, nil)
}

func lockMistRecord(ctx context.Context, tx *sql.Tx, w world, id, city int64, battle bool, m *citystate.Memory) (citystate.State, error) {
	if w.Code != MistRuleset {
		return citystate.State{}, ErrInvalid
	}
	var record citystate.Record
	// The pair lock supplies the same identity proof as citystate.Derive.
	// LockWorld checks the world's ruleset, checked against record.Rule below.
	var identity string
	if battle {
		identity = ` JOIN player p ON p.id=wp.player_id JOIN cfg_faction f ON f.id=wp.faction_id AND f.ruleset_id=r.id
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id `
	}
	fields, lock := citystate.Columns, " FOR UPDATE OF c,s"
	dest := record.Dest()
	var material, catalog, garrison, orders, march, troops uint64
	var fenceOwner string
	var fenceEpoch uint64
	var fenceLive bool
	_, fenced := ctx.Value(fenceContextKey{}).(fencePolicy)
	if fenced {
		fields += ",af.owner,af.epoch,af.lease_until>UTC_TIMESTAMP(6)"
		identity += " JOIN city_actor_fence af ON af.city_id=c.id AND af.world_id=c.world_id "
		lock += " FOR SHARE OF af"
		dest = append(dest, &fenceOwner, &fenceEpoch, &fenceLive)
	}
	if battle && m != nil {
		fields += ",vm.revision,vc.revision,va.garrison_rev,va.order_rev,va.march_rev,vg.garrison_rev"
		identity += " JOIN city_actor_material_revision vm ON vm.city_id=c.id JOIN city_actor_material_revision vc ON vc.city_id=0 JOIN city_actor_asset_revision va ON va.city_id=c.id JOIN city_actor_asset_revision vg ON vg.city_id=0 "
		lock += " FOR UPDATE OF va FOR SHARE OF vm,vc,vg"
		dest = append(dest, &material, &catalog, &garrison, &orders, &march, &troops)
	}
	err := tx.QueryRowContext(sqlstats.Stage(ctx, "city_lock"), `SELECT `+fields+` FROM city c JOIN city_mist_stock s ON s.city_id=c.id AND s.world_id=c.world_id AND s.world_player_id=c.world_player_id
 JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id AND wp.player_id=s.player_id AND wp.faction_id=s.faction_id AND wp.ruleset_id=s.ruleset_id
 JOIN cfg_ruleset r ON r.id=s.ruleset_id AND r.status=1 AND r.published_at=s.ruleset_published_at`+identity+`
 WHERE c.id=? AND c.world_id=?`+lock, city, id).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return record.State, ErrForbidden
	}
	if err != nil {
		return record.State, err
	}
	if fenced {
		if err = checkActorFence(ctx, QueueID{id, city}, fenceOwner, fenceEpoch, fenceLive); err != nil {
			return record.State, err
		}
	}
	if err = record.DecodeWithMemory(m); err != nil {
		return record.State, err
	}
	if battle && m != nil {
		if material == 0 || catalog == 0 || garrison == 0 || orders == 0 || march == 0 || troops == 0 {
			return record.State, ErrInvalid
		}
		m.PrepareMaterial(material, catalog)
		m.PrepareAssets(garrison, orders, march, troops)
	}
	if record.Rule != w.Ruleset {
		return record.State, ErrInvalid
	}
	return record.State, nil
}
func (w world) commandAt(now time.Time) error {
	if w.Status != 1 || w.Speed != "1.00" || now.Before(w.Start) || (w.End.Valid && !now.Before(w.End.Time)) {
		return ErrUnavailable
	}
	if w.Through.Valid && now.Before(w.Through.Time) {
		return ErrTime
	}
	return nil
}

type event struct {
	Global                                       bool
	ID, Subject, City, Peer                      int64
	Type, SubjectType, Priority, Status, Retries int
	Due                                          time.Time
	Retry                                        sql.NullTime
}

func head(ctx context.Context, tx *sql.Tx, worldID, city int64, rule string) (event, error) {
	var e event
	const columns = "city_id,peer_city_id,id,subject_id,event_type,subject_type,priority,status,retry_count,due_at,retry_after"
	const firstKey = "SELECT id,due_at,priority FROM world_event WHERE world_id=? AND city_id=?"
	const first = " ORDER BY due_at,priority,id LIMIT 1"
	query, args := "SELECT 0,0,id,subject_id,event_type,subject_type,priority,status,retry_count,due_at,retry_after FROM world_event WHERE world_id=? AND status IN (0,2)"+first, []any{worldID}
	if rule == MistRuleset {
		// Keep status an equality so each branch can stop on its first index entry.
		const global = "(" + firstKey + " AND status=0" + first + ") UNION ALL (" + firstKey + " AND status=2" + first + ")"
		query = "SELECT " + columns + " FROM world_event WHERE id=(SELECT id FROM (" + global + " UNION ALL " + citystate.CityCandidates + ") AS candidates" + first + ") AND world_id=?"
		args = []any{worldID, 0, worldID, 0, worldID, city, worldID, city, worldID, city, worldID, city, worldID}
	}
	err := tx.QueryRowContext(ctx, query, args...).Scan(&e.City, &e.Peer, &e.ID, &e.Subject, &e.Type, &e.SubjectType, &e.Priority, &e.Status, &e.Retries, &e.Due, &e.Retry)
	e.Global = err == nil && rule == MistRuleset && e.City == 0 && city != 0
	return e, err
}
func watermark(ctx context.Context, tx *sql.Tx, id int64, at time.Time) error {
	_, err := tx.ExecContext(ctx, "UPDATE game_world SET processed_through_at=? WHERE id=? AND (processed_through_at IS NULL OR processed_through_at<=?)", at, id, at)
	return err
}

// mutate drains one event per transaction, then rechecks under the world lock.
func (s *GameService) mutate(ctx context.Context, id, city int64, replay func(*sql.Tx) (bool, error), apply func(*sql.Tx, world, time.Time) error) error {
	return s.mutatePrepared(ctx, id, city, replay, nil, apply)
}

func (s *GameService) mutatePrepared(ctx context.Context, id, city int64, replay func(*sql.Tx) (bool, error), prepare func(*sql.Tx, world) error, apply func(*sql.Tx, world, time.Time) error) error {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	for n := 0; n <= s.MaxCatchup; n++ {
		e, now, err := s.mutateAttempt(ctx, id, city, replay, prepare, apply)
		if err != nil || e.ID == 0 {
			return err
		}
		if e.Global {
			return ErrBlocked
		}
		if n == s.MaxCatchup {
			return ErrBacklog
		}
		if completed, readErr := s.yieldCompleted(ctx, id, city, e, now); readErr != nil {
			return readErr
		} else if completed {
			continue
		}
		if _, err = s.processHead(ctx, id, city, 0, "catchup"); err != nil {
			return err
		}
	}
	return ErrBacklog
}

// One actor turn per transaction. The caller resolves earlier work only
// after the turn and its DB locks have been released.
func (s *GameService) mutateAttempt(ctx context.Context, id, city int64, replay func(*sql.Tx) (bool, error), prepare func(*sql.Tx, world) error, apply func(*sql.Tx, world, time.Time) error) (event, time.Time, error) {
	turn, err := s.enterCities(ctx, id, city, 0)
	if err != nil {
		return event{}, time.Time{}, err
	}
	defer turn.finish(false)
	defer s.releaseActorTickets(ctx, turn)
	ctx = s.fencedContext(ctx, turn)
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return event{}, time.Time{}, err
	}
	defer tx.Rollback()
	started := time.Now()
	w, err := s.timedLock(ctx, tx, id, city)
	if err != nil {
		return event{}, time.Time{}, err
	}
	if replay != nil {
		done, e := replay(tx)
		if done || e != nil {
			if done {
				s.count("replay")
			} else if errors.Is(e, ErrConflict) {
				s.count("request_conflict")
			}
			return event{}, time.Time{}, e
		}
	}
	if prepare != nil {
		if err := prepare(tx, w); err != nil {
			return event{}, time.Time{}, err
		}
	}
	ref, err := s.businessTime(ctx, tx)
	if err != nil {
		return event{}, time.Time{}, err
	}
	now := ref.Truncate(time.Second)
	if err = w.commandAt(now); err != nil {
		return event{}, time.Time{}, err
	}
	e, err := head(ctx, tx, id, city, w.Code)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return event{}, time.Time{}, err
	}
	if err == nil && !e.Due.After(now) {
		return e, now, nil
	}
	err = apply(tx, w, now)
	if err == nil && city == 0 {
		err = watermark(ctx, tx, id, now)
	}
	if err != nil {
		return event{}, time.Time{}, err
	}
	err = s.commitCity(ctx, tx, ref, w, id, city)
	if s.Observer != nil && err == nil {
		s.Observer.Duration("command_tx", time.Since(started))
	}
	return event{}, time.Time{}, err
}

func (s *GameService) Join(ctx context.Context, worldID, playerID, factionID int64, name string) (models.JoinResult, error) {
	return s.join(ctx, worldID, playerID, factionID, name, "")
}

// JoinMist protects the preview from founding in a legacy world by mistake.
func (s *GameService) JoinMist(ctx context.Context, worldID, playerID, factionID int64, name string) (models.JoinResult, error) {
	return s.join(ctx, worldID, playerID, factionID, name, MistRuleset)
}

func (s *GameService) join(ctx context.Context, worldID, playerID, factionID int64, name, expectedRule string) (models.JoinResult, error) {
	var out models.JoinResult
	if name == "" || len([]rune(name)) > 64 || playerID <= 0 {
		return out, ErrInvalid
	}
	lookup := func(tx *sql.Tx) (bool, error) {
		var rule string
		err := tx.QueryRowContext(ctx, `SELECT wp.id,c.id,r.code FROM city c `+cityRelations+`
            JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE c.is_capital=1 AND c.world_id=? AND wp.player_id=? AND c.status=1 AND wp.status=1 AND p.status=1`, worldID, playerID).Scan(&out.WorldPlayerID, &out.CityID, &rule)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err == nil && expectedRule != "" && rule != expectedRule {
			return false, ErrInvalid
		}
		return err == nil, err
	}
	err := s.mutate(ctx, worldID, 0, lookup, func(tx *sql.Tx, w world, now time.Time) error {
		if expectedRule != "" && w.Code != expectedRule {
			return ErrInvalid
		}
		if w.Code == MistRuleset {
			if err := joinMistSeason(ctx, tx, worldID, now); err != nil {
				return err
			}
		}
		// A membership without a valid capital must never create another city.
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM world_player WHERE world_id=? AND player_id=?)", worldID, playerID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrForbidden
		}
		var valid int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cfg_faction f JOIN player p ON p.id=? AND p.status=1 WHERE f.ruleset_id=? AND f.id=?`, playerID, w.Ruleset, factionID).Scan(&valid); err != nil {
			return err
		}
		if valid != 1 {
			return ErrInvalid
		}
		var tile int64
		tileQuery := `SELECT t.id FROM map_tile t JOIN game_world w ON w.id=t.world_id LEFT JOIN city c ON c.tile_id=t.id WHERE t.world_id=? AND t.x<w.map_width AND t.y<w.map_height AND t.can_found_city=1 AND c.id IS NULL`
		if w.Code == MistRuleset {
			var taken bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM world_player WHERE world_id=? AND lord_name=?)", worldID, name).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return ErrNameTaken
			}
			tileQuery += ` AND t.resource_bonus->>'$.kind'='meadow'
 AND NOT EXISTS (SELECT 1 FROM mist_settlement s WHERE s.world_id=t.world_id AND s.tile_id=t.id AND s.status=0 AND s.arrival_at<=?)
 ORDER BY CASE WHEN t.x=61 AND t.y=63 THEN 0 WHEN t.x=56 AND t.y=62 THEN 1 WHEN t.x=66 AND t.y=64 THEN 2 ELSE 3 END,t.y,t.x LIMIT 1`
		} else {
			tileQuery += " ORDER BY t.y,t.x LIMIT 1"
		}
		args := []any{worldID}
		if w.Code == MistRuleset {
			args = append(args, now)
		}
		if err := tx.QueryRowContext(ctx, tileQuery, args...).Scan(&tile); err != nil {
			return fmt.Errorf("no free founding tile: %w", err)
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO world_player(world_id,ruleset_id,player_id,faction_id,lord_name) VALUES(?,?,?,?,?)`, worldID, w.Ruleset, playerID, factionID, name)
		if err != nil {
			return err
		}
		out.WorldPlayerID, err = r.LastInsertId()
		if err != nil {
			return err
		}
		r, err = tx.ExecContext(ctx, `INSERT INTO city(world_id,world_player_id,tile_id,name,is_capital) VALUES(?,?,?,?,1)`, worldID, out.WorldPlayerID, tile, name)
		if err != nil {
			return err
		}
		out.CityID, err = r.LastInsertId()
		if err != nil {
			return err
		}
		// Initial resources and buildings are part of the explicitly versioned dev ruleset.
		if w.Code == MistRuleset {
			if err := initMistCity(ctx, tx, worldID, w.Ruleset, out.CityID, now); err != nil {
				return err
			}
			// This transaction already owns the exclusive world lock.
			policy, err := latestGoldPolicy(ctx, tx, worldID)
			if err != nil {
				return err
			}
			if policy.Grant {
				if _, err = grantWelcome(ctx, tx, worldID, out.WorldPlayerID, out.CityID, policy, goldFounding, now); err != nil {
					return err
				}
			}
			// Join already owns the world exclusively. No negative keys exist,
			// but require the same protection for a newly allocated city.
			var guard citycache.Guard
			if err = tx.QueryRowContext(ctx, "SELECT "+citycache.Columns+" FROM game_world w WHERE w.id=?", worldID).Scan(guard.Dest()...); err != nil {
				return err
			}
			return s.invalidateCity(ctx, guard, worldID, out.CityID)
		}
		if w.Code != "dev-economy-v1" {
			return fmt.Errorf("initialization unsupported for ruleset %s", w.Code)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,id,ROW_NUMBER() OVER(ORDER BY id),IF(code='castle',1,0) FROM cfg_building WHERE ruleset_id=? AND (faction_id IS NULL OR faction_id=?)`, out.CityID, w.Ruleset, factionID)
		if err != nil {
			return err
		}
		initial := models.Values{Wood: 200 * models.Unit, Stone: 200 * models.Unit, Iron: 200 * models.Unit, Food: 200 * models.Unit, Crystal: 200 * models.Unit}
		_, err = tx.ExecContext(ctx, `INSERT INTO city_resource(city_id,wood,stone,iron,food,crystal,warehouse_capacity,granary_capacity,crystal_capacity,settled_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, out.CityID, initial.Wood, initial.Stone, initial.Iron, initial.Food, initial.Crystal, 1000*models.Unit, 1000*models.Unit, 1000*models.Unit, now)
		if err != nil {
			return err
		}
		return models.Ledger(ctx, tx, worldID, out.CityID, 3, out.CityID, 1, 5, models.Values{}, initial, now)
	})
	if err != nil {
		return models.JoinResult{}, err
	}
	return out, nil
}

// Commands, reads and event workers must agree on the complete ownership
// chain. A city ID or player ID alone does not establish world membership.
const cityRelations = `
 JOIN game_world w ON w.id=c.world_id
 JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id AND wp.ruleset_id=w.ruleset_id
 JOIN cfg_faction f ON f.id=wp.faction_id AND f.ruleset_id=w.ruleset_id
 JOIN player p ON p.id=wp.player_id
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id `

const cityOwnerFilter = ` WHERE c.id=? AND c.world_id=? AND wp.player_id=? AND c.status=1 AND wp.status=1 AND p.status=1`

// Match head's queue scope and ordering, including blocked or retrying heads.
// Only the boundary is needed to estimate resources. Bind the queue IDs as
// constants so MySQL can use the city head index without a correlated scan.
const cityReadSQL = `SELECT wp.id,wp.faction_id,r.id,r.code,
 IF(r.status=1,r.published_at,NULL),UTC_TIMESTAMP(6),
 IF(r.code=?,
 (SELECT due_at FROM world_event WHERE world_id=? AND (city_id IN (0,?) OR peer_city_id=c.id) AND status IN (0,2) ORDER BY due_at,priority,id LIMIT 1),
 (SELECT due_at FROM world_event WHERE world_id=? AND status IN (0,2) ORDER BY due_at,priority,id LIMIT 1))
 FROM city c ` + cityRelations + ` JOIN cfg_ruleset r ON r.id=w.ruleset_id` + cityOwnerFilter

func authorize(ctx context.Context, tx *sql.Tx, worldID, playerID, cityID int64) (int64, int64, error) {
	var wp, faction int64
	err := tx.QueryRowContext(ctx, `SELECT wp.id,wp.faction_id FROM city c `+cityRelations+cityOwnerFilter, cityID, worldID, playerID).Scan(&wp, &faction)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrForbidden
	}
	return wp, faction, err
}

func (s *GameService) City(ctx context.Context, worldID, playerID, cityID int64) (models.City, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	if s.CityCache != nil && s.CityCache.Binding().World == worldID && ctx.Value(rebuildKey{}) == true {
		if out, ok := s.rebuildCity(ctx, worldID, playerID, cityID); ok {
			return out, nil
		}
	}
	out, err := s.readCityState(ctx, worldID, playerID, cityID)
	if errors.Is(err, sql.ErrNoRows) {
		// Legacy cities have no mist row. Never bypass a failed mist binding.
		return s.cityDetails(ctx, worldID, playerID, cityID, false)
	}
	return out, err
}

// The original detail reader is also the independent integration-test oracle.
func (s *GameService) cityDetails(ctx context.Context, worldID, playerID, cityID int64, allowMist bool) (models.City, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	out := models.City{ID: cityID, Buildings: []models.Building{}, Orders: []models.Order{}}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var faction, ruleID int64
	var ruleCode string
	var published, due sql.NullTime
	var ref time.Time
	start := s.Now()
	err = tx.QueryRowContext(sqlstats.Stage(ctx, "city_context"), cityReadSQL,
		MistRuleset, worldID, cityID, worldID, cityID, worldID, playerID).Scan(
		&out.WorldPlayerID, &faction, &ruleID, &ruleCode, &published, &ref, &due)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrForbidden
	}
	if err != nil {
		return out, err
	}
	if ruleCode == MistRuleset && !allowMist {
		return out, ErrForbidden
	}
	if s.CheckUTC == nil {
		ref = start // offline simulations use an injected timeline
	} else if s.CheckUTC(start, ref, s.Now()) != nil {
		return out, ErrClock
	}
	at := ref.UTC().Truncate(time.Second)
	if due.Valid && !due.Time.After(at) {
		at = due.Time
		out.PendingEvents = true
	}
	out.EstimatedAt = at
	if ruleCode == MistRuleset {
		out.Projection = &models.Projection{}
		if due.Valid {
			out.Projection.NextEvent = &due.Time
		}
		catalog, err := s.loadReadCatalog(ctx, tx, catalogKey{ruleID, faction, published.Time})
		if err != nil {
			return out, err
		}
		r, sites, err := mistStateWithCatalog(ctx, tx, cityID, ruleID, catalog)
		if err != nil {
			return out, err
		}
		state, err := citystate.Derive(ctx, tx, cityID, r)
		if err != nil {
			return out, err
		}
		out.ActiveTraining, out.Garrison, out.TroopReserved = state.Training, state.Garrison, state.Reserved()
		out.ActiveMarch = state.March
		out.TroopUpkeep, err = state.Upkeep()
		if err != nil {
			return out, err
		}
		settled, err := state.Economy.At(at)
		if err != nil {
			return out, err
		}
		out.Economy = &settled
		out.Governance = state.Governance.View()
		out.Projection.Carry = settled.Carry
		for _, p := range sites {
			out.Buildings = append(out.Buildings, p.Building)
		}
	} else {
		r, err := models.LoadResources(ctx, tx, cityID)
		if err != nil {
			return out, err
		}
		out.Resources, err = r.At(at)
		if err != nil {
			return out, err
		}
		rows, err := tx.QueryContext(ctx, `SELECT cb.id,b.code,cb.level FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id WHERE cb.city_id=? AND b.ruleset_id=? AND (b.faction_id IS NULL OR b.faction_id=?) ORDER BY cb.slot_no`, cityID, ruleID, faction)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var b models.Building
			if err = rows.Scan(&b.ID, &b.Code, &b.Level); err != nil {
				rows.Close()
				return out, err
			}
			out.Buildings = append(out.Buildings, b)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
	}
	if ruleCode == MistRuleset {
		out.Orders = nil
		out.ActiveOrder, err = citystate.ActiveOrder(ctx, tx, worldID, cityID)
		return out, err
	}
	rows, err := tx.QueryContext(sqlstats.Stage(ctx, "orders"), `SELECT o.id,o.building_id,o.target_level,o.status,o.start_at,o.finish_at
 FROM game_order o JOIN city_building cb ON cb.id=o.building_id AND cb.city_id=o.city_id
 WHERE o.city_id=? AND o.world_id=? AND o.queue_type=1 ORDER BY o.id`, cityID, worldID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var o models.Order
		if err = rows.Scan(&o.ID, &o.BuildingID, &o.TargetLevel, &o.Status, &o.StartAt, &o.FinishAt); err != nil {
			return out, err
		}
		out.Orders = append(out.Orders, o)
	}
	return out, rows.Err()
}
