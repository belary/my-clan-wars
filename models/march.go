package models

import (
	"slices"
	"time"
)

// ActiveMarch belongs to the home city. Coming into view on a public map
// does not expose these fields.
type ActiveMarch struct {
	Troops   []GarrisonTroop `json:"troops,omitempty"`
	Scout    bool            `json:"scout,omitempty"`
	ID       int64           `json:"id,string"`
	Troop    int64           `json:"troop_id,string"`
	Code     string          `json:"troop_code"`
	Quantity int64           `json:"quantity,string"`
	Upkeep   int64           `json:"unit_upkeep_per_hour,string"`
	Status   int             `json:"status"`
	Due      time.Time       `json:"due_at"`
}

// MarchGroup keeps the original first row at the root so v18 snapshots and
// single-march clients still decode. Rows are ordered by march ID.
type MarchGroup struct {
	ActiveMarch
	Others []ActiveMarch `json:"others,omitempty"`
}

func (g *MarchGroup) All() []ActiveMarch {
	if g == nil {
		return nil
	}
	return append([]ActiveMarch{g.ActiveMarch}, g.Others...)
}

func Marches(rows []ActiveMarch) *MarchGroup {
	if len(rows) == 0 {
		return nil
	}
	var others []ActiveMarch
	if len(rows) > 1 {
		others = slices.Clone(rows[1:])
	}
	return &MarchGroup{rows[0], others}
}

func (g *MarchGroup) Find(id int64) *ActiveMarch {
	if g == nil {
		return nil
	}
	if g.ID == id {
		return &g.ActiveMarch
	}
	for i := range g.Others {
		if g.Others[i].ID == id {
			return &g.Others[i]
		}
	}
	return nil
}

func (g *MarchGroup) AfterArrival(id, survivors int64, due time.Time, troops ...GarrisonTroop) *MarchGroup {
	rows := g.All()
	for i := range rows {
		if rows[i].ID != id {
			continue
		}
		if survivors == 0 {
			return Marches(slices.Delete(rows, i, i+1))
		}
		rows[i].Status, rows[i].Quantity, rows[i].Due = 1, survivors, due
		rows[i].Troops = troops
		break
	}
	return Marches(rows)
}
