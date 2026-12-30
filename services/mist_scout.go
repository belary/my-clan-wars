package services

import (
	"time"

	"my-clan-wars/models"
)

const (
	scoutMarchType  = 3
	scoutReportType = 3
	scoutSuccess    = 4
)

// ScoutIntel is the immutable, private view. Never put an exact player stock
// or troop count in this payload, even temporarily.
type ScoutIntel struct {
	Name        string        `json:"name"`
	X           int           `json:"x"`
	Y           int           `json:"y"`
	ReturnAt    time.Time     `json:"return_at"`
	CampCode    string        `json:"camp_code,omitempty"`
	ReadyAt     time.Time     `json:"ready_at,omitzero"`
	Guard       string        `json:"guard,omitempty"`
	GuardType   string        `json:"guard_type,omitempty"`
	Quantity    int64         `json:"quantity,string,omitempty"`
	Defense     int64         `json:"defense,string,omitempty"`
	Recommended int           `json:"recommended,omitempty"`
	Stock       *models.Goods `json:"stock,omitempty"`
	Garrison    string        `json:"garrison,omitempty"`
	Resources   []string      `json:"resources,omitempty"`
}

func scoutIntel(m marchAuthority) ScoutIntel {
	return ScoutIntel{Name: m.Name, X: m.X, Y: m.Y, ReturnAt: m.Arrival.Add(time.Duration(m.Terms.Seconds) * time.Second)}
}

func campIntel(m marchAuthority, ready time.Time) ScoutIntel {
	out := scoutIntel(m)
	c := m.Terms.Camp
	out.Name, out.CampCode = c.Name, c.Code
	if ready.After(m.Arrival) {
		out.ReadyAt = ready
		return out
	}
	out.Guard, out.Quantity, out.Defense = c.Guard, c.Quantity, c.Quantity*c.Defense
	if m.Terms.Formula == mistBattleCountersVersion {
		out.GuardType = "standard"
		if c.Code == "bandit" {
			out.GuardType = "loose"
		}
	}
	out.Recommended, out.Stock = c.Recommended, &c.Loot
	return out
}

func cityIntel(m marchAuthority, n int64, stock models.Goods, hidden int64) ScoutIntel {
	out := scoutIntel(m)
	switch {
	case n == 0:
		out.Garrison = "无人"
	case n <= 5:
		out.Garrison = "少量"
	case n <= 20:
		out.Garrison = "中等"
	default:
		out.Garrison = "大量"
	}
	for _, v := range stock.Array() {
		band := "无"
		switch units := (v - hidden) / models.Unit; {
		case units >= 500:
			band = "充足"
		case units >= 100:
			band = "中等"
		case units > 0:
			band = "少量"
		}
		out.Resources = append(out.Resources, band)
	}
	return out
}
