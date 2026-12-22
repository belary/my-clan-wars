package models

import "time"

type TrainingOrder struct {
	ID       int64     `json:"id,string"`
	Troop    int64     `json:"troop_type_id,string"`
	Code     string    `json:"troop_code"`
	Quantity int64     `json:"quantity,string"`
	Start    time.Time `json:"start_at"`
	Finish   time.Time `json:"finish_at"`
	Reserved int64     `json:"reserved_per_hour,string"`
}

type GarrisonTroop struct {
	Troop    int64  `json:"troop_type_id,string"`
	Code     string `json:"troop_code"`
	Quantity int64  `json:"quantity,string"`
	Upkeep   int64  `json:"unit_upkeep_per_hour,string"`
}

type TrainingSnapshot struct {
	Version     int       `json:"version"`
	Rules       time.Time `json:"ruleset_published_at"`
	Facility    int64     `json:"training_building_type_id,string"`
	Level       int       `json:"facility_level"`
	Permille    int64     `json:"train_permille"`
	UnitSeconds int64     `json:"unit_seconds"`
	Upkeep      int64     `json:"upkeep_per_hour,string"`
}
