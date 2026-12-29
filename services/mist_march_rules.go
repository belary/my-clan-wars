package services

import (
	"math"
	"sort"
	"time"
)

const mistMarchMapSize = 128

type mistMarchCity struct {
	ID, World, Rule, Player int64
	X, Y                    int
	Active                  bool
}

type mistMarchSource struct {
	City       mistMarchCity
	Faction    string
	RallyLevel int
	Available  int64
	Occupied   bool
}

func (s mistMarchSource) authorized(worldID, playerID int64) bool {
	return playerID > 0 && s.City.Active && s.City.Player == playerID && s.City.World == worldID
}

type mistMarchTerms struct {
	Seconds, Remaining, MaxCarry int64
	Arrival, ExpectedReturn      time.Time
}

// prepareMistMarch evaluates a snapshot. Both preview and acceptance can use
// it. Acceptance still needs to resolve and lock the authoritative rows.
func prepareMistMarch(worldID, playerID int64, source mistMarchSource, target mistMarchCity,
	troop mistTroopDefinition, quantity int64, departure, end time.Time,
) (mistMarchTerms, error) {
	if !source.authorized(worldID, playerID) {
		return mistMarchTerms{}, ErrForbidden
	}
	if target.ID <= 0 || !target.Active || target.Player <= 0 || target.Player == playerID ||
		target.ID == source.City.ID || target.World != worldID || target.Rule != source.City.Rule {
		return mistMarchTerms{}, ErrInvalid
	}
	return prepareMistDeparture(worldID, playerID, source, target.X, target.Y, troop, quantity, departure, end)
}

func prepareMistDeparture(worldID, playerID int64, source mistMarchSource, x, y int,
	troop mistTroopDefinition, quantity int64, departure, end time.Time,
) (mistMarchTerms, error) {
	var out mistMarchTerms
	city := source.City
	if !source.authorized(worldID, playerID) {
		return out, ErrForbidden
	}
	if worldID <= 0 || city.ID <= 0 || city.Rule <= 0 ||
		source.RallyLevel < 1 || source.Occupied || quantity < 1 || quantity > source.Available ||
		!validTrainingCode(troop.Code) || troop.Faction == "" || troop.Faction != source.Faction ||
		troop.Speed <= 0 || int64(troop.Speed) > 9_999_999 || troop.Carry < 0 ||
		troop.Attack <= 0 || int64(troop.Attack) > math.MaxInt64/quantity ||
		troop.Upkeep <= 0 || troop.Upkeep > math.MaxInt64/quantity || troop.Carry > math.MaxInt64/quantity {
		return out, ErrInvalid
	}
	seconds, err := mistMarchSeconds(city.X, city.Y, x, y, int64(troop.Speed)*1000)
	if err != nil {
		return out, err
	}
	departure, end = departure.UTC(), end.UTC()
	last := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	if departure.Year() < 1000 || departure.Nanosecond() != 0 ||
		departure.Unix() > last.Unix()-2*seconds {
		return out, ErrTime
	}
	arrival := departure.Add(time.Duration(seconds) * time.Second)
	returnAt := arrival.Add(time.Duration(seconds) * time.Second)
	if !end.IsZero() && (end.Nanosecond() != 0 || end.Year() < 1000 || end.Year() > 9999 || !returnAt.Before(end)) {
		return out, ErrUnavailable
	}
	return mistMarchTerms{seconds, source.Available - quantity, troop.Carry * quantity, arrival, returnAt}, nil
}

// Speed is in thousandths of a tile per hour, as stored by DECIMAL(10,3).
func mistMarchSeconds(sx, sy, tx, ty int, speedMilli int64) (int64, error) {
	for _, coord := range [...]int{sx, sy, tx, ty} {
		if coord < 0 || coord >= mistMarchMapSize {
			return 0, ErrInvalid
		}
	}
	if speedMilli <= 0 || speedMilli > 9_999_999_999 || sx == tx && sy == ty {
		return 0, ErrInvalid
	}
	const milliSecondsPerHour = int64(3_600_000)
	dx, dy := int64(tx-sx), int64(ty-sy)
	distanceSquared := (dx*dx + dy*dy) * milliSecondsPerHour * milliSecondsPerHour
	// The Manhattan bound keeps each square in int64 even at opposite corners.
	const bound = 2 * (mistMarchMapSize - 1) * int(milliSecondsPerHour)
	need := int64(sort.Search(bound+1, func(i int) bool { return int64(i)*int64(i) >= distanceSquared }))
	return (need + speedMilli - 1) / speedMilli, nil
}
