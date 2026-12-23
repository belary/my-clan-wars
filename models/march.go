package models

import "time"

// ActiveMarch belongs to the home city. Coming into view on a public map
// does not expose these fields.
type ActiveMarch struct {
	ID       int64     `json:"id,string"`
	Troop    int64     `json:"troop_id,string"`
	Code     string    `json:"troop_code"`
	Quantity int64     `json:"quantity,string"`
	Upkeep   int64     `json:"unit_upkeep_per_hour,string"`
	Status   int       `json:"status"`
	Due      time.Time `json:"due_at"`
}
