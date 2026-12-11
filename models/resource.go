package models

import (
	"fmt"
	"time"
)

const Unit int64 = 1_000_000

// Values are always micro-units. String encoding preserves all BIGINT values in browsers.
type Values struct {
	Wood    int64 `json:"wood,string"`
	Stone   int64 `json:"stone,string"`
	Iron    int64 `json:"iron,string"`
	Food    int64 `json:"food,string"`
	Crystal int64 `json:"crystal,string"`
}

func (v Values) Array() [5]int64   { return [5]int64{v.Wood, v.Stone, v.Iron, v.Food, v.Crystal} }
func ValuesFrom(v [5]int64) Values { return Values{v[0], v[1], v[2], v[3], v[4]} }

type Resources struct {
	Balance    Values    `json:"balance"`
	Rate       Values    `json:"rate_per_second"`
	Warehouse  int64     `json:"warehouse_capacity,string"`
	Granary    int64     `json:"granary_capacity,string"`
	CrystalCap int64     `json:"crystal_capacity,string"`
	SettledAt  time.Time `json:"settled_at"`
}

func Accrue(balance, rate, capacity, seconds int64) (int64, error) {
	if seconds < 0 || balance < 0 || rate < 0 || capacity < 0 || balance > capacity {
		return 0, fmt.Errorf("invalid resource values or time reversal")
	}
	// Compare before multiplying: even an overflowing theoretical production safely saturates.
	room := capacity - balance
	if rate == 0 || seconds == 0 {
		return balance, nil
	}
	if seconds > room/rate {
		return capacity, nil
	}
	return balance + seconds*rate, nil
}

func (r Resources) At(at time.Time) (Resources, error) {
	if at.Before(r.SettledAt) {
		return r, fmt.Errorf("resource time reversal")
	}
	seconds := at.Unix() - r.SettledAt.Unix()
	b, rates := r.Balance.Array(), r.Rate.Array()
	caps := [5]int64{r.Warehouse, r.Warehouse, r.Warehouse, r.Granary, r.CrystalCap}
	for i := range b {
		n, err := Accrue(b[i], rates[i], caps[i], seconds)
		if err != nil {
			return r, err
		}
		b[i] = n
	}
	r.Balance = ValuesFrom(b)
	r.SettledAt = at
	return r, nil
}
