package services

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

const (
	marketCreateCommand = 12
	marketCancelCommand = 13
	marketAcceptCommand = 14
)

var ErrMarketOfferClosed = errors.New("market offer is closed")

type MarketOfferInput struct {
	GiveType   int    `json:"give_type"`
	GiveAmount int64  `json:"give_amount"`
	WantType   int    `json:"want_type"`
	WantAmount int64  `json:"want_amount"`
	Request    string `json:"request_id"`
}

type MarketOffer struct {
	ID                 int64     `json:"id,string"`
	SellerCity         int64     `json:"seller_city_id,string"`
	Name               string    `json:"seller_city_name"`
	X                  int       `json:"x"`
	Y                  int       `json:"y"`
	GiveType           int       `json:"give_type"`
	GiveAmount         int64     `json:"give_amount"`
	WantType           int       `json:"want_type"`
	WantAmount         int64     `json:"want_amount"`
	Reserved           int       `json:"reserved_merchants"`
	Status             int       `json:"status"`
	Created            time.Time `json:"created_at"`
	Short              bool      `json:"short_on_goods,omitempty"`
	member, occupation int64
}

type MarketTradeQuote struct {
	Offer   MarketOffer `json:"offer"`
	Seller  MarketQuote `json:"seller"`
	Buyer   MarketQuote `json:"buyer"`
	Version string      `json:"version"`
}

type MarketOfferAction struct {
	Request string `json:"request_id"`
	Version string `json:"version,omitempty"`
}

func marketResource(city int64, kind int, amount int64) (MarketShipment, error) {
	req := MarketShipment{Target: city}
	switch kind {
	case 1:
		req.Wood = amount
	case 6:
		req.Clay = amount
	case 3:
		req.Iron = amount
	case 4:
		req.Crop = amount
	default:
		return req, ErrInvalid
	}
	_, _, err := req.goods()
	return req, err
}

func (s *GameService) CreateMarketOffer(ctx context.Context, t TrainingTarget, input MarketOfferInput) (MarketReceipt, error) {
	var out MarketReceipt
	if t.check() != nil || !validRequestID(input.Request) || input.GiveType == input.WantType {
		return out, ErrInvalid
	}
	give, err := marketResource(0, input.GiveType, input.GiveAmount)
	if err != nil {
		return out, err
	}
	if _, err := marketResource(0, input.WantType, input.WantAmount); err != nil {
		return out, err
	}
	key, err := commandKey(input.Request, struct {
		City  int64
		Input MarketOfferInput
	}{t.City, input})
	if err != nil {
		return out, err
	}
	err = s.mistCommand(ctx, t, key, marketCreateCommand, &out, func(tx *sql.Tx, w world, at time.Time) (int64, error) {
		if w.Code != MistRuleset {
			return 0, ErrForbidden
		}
		a, err := loadMarketCity(ctx, tx, t.World, t.City)
		if err != nil {
			return 0, err
		}
		if err := marketProtection(ctx, tx, t.World, at, t.City); err != nil {
			return 0, err
		}
		status, err := marketStatus(ctx, tx, a)
		if err != nil {
			return 0, err
		}
		if status.Level == 0 {
			return 0, ErrMarketRequired
		}
		needed := (input.GiveAmount + status.Capacity - 1) / status.Capacity
		if needed > int64(status.Available) {
			return 0, ErrMarketMerchants
		}
		stock, err := w.State.Economy.At(at)
		if err != nil {
			return 0, err
		}
		goods, _, err := give.goods()
		if err != nil {
			return 0, err
		}
		for i, n := range goods.Array() {
			if n > stock.Balance.Array()[i] {
				return 0, ErrFunds
			}
		}
		cmd, err := insertMarketCommand(ctx, tx, t.World, a.Member, key, marketCreateCommand, at)
		if err != nil {
			return 0, err
		}
		row, err := tx.ExecContext(ctx, `INSERT INTO mist_market_offer(world_id,seller_city_id,seller_member_id,seller_occupation,
 give_type,give_amount,want_type,want_amount,reserved_merchants,created_at,create_command_id)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, t.World, t.City, a.Member, a.Occupation, input.GiveType, input.GiveAmount*models.Unit,
			input.WantType, input.WantAmount*models.Unit, needed, at, cmd)
		if err != nil {
			return 0, err
		}
		out.Offer, err = row.LastInsertId()
		return cmd, err
	})
	return out, err
}

func (s *GameService) CancelMarketOffer(ctx context.Context, t TrainingTarget, id int64, input MarketOfferAction) (MarketReceipt, error) {
	var out MarketReceipt
	if t.check() != nil || id <= 0 || !validRequestID(input.Request) {
		return out, ErrInvalid
	}
	key, err := commandKey(input.Request, struct{ City, Offer int64 }{t.City, id})
	if err != nil {
		return out, err
	}
	err = s.mistCommand(ctx, t, key, marketCancelCommand, &out, func(tx *sql.Tx, w world, at time.Time) (int64, error) {
		offer, err := loadMarketOffer(ctx, tx, t.World, id, true)
		if err != nil {
			return 0, err
		}
		if offer.SellerCity != t.City || offer.member != w.State.Member {
			return 0, ErrForbidden
		}
		if offer.Status != 0 {
			return 0, ErrMarketOfferClosed
		}
		err = siegeWriteOne(ctx, tx, `UPDATE mist_market_offer SET status=2,closed_at=?,close_reason='cancelled' WHERE id=? AND status=0`, at, id)
		out.Offer = id
		return 0, err
	})
	return out, err
}

const marketOfferSelect = `SELECT o.id,o.seller_city_id,c.name,t.x,t.y,o.give_type,o.give_amount DIV 1000000,
 o.want_type,o.want_amount DIV 1000000,o.reserved_merchants,o.status,o.created_at,o.seller_member_id,o.seller_occupation
 FROM mist_market_offer o JOIN city c ON c.id=o.seller_city_id AND c.world_id=o.world_id
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=o.world_id WHERE o.world_id=?`

func (o *MarketOffer) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&o.ID, &o.SellerCity, &o.Name, &o.X, &o.Y, &o.GiveType, &o.GiveAmount, &o.WantType, &o.WantAmount,
		&o.Reserved, &o.Status, &o.Created, &o.member, &o.occupation)
}

func loadMarketOffer(ctx context.Context, tx *sql.Tx, world, id int64, lock bool) (MarketOffer, error) {
	var o MarketOffer
	query := marketOfferSelect + " AND o.id=?"
	if lock {
		query += " FOR UPDATE OF o"
	}
	err := o.scan(tx.QueryRowContext(ctx, query, world, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrMarketOfferClosed
	}
	return o, err
}

func (s *GameService) MarketOffers(ctx context.Context, t TrainingTarget, mine bool, before int64, resource int) ([]MarketOffer, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	city, err := marketRead(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	query := marketOfferSelect + " AND o.status=0 AND (?=0 OR o.id<?) AND (?=0 OR o.want_type=?) AND c.status=1"
	args := []any{t.World, before, before, resource, resource}
	if mine {
		query += " AND o.seller_city_id=? AND o.seller_member_id=?"
		args = append(args, t.City, city.Member)
	} else {
		query += " AND o.seller_member_id<>?"
		args = append(args, city.Member)
	}
	var stock [4]int64
	if mine {
		b, err := marketStock(ctx, tx, t.City)
		if err != nil {
			return nil, err
		}
		now, err := s.businessTime(ctx, tx)
		if err != nil {
			return nil, err
		}
		b, err = b.At(now.Truncate(time.Second))
		if err != nil {
			return nil, err
		}
		stock = b.Balance.Array()
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY o.id DESC LIMIT 20", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MarketOffer{}
	for rows.Next() {
		var o MarketOffer
		if err := o.scan(rows); err != nil {
			return nil, err
		}
		if mine {
			req, err := marketResource(0, o.GiveType, o.GiveAmount)
			if err != nil {
				return nil, err
			}
			goods, _, err := req.goods()
			if err != nil {
				return nil, err
			}
			for i, n := range goods.Array() {
				o.Short = o.Short || n > stock[i]
			}
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func tradeQuote(ctx context.Context, tx *sql.Tx, offer MarketOffer, buyer, seller marketCity, buyerStock, sellerStock citystate.State, at time.Time, end sql.NullTime) (MarketTradeQuote, error) {
	var out MarketTradeQuote
	if offer.Status != 0 || seller.Member != offer.member || seller.Occupation != offer.occupation {
		return out, ErrMarketOfferClosed
	}
	if buyer.Member == seller.Member || buyer.Rule != seller.Rule {
		return out, ErrForbidden
	}
	if err := marketProtection(ctx, tx, buyer.World, at, buyer.ID, seller.ID); err != nil {
		return out, err
	}
	give, err := marketResource(buyer.ID, offer.GiveType, offer.GiveAmount)
	if err != nil {
		return out, err
	}
	want, err := marketResource(seller.ID, offer.WantType, offer.WantAmount)
	if err != nil {
		return out, err
	}
	sell, err := marketQuote(ctx, tx, seller, buyer, give, sellerStock.Economy, at, end, offer.Reserved)
	if errors.Is(err, ErrFunds) || errors.Is(err, ErrMarketMerchants) || errors.Is(err, ErrMarketRequired) {
		return out, ErrUnavailable
	}
	if err != nil {
		return out, err
	}
	buy, err := marketQuote(ctx, tx, buyer, seller, want, buyerStock.Economy, at, end, 0)
	if err != nil {
		return out, err
	}
	key, err := commandKey("", struct {
		Offer         int64
		Seller, Buyer string
	}{offer.ID, sell.Version, buy.Version})
	if err != nil {
		return out, err
	}
	return MarketTradeQuote{offer, sell, buy, key.hash}, nil
}

func (s *GameService) PreviewMarketTrade(ctx context.Context, t TrainingTarget, id int64) (MarketTradeQuote, error) {
	var out MarketTradeQuote
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	buyer, err := marketRead(ctx, tx, t)
	if err != nil {
		return out, err
	}
	offer, err := loadMarketOffer(ctx, tx, t.World, id, false)
	if err != nil {
		return out, err
	}
	seller, err := loadMarketCity(ctx, tx, t.World, offer.SellerCity)
	if err != nil {
		return out, err
	}
	need, err := marketStock(ctx, tx, buyer.ID)
	if err != nil {
		return out, err
	}
	give, err := marketStock(ctx, tx, seller.ID)
	if err != nil {
		return out, err
	}
	var end sql.NullTime
	if err := tx.QueryRowContext(ctx, "SELECT end_at FROM game_world WHERE id=?", t.World).Scan(&end); err != nil {
		return out, err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return out, err
	}
	return tradeQuote(ctx, tx, offer, buyer, seller, citystate.State{Economy: need}, citystate.State{Economy: give}, now.Truncate(time.Second), end)
}

func (s *GameService) AcceptMarketOffer(ctx context.Context, t TrainingTarget, id int64, input MarketOfferAction) (MarketReceipt, error) {
	var out MarketReceipt
	if t.check() != nil || id <= 0 || !validRequestID(input.Request) || input.Version == "" {
		return out, ErrInvalid
	}
	key, err := commandKey(input.Request, struct {
		City, Offer int64
		Version     string
	}{t.City, id, input.Version})
	if err != nil {
		return out, err
	}
	var peer int64
	err = s.DB.QueryRowContext(ctx, "SELECT seller_city_id FROM mist_market_offer WHERE world_id=? AND id=?", t.World, id).Scan(&peer)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrMarketOfferClosed
	}
	if err != nil {
		return out, err
	}
	if peer == t.City {
		return out, ErrForbidden
	}
	err = s.marketPairWrite(ctx, t, peer, key, marketAcceptCommand, &out, func(ctx context.Context, tx *sql.Tx, w world, buyer, seller marketCity, buy, sell *citystate.State, at time.Time, cmd int64) error {
		offer, err := loadMarketOffer(ctx, tx, t.World, id, true)
		if err != nil {
			return err
		}
		q, err := tradeQuote(ctx, tx, offer, buyer, seller, *buy, *sell, at, w.End)
		if err != nil {
			return err
		}
		if input.Version != q.Version {
			return ErrConflict
		}
		if err := siegeWriteOne(ctx, tx, `UPDATE mist_market_offer SET status=1,accept_command_id=?,closed_at=?,buyer_city_id=?,buyer_member_id=?
   WHERE id=? AND status=0`, cmd, at, buyer.ID, buyer.Member, id); err != nil {
			return err
		}
		a, err := sendCaravan(ctx, tx, cmd, 1, id, seller, buyer, sell, q.Seller)
		if err != nil {
			return err
		}
		b, err := sendCaravan(ctx, tx, cmd, 2, id, buyer, seller, buy, q.Buyer)
		if err != nil {
			return err
		}
		out = MarketReceipt{Offer: id, Caravans: []MarketCaravan{a, b}}
		return nil
	})
	return out, err
}
