package services

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"my-clan-wars/models"
)

const maxMarketGoods = 6000

var (
	ErrMarketRequired  = errors.New("market required")
	ErrMarketMerchants = errors.New("insufficient merchants")
	ErrMarketProtected = errors.New("market transfer under beginner protection")
)

type MarketStatus struct {
	Level     int   `json:"level"`
	Reserved  int   `json:"reserved"`
	Outbound  int   `json:"outbound"`
	Returning int   `json:"returning"`
	Available int   `json:"available"`
	Capacity  int64 `json:"merchant_capacity"`
	Speed     int64 `json:"tiles_per_hour"`
}

type MarketShipment struct {
	Target int64 `json:"target_city_id,string"`
	Wood   int64 `json:"wood"`
	Clay   int64 `json:"clay"`
	Iron   int64 `json:"iron"`
	Crop   int64 `json:"crop"`
}

func (m MarketShipment) goods() (models.Goods, int64, error) {
	amounts := [4]int64{m.Wood, m.Clay, m.Iron, m.Crop}
	var total int64
	for i, n := range amounts {
		if n < 0 || n > maxMarketGoods {
			return models.Goods{}, 0, ErrInvalid
		}
		total += n
		amounts[i] *= models.Unit
	}
	if total == 0 || total > maxMarketGoods {
		return models.Goods{}, 0, ErrInvalid
	}
	return models.GoodsFrom(amounts), total, nil
}

type MarketQuote struct {
	ExpectedReceived *models.Goods `json:"expected_received,omitempty"`
	ExpectedOverflow *models.Goods `json:"expected_overflow,omitempty"`
	MarketShipment
	Merchants int       `json:"merchants"`
	Available int       `json:"available"`
	Capacity  int64     `json:"capacity"`
	Speed     int64     `json:"tiles_per_hour"`
	Distance  float64   `json:"distance"`
	Departure time.Time `json:"departed_at"`
	Arrival   time.Time `json:"arrival_at"`
	Return    time.Time `json:"return_at"`
	Version   string    `json:"version"`
}

type marketCity struct {
	mistMarchCity
	Member, Occupation int64
	Faction, Name      string
}

func loadMarketCity(ctx context.Context, tx *sql.Tx, world, id int64) (marketCity, error) {
	var city marketCity
	err := tx.QueryRowContext(ctx, `SELECT c.id,c.world_id,wp.ruleset_id,wp.player_id,t.x,t.y,
 c.status=1 AND wp.status=1 AND p.status=1,c.world_player_id,c.occupation_report_id,f.code,c.name
 FROM city c JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id
 JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id
 JOIN player p ON p.id=wp.player_id JOIN cfg_faction f ON f.id=wp.faction_id AND f.ruleset_id=wp.ruleset_id
 WHERE c.world_id=? AND c.id=?`, world, id).Scan(&city.ID, &city.World, &city.Rule, &city.Player, &city.X, &city.Y, &city.Active, &city.Member, &city.Occupation, &city.Faction, &city.Name)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !city.Active {
		return city, ErrMarchTarget
	}
	return city, err
}

func marketStatus(ctx context.Context, tx *sql.Tx, city marketCity) (MarketStatus, error) {
	status := MarketStatus{Capacity: 300, Speed: 12}
	if city.Faction == "forest" {
		status.Capacity, status.Speed = 250, 15
	}
	err := tx.QueryRowContext(ctx, `SELECT
 COALESCE((SELECT MAX(cb.level) FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id
 WHERE cb.city_id=? AND b.ruleset_id=? AND b.code='market'),0),
 COALESCE((SELECT SUM(reserved_merchants) FROM mist_market_offer WHERE world_id=? AND seller_city_id=? AND status=0),0),
 COALESCE((SELECT SUM(merchant_count) FROM mist_caravan WHERE world_id=? AND source_city_id=? AND status=0),0),
 COALESCE((SELECT SUM(merchant_count) FROM mist_caravan WHERE world_id=? AND source_city_id=? AND status=1),0)`,
		city.ID, city.Rule, city.World, city.ID, city.World, city.ID, city.World, city.ID).
		Scan(&status.Level, &status.Reserved, &status.Outbound, &status.Returning)
	status.Available = status.Level - status.Reserved - status.Outbound - status.Returning
	if err == nil && status.Available < 0 {
		return status, ErrMarketMerchants
	}
	return status, err
}

func marketProtection(ctx context.Context, tx *sql.Tx, world int64, at time.Time, cities ...int64) error {
	for _, id := range cities {
		var protected bool
		err := tx.QueryRowContext(ctx, "SELECT "+protectedCapital, at.Add(-24*time.Hour), world, id).Scan(&protected)
		if err != nil {
			return err
		}
		if protected {
			return ErrMarketProtected
		}
	}
	return nil
}

func marketTransferAllowed(ctx context.Context, tx *sql.Tx, a, b marketCity, at time.Time) error {
	if a.ID == b.ID || a.World != b.World || a.Rule != b.Rule {
		return ErrInvalid
	}
	if a.Member == b.Member {
		return nil
	}
	var allied bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM alliance_member a
 JOIN alliance_member b ON b.world_id=a.world_id AND b.alliance_id=a.alliance_id
 JOIN alliance t ON t.id=a.alliance_id AND t.world_id=a.world_id AND t.status=1
 WHERE a.world_id=? AND a.world_player_id=? AND b.world_player_id=?)`, a.World, a.Member, b.Member).Scan(&allied)
	if err != nil {
		return err
	}
	if !allied {
		return ErrForbidden
	}
	return marketProtection(ctx, tx, a.World, at, a.ID, b.ID)
}

func marketQuote(ctx context.Context, tx *sql.Tx, a, b marketCity, req MarketShipment, stock models.MistEconomy, at time.Time, end sql.NullTime, reserved int) (MarketQuote, error) {
	var q MarketQuote
	goods, total, err := req.goods()
	if err != nil {
		return q, err
	}
	status, err := marketStatus(ctx, tx, a)
	if err != nil {
		return q, err
	}
	if status.Level == 0 {
		return q, ErrMarketRequired
	}
	needed := int((total + status.Capacity - 1) / status.Capacity)
	available := status.Available
	if reserved > 0 {
		available = reserved
	}
	if needed > available {
		return q, ErrMarketMerchants
	}
	stock, err = stock.At(at)
	if err != nil {
		return q, err
	}
	for i, n := range goods.Array() {
		if n > stock.Balance.Array()[i] {
			return q, ErrFunds
		}
	}
	seconds, err := mistMarchSeconds(a.X, a.Y, b.X, b.Y, status.Speed*1000)
	if err != nil {
		return q, err
	}
	duration := time.Duration(seconds) * time.Second
	key, err := commandKey("", struct {
		Request                                                                              MarketShipment
		World, Source, Sender, Receiver, SourceOccupation, TargetOccupation, Capacity, Speed int64
	}{req, a.World, a.ID, a.Member, b.Member, a.Occupation, b.Occupation, status.Capacity, status.Speed})
	if err != nil {
		return q, err
	}
	q = MarketQuote{MarketShipment: req, Merchants: needed, Available: available, Capacity: int64(needed) * status.Capacity, Speed: status.Speed,
		Distance: math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y)), Departure: at, Arrival: at.Add(duration), Return: at.Add(2 * duration), Version: key.hash}
	if end.Valid && q.Return.After(end.Time) {
		return MarketQuote{}, ErrUnavailable
	}
	return q, nil
}

func marketRead(ctx context.Context, tx *sql.Tx, t TrainingTarget) (marketCity, error) {
	if _, _, err := authorize(ctx, tx, t.World, t.Player, t.City); err != nil {
		return marketCity{}, err
	}
	a, err := loadMarketCity(ctx, tx, t.World, t.City)
	if err != nil {
		return a, err
	}
	var code string
	err = tx.QueryRowContext(ctx, "SELECT code FROM cfg_ruleset WHERE id=? AND status=1", a.Rule).Scan(&code)
	if err == nil && code != MistRuleset {
		return a, ErrForbidden
	}
	return a, err
}

func (s *GameService) Market(ctx context.Context, t TrainingTarget) (MarketStatus, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return MarketStatus{}, err
	}
	defer tx.Rollback()
	a, err := marketRead(ctx, tx, t)
	if err != nil {
		return MarketStatus{}, err
	}
	return marketStatus(ctx, tx, a)
}

func (s *GameService) PreviewMarket(ctx context.Context, t TrainingTarget, req MarketShipment) (MarketQuote, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return MarketQuote{}, err
	}
	defer tx.Rollback()
	a, err := marketRead(ctx, tx, t)
	if err != nil {
		return MarketQuote{}, err
	}
	if req.Target <= 0 {
		return MarketQuote{}, ErrInvalid
	}
	b, err := loadMarketCity(ctx, tx, t.World, req.Target)
	if err != nil {
		return MarketQuote{}, err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return MarketQuote{}, err
	}
	at := now.Truncate(time.Second)
	if err := marketTransferAllowed(ctx, tx, a, b, at); err != nil {
		return MarketQuote{}, err
	}
	stock, err := marketStock(ctx, tx, a.ID)
	if err != nil {
		return MarketQuote{}, err
	}
	var end sql.NullTime
	if err := tx.QueryRowContext(ctx, "SELECT end_at FROM game_world WHERE id=?", t.World).Scan(&end); err != nil {
		return MarketQuote{}, err
	}
	q, err := marketQuote(ctx, tx, a, b, req, stock, at, end, 0)
	if err != nil || a.Member != b.Member {
		return q, err
	}
	destination, err := marketStock(ctx, tx, b.ID)
	if err != nil {
		return q, err
	}
	goods, _, err := req.goods()
	if err != nil {
		return q, err
	}
	result, err := returnMistLoot(destination, q.Arrival, goods)
	if err != nil {
		return q, err
	}
	q.ExpectedReceived = &result.Received
	q.ExpectedOverflow = &result.Overflow
	return q, nil
}

func marketStock(ctx context.Context, tx *sql.Tx, city int64) (models.MistEconomy, error) {
	stock, err := models.LoadMist(ctx, tx, city)
	if err == nil {
		err = tx.QueryRowContext(ctx, "SELECT wood_rate,clay_rate,iron_rate,crop_rate,warehouse_capacity,granary_capacity FROM city_mist_stock WHERE city_id=?", city).
			Scan(&stock.Rate.Wood, &stock.Rate.Clay, &stock.Rate.Iron, &stock.Rate.Crop, &stock.Warehouse, &stock.Granary)
	}
	return stock, err
}
