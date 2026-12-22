package services

import (
	"fmt"
	"math"
	"time"

	"my-clan-wars/models"
)

const mistTrainingBatchLimit int64 = 20

// Crop rates are in micro-units per hour. Current and afterBuilding have
// already accounted for population and farm bonuses, before troop upkeep.
type mistTrainingCrop struct {
	Current, AfterBuilding int64
	Upkeep, Reserved       int64
}

func (c mistTrainingCrop) available() (int64, error) {
	if c.Current < 0 || c.AfterBuilding < 0 || c.Upkeep < 0 || c.Reserved < 0 {
		return 0, ErrInvalid
	}
	// Subtract in steps so a corrupt or extreme upkeep cannot wrap the budget.
	free := min(c.Current, c.AfterBuilding) - models.Unit
	if free < c.Upkeep || free-c.Upkeep < c.Reserved {
		return 0, ErrCrop
	}
	return free - c.Upkeep - c.Reserved, nil
}

// A future construction validation still applies its normal building rules.
// The additional constraint applies only while troops exist or are in training.
func (c mistTrainingCrop) checkConstruction() error {
	if c.Upkeep == 0 && c.Reserved == 0 {
		return nil
	}
	_, err := c.available()
	return err
}

func (c mistTrainingCrop) net() (int64, error) {
	if c.Current < 0 || c.Upkeep < 0 || c.Upkeep > c.Current {
		return 0, ErrInvalid
	}
	return c.Current - c.Upkeep, nil
}

type mistTrainingLimit struct {
	Max     int64
	Reasons []string
}

func (l mistTrainingLimit) allows(quantity int64) bool {
	return quantity >= 1 && quantity <= l.Max
}

// Preview and order validation can use the same limit with different snapshots.
// An order must calculate it again with the locked, freshly settled city.
func mistTrainingAvailability(stock models.Goods, crop mistTrainingCrop, troop mistTroopDefinition, occupied bool) (mistTrainingLimit, error) {
	if occupied {
		return mistTrainingLimit{Reasons: []string{"queue_busy"}}, nil
	}
	if troop.Upkeep <= 0 {
		return mistTrainingLimit{}, ErrInvalid
	}
	free, err := crop.available()
	if err != nil && err != ErrCrop {
		return mistTrainingLimit{}, err
	}
	names := [6]string{"batch_limit", "crop_capacity", "wood", "clay", "iron", "crop"}
	limits := [6]int64{mistTrainingBatchLimit, free / troop.Upkeep}
	stocks := stock.Array()
	for i, cost := range troop.Cost.Array() {
		if cost <= 0 || stocks[i] < 0 {
			return mistTrainingLimit{}, ErrInvalid
		}
		limits[i+2] = stocks[i] / cost
	}
	result := mistTrainingLimit{Max: mistTrainingBatchLimit}
	for _, limit := range limits {
		result.Max = min(result.Max, limit)
	}
	for i, limit := range limits {
		if limit == result.Max {
			result.Reasons = append(result.Reasons, names[i])
		}
	}
	return result, nil
}

type mistTrainingTerms struct {
	Cost                         models.Goods
	UnitSeconds, Seconds, Upkeep int64
}

func prepareMistTrainingTerms(troop mistTroopDefinition, permille, quantity int64) (mistTrainingTerms, error) {
	if quantity < 1 || quantity > mistTrainingBatchLimit || troop.BaseSeconds <= 0 || troop.BaseSeconds > math.MaxUint32 ||
		permille < 1 || permille > 1000 || troop.Upkeep <= 0 || troop.Upkeep > math.MaxInt64/quantity {
		return mistTrainingTerms{}, ErrInvalid
	}
	unitSeconds := (troop.BaseSeconds*permille + 999) / 1000
	seconds := unitSeconds * quantity
	if seconds > math.MaxInt64/int64(time.Second) {
		return mistTrainingTerms{}, fmt.Errorf("training duration: %w", ErrInvalid)
	}
	cost := troop.Cost.Array()
	for i, price := range cost {
		if price <= 0 || price > math.MaxInt64/quantity {
			return mistTrainingTerms{}, fmt.Errorf("training cost: %w", ErrInvalid)
		}
		cost[i] = price * quantity
	}
	return mistTrainingTerms{
		Cost: models.GoodsFrom(cost), UnitSeconds: unitSeconds,
		Seconds: seconds, Upkeep: troop.Upkeep * quantity,
	}, nil
}
