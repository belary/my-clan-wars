package models

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Goods struct {
	Wood int64 `json:"wood,string"`
	Clay int64 `json:"clay,string"`
	Iron int64 `json:"iron,string"`
	Crop int64 `json:"crop,string"`
}

func (v Goods) Array() [4]int64  { return [4]int64{v.Wood, v.Clay, v.Iron, v.Crop} }
func GoodsFrom(a [4]int64) Goods { return Goods{a[0], a[1], a[2], a[3]} }

type MistEconomy struct {
	Balance    Goods     `json:"balance"`
	Rate       Goods     `json:"rate_per_hour"`
	Population int64     `json:"population"`
	BaseCrop   int64     `json:"base_crop_per_hour,string"`
	Warehouse  int64     `json:"warehouse_capacity,string"`
	Granary    int64     `json:"granary_capacity,string"`
	SettledAt  time.Time `json:"settled_at"`
	Carry      [4]int64  `json:"-"`
}

// A site contributes its current totals, never the sum of all its levels.
type Site struct {
	Building
	Population int64
	Value      int64
}

func (r MistEconomy) WithSites(sites []Site) (MistEconomy, error) {
	var base, bonus [4]int64
	r.Population, r.Warehouse, r.Granary = 0, 0, 0
	if len(sites) > 40 {
		return r, fmt.Errorf("too many sites")
	}
	for _, s := range sites {
		if s.Population < 0 || s.Population > 100 || s.Value < 0 || s.Value > 80000 {
			return r, fmt.Errorf("invalid site effect")
		}
		r.Population += s.Population
		switch s.Code {
		case "wood":
			base[0] += s.Value
		case "clay":
			base[1] += s.Value
		case "iron":
			base[2] += s.Value
		case "crop":
			base[3] += s.Value
		case "sawmill":
			bonus[0] += s.Value
		case "brickworks":
			bonus[1] += s.Value
		case "foundry":
			bonus[2] += s.Value
		case "mill", "bakery":
			bonus[3] += s.Value
		case "warehouse":
			r.Warehouse += s.Value * Unit
		case "granary":
			r.Granary += s.Value * Unit
		}
	}
	r.BaseCrop = base[3] * Unit
	for i := range base {
		if bonus[i] > 50 {
			return r, fmt.Errorf("invalid bonus")
		}
		base[i] = base[i] * (100 + bonus[i]) * (Unit / 100)
	}
	base[3] -= r.Population * Unit
	r.Rate = GoodsFrom(base)
	return r, nil
}

// At preserves fractional micro-units when commands split an hour. Saturating
// before multiplication avoids overflow and discards carry at the cap.
func (r MistEconomy) At(at time.Time) (MistEconomy, error) {
	seconds := at.Unix() - r.SettledAt.Unix()
	if seconds < 0 || at.Nanosecond() != 0 {
		return r, fmt.Errorf("invalid mist settlement time")
	}
	b, rate := r.Balance.Array(), r.Rate.Array()
	caps := [4]int64{r.Warehouse, r.Warehouse, r.Warehouse, r.Granary}
	for i, n := range b {
		if n < 0 || n > caps[i] || caps[i] > 40*80000*Unit || rate[i] < 0 || r.Carry[i] < 0 || r.Carry[i] >= 3600 {
			return r, fmt.Errorf("invalid mist stock or rate")
		}
		room := (caps[i]-n)*3600 - r.Carry[i]
		if room <= 0 || rate[i] > 0 && seconds > (room-1)/rate[i] {
			b[i], r.Carry[i] = caps[i], 0
		} else {
			gain := seconds*rate[i] + r.Carry[i]
			b[i] += gain / 3600
			r.Carry[i] = gain % 3600
		}
	}
	r.Balance = GoodsFrom(b)
	r.SettledAt = at
	return r, nil
}

func LoadMist(ctx context.Context, tx *sql.Tx, city int64) (MistEconomy, error) {
	var r MistEconomy
	err := tx.QueryRowContext(ctx, `SELECT wood,clay,iron,crop,wood_carry,clay_carry,iron_carry,crop_carry,settled_at FROM city_mist_stock WHERE city_id=?`, city).Scan(&r.Balance.Wood, &r.Balance.Clay, &r.Balance.Iron, &r.Balance.Crop, &r.Carry[0], &r.Carry[1], &r.Carry[2], &r.Carry[3], &r.SettledAt)
	return r, err
}

func SaveMist(ctx context.Context, tx *sql.Tx, city int64, r MistEconomy) error {
	_, err := tx.ExecContext(ctx, `UPDATE city_mist_stock SET wood=?,clay=?,iron=?,crop=?,wood_carry=?,clay_carry=?,iron_carry=?,crop_carry=?,settled_at=? WHERE city_id=?`, r.Balance.Wood, r.Balance.Clay, r.Balance.Iron, r.Balance.Crop, r.Carry[0], r.Carry[1], r.Carry[2], r.Carry[3], r.SettledAt, city)
	return err
}

func MistLedger(ctx context.Context, tx *sql.Tx, world, city int64, sourceType int, sourceID int64, line, reason int, before, after Goods, at time.Time) error {
	b, a := before.Array(), after.Array()
	return ledger(ctx, tx, world, city, sourceType, sourceID, line, reason, b[:], a[:], []int{1, 6, 3, 4}, at)
}
