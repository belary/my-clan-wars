package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"my-clan-wars/models"
)

const settlementCommand = 10

func settlementSupplies() models.Goods {
	const amount = 300 * models.Unit
	return models.Goods{Wood: amount, Clay: amount, Iron: amount, Crop: amount}
}

type OwnedCity struct {
	ID      int64  `json:"id,string"`
	Name    string `json:"name"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Capital bool   `json:"capital"`
}

func ownedMistCities(ctx context.Context, tx *sql.Tx, world, member int64) ([]OwnedCity, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.name,t.x,t.y,c.is_capital FROM city c
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id
 WHERE c.world_id=? AND c.world_player_id=? AND c.status=1 ORDER BY c.is_capital DESC,c.id`, world, member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cities := make([]OwnedCity, 0, 2)
	for rows.Next() {
		var city OwnedCity
		if err := rows.Scan(&city.ID, &city.Name, &city.X, &city.Y, &city.Capital); err != nil {
			return nil, err
		}
		cities = append(cities, city)
	}
	return cities, rows.Err()
}

type SettlementQuote struct {
	X            int          `json:"x"`
	Y            int          `json:"y"`
	Cost         models.Goods `json:"cost"`
	BalanceAfter models.Goods `json:"balance_after"`
	Departure    time.Time    `json:"departure_at"`
	Arrival      time.Time    `json:"arrival_at"`
	Return       time.Time    `json:"return_at"`
}

type SettlementReturn struct {
	Received models.Goods `json:"received"`
	Overflow models.Goods `json:"overflow"`
}

type SettlementView struct {
	SeasonClosed      bool                  `json:"season_closed,omitempty"`
	NextStrategicSlot *int                  `json:"next_strategic_slot,omitempty"`
	Residence         bool                  `json:"residence"`
	HasBranch         bool                  `json:"has_branch"`
	BranchID          int64                 `json:"branch_id,string,omitempty"`
	ServerTime        time.Time             `json:"server_time"`
	Expedition        *SettlementExpedition `json:"expedition,omitempty"`
}

type SettlementExpedition struct {
	ID      int64             `json:"id,string"`
	X       int               `json:"x"`
	Y       int               `json:"y"`
	Status  int               `json:"status"`
	Arrival time.Time         `json:"arrival_at"`
	Return  time.Time         `json:"return_at"`
	NewCity int64             `json:"new_city_id,string,omitempty"`
	Result  *SettlementReturn `json:"return_result,omitempty"`
}

func settlementTile(tile mapTile) bool {
	return tile.canFound && !tile.occupied && tile.Kind == "meadow"
}

func settlementRequirements(ctx context.Context, tx *sql.Tx, t TrainingTarget, member int64) (residence, branch bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id AND b.ruleset_id=wp.ruleset_id
 WHERE cb.city_id=c.id AND b.code='residence' AND cb.level>=1),
 EXISTS(SELECT 1 FROM city other WHERE other.world_id=c.world_id AND other.world_player_id=wp.id AND NOT other.is_capital)
 FROM city c JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id
 JOIN game_world w ON w.id=c.world_id AND w.ruleset_id=wp.ruleset_id
 JOIN cfg_ruleset r ON r.id=w.ruleset_id AND r.code=?
 WHERE c.world_id=? AND c.id=? AND wp.id=? AND c.is_capital AND c.status=1`, MistRuleset, t.World, t.City, member).Scan(&residence, &branch)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrForbidden
	}
	return
}

func (s *GameService) Settlement(ctx context.Context, t TrainingTarget) (SettlementView, error) {
	var view SettlementView
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return view, err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return view, err
	}
	if season, slot, err := nextStrategicSlot(ctx, tx, t.World); err != nil {
		return view, err
	} else if season {
		view.NextStrategicSlot = &slot
	}
	view.Residence, view.HasBranch, err = settlementRequirements(ctx, tx, t, member)
	if err != nil {
		return view, err
	}
	if view.HasBranch {
		if err = tx.QueryRowContext(ctx, "SELECT id FROM city WHERE world_id=? AND world_player_id=? AND NOT is_capital", t.World, member).Scan(&view.BranchID); err != nil {
			return view, err
		}
	}
	view.ServerTime, err = s.businessTime(ctx, tx)
	if err != nil {
		return view, err
	}
	if view.NextStrategicSlot != nil {
		end, err := mistSeasonEnd(ctx, tx, t.World)
		if err != nil {
			return view, err
		}
		view.SeasonClosed = end.Valid && !view.ServerTime.Before(end.Time)
	}
	var e SettlementExpedition
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT s.id,t.x,t.y,s.status,s.arrival_at,s.return_at,COALESCE(s.new_city_id,0),s.return_result
 FROM mist_settlement s JOIN map_tile t ON t.id=s.tile_id AND t.world_id=s.world_id
 WHERE s.world_id=? AND s.city_id=? AND s.world_player_id=? ORDER BY s.id DESC LIMIT 1`, t.World, t.City, member).
		Scan(&e.ID, &e.X, &e.Y, &e.Status, &e.Arrival, &e.Return, &e.NewCity, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &e.Result); err != nil {
			return view, err
		}
	}
	view.Expedition = &e
	return view, nil
}

func settlementPlan(ctx context.Context, tx *sql.Tx, t TrainingTarget, member int64, stock models.MistEconomy, end sql.NullTime, x, y int, at time.Time) (SettlementQuote, int64, models.MistEconomy, error) {
	var q SettlementQuote
	if season, slot, err := nextStrategicSlot(ctx, tx, t.World); err != nil {
		return q, 0, stock, err
	} else if season && slot == 0 {
		return q, 0, stock, ErrStrategicCitiesFull
	}
	residence, branch, err := settlementRequirements(ctx, tx, t, member)
	if err != nil {
		return q, 0, stock, err
	}
	if !residence {
		return q, 0, stock, ErrPrerequisite
	}
	var pending bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mist_settlement WHERE world_id=? AND active_member_id=?)`, t.World, member).Scan(&pending); err != nil {
		return q, 0, stock, err
	}
	if !pending {
		pending, err = siegeOutbound(ctx, tx, t.World, member)
		if err != nil {
			return q, 0, stock, err
		}
	}
	if branch || pending {
		return q, 0, stock, ErrConflict
	}
	hx, hy, err := explorationHome(ctx, tx, t, member)
	if err != nil {
		return q, 0, stock, err
	}
	seconds, err := mistMarchSeconds(hx, hy, x, y, 6000)
	if err != nil {
		return q, 0, stock, err
	}
	tiles, err := mistMapTiles(ctx, tx, t.World, hx, hy)
	if err != nil {
		return q, 0, stock, err
	}
	var seed int64
	if err = tx.QueryRowContext(ctx, "SELECT map_seed FROM game_world WHERE id=?", t.World).Scan(&seed); err != nil {
		return q, 0, stock, err
	}
	camps := placeMistCamps(seed, hx, hy, tiles)
	sites := placeGatherSites(hx, hy, tiles, camps)
	var target int64
	for _, tile := range tiles {
		if tile.X == x && tile.Y == y && settlementTile(tile) {
			target = tile.id
			break
		}
	}
	for _, camp := range camps {
		if camp.tile.id == target {
			return q, 0, stock, ErrSite
		}
	}
	if _, marked := sites[target]; target == 0 || marked {
		return q, 0, stock, ErrSite
	}
	duration := time.Duration(seconds) * time.Second
	q = SettlementQuote{X: x, Y: y, Cost: settlementSupplies(), Departure: at, Arrival: at.Add(duration), Return: at.Add(2 * duration)}
	if err := requireSeasonArrival(ctx, tx, t.World, q.Arrival); err != nil {
		return q, 0, stock, err
	}
	if end.Valid && q.Return.After(end.Time) {
		return q, 0, stock, ErrUnavailable
	}
	settled, err := stock.At(at)
	if err != nil {
		return q, 0, stock, err
	}
	balance := settled.Balance.Array()
	for i, cost := range q.Cost.Array() {
		if balance[i] < cost {
			return q, 0, stock, ErrFunds
		}
		balance[i] -= cost
	}
	q.BalanceAfter = models.GoodsFrom(balance)
	return q, target, settled, nil
}

func (s *GameService) PreviewSettlement(ctx context.Context, t TrainingTarget, x, y int) (SettlementQuote, error) {
	var q SettlementQuote
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return q, err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return q, err
	}
	var w world
	err = tx.QueryRowContext(ctx, `SELECT w.status,w.speed_multiplier,w.start_at,w.end_at,r.code FROM game_world w
 JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE w.id=?`, t.World).Scan(&w.Status, &w.Speed, &w.Start, &w.End, &w.Code)
	if err != nil {
		return q, err
	}
	if w.Code != MistRuleset {
		return q, ErrInvalid
	}
	at, err := s.businessTime(ctx, tx)
	if err != nil {
		return q, err
	}
	at = at.Truncate(time.Second)
	if err = w.commandAt(at); err != nil {
		return q, err
	}
	h, err := head(ctx, tx, t.World, t.City, w.Code)
	if err == nil && !h.Due.After(at) {
		return q, ErrBacklog
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return q, err
	}
	stock, err := models.LoadMist(ctx, tx, t.City)
	if err != nil {
		return q, err
	}
	err = tx.QueryRowContext(ctx, "SELECT wood_rate,clay_rate,iron_rate,crop_rate,warehouse_capacity,granary_capacity FROM city_mist_stock WHERE city_id=?", t.City).
		Scan(&stock.Rate.Wood, &stock.Rate.Clay, &stock.Rate.Iron, &stock.Rate.Crop, &stock.Warehouse, &stock.Granary)
	if err != nil {
		return q, err
	}
	q, _, _, err = settlementPlan(ctx, tx, t, member, stock, w.End, x, y, at)
	return q, err
}

func (s *GameService) StartSettlement(ctx context.Context, t TrainingTarget, request string, x, y int) (SettlementExpedition, error) {
	var out SettlementExpedition
	if t.check() != nil {
		return out, ErrInvalid
	}
	key, err := commandKey(request, struct {
		World, City int64
		X, Y        int
	}{t.World, t.City, x, y})
	if err != nil {
		return out, err
	}
	err = s.mistCommand(ctx, t, key, settlementCommand, &out, func(tx *sql.Tx, w world, at time.Time) (int64, error) {
		source := w.State.Economy
		q, tile, settled, err := settlementPlan(ctx, tx, t, w.State.Member, source, w.End, x, y, at)
		if err != nil {
			return 0, err
		}
		cmd, err := tx.ExecContext(ctx, `INSERT INTO command_request
 (world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result) VALUES(?,?,?,?,?,?,'{}')`, t.World, w.State.Member, key.id, settlementCommand, key.hash, at)
		if err != nil {
			return 0, commandInsertError(err)
		}
		command, err := cmd.LastInsertId()
		if err != nil {
			return 0, err
		}
		cargo, err := json.Marshal(q.Cost)
		if err != nil {
			return 0, err
		}
		row, err := tx.ExecContext(ctx, `INSERT INTO mist_settlement
 (world_id,world_player_id,city_id,tile_id,departed_at,arrival_at,return_at,cargo) VALUES(?,?,?,?,?,?,?,?)`,
			t.World, w.State.Member, t.City, tile, q.Departure, q.Arrival, q.Return, cargo)
		if err != nil {
			return 0, err
		}
		id, err := row.LastInsertId()
		if err != nil {
			return 0, err
		}
		if err = queueSettlementEvent(ctx, tx, t.World, t.City, id, settlementArrivalEvent, 40, q.Arrival); err != nil {
			return 0, err
		}
		if err = models.MistLedger(ctx, tx, t.World, t.City, 1, command, 1, 1, source.Balance, settled.Balance, at); err != nil {
			return 0, err
		}
		if err = models.MistLedger(ctx, tx, t.World, t.City, 1, command, 2, 2, settled.Balance, q.BalanceAfter, at); err != nil {
			return 0, err
		}
		settled.Balance = q.BalanceAfter
		w.State.Economy = settled
		if err = w.State.Save(ctx, tx, t.City, false); err != nil {
			return 0, err
		}
		out = SettlementExpedition{ID: id, X: x, Y: y, Arrival: q.Arrival, Return: q.Return}
		return command, nil
	})
	return out, err
}
