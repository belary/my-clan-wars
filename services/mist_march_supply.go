package services

import (
	"fmt"
	"math"

	"my-clan-wars/models"
)

type mistMarchForces struct {
	Garrison, Outbound, Returning int64
}

func (f mistMarchForces) live() (int64, error) {
	return mistMarchSum(f.Garrison, f.Outbound, f.Returning)
}

// The existing food budget can be used by both construction and training.
// Only troops at home are available to defend or depart.
func (f mistMarchForces) crop(current, afterBuilding, perTroop, reserved int64) (mistTrainingCrop, error) {
	live, err := f.live()
	if err != nil || current < 0 || afterBuilding < 0 || perTroop <= 0 || reserved < 0 || live > math.MaxInt64/perTroop {
		return mistTrainingCrop{}, ErrInvalid
	}
	return mistTrainingCrop{Current: current, AfterBuilding: afterBuilding, Upkeep: live * perTroop, Reserved: reserved}, nil
}

// Rows are grouped by world, home city and troop, or by march, before these
// checks. The production and loot fields contain actual credited quantities.
type mistMarchTroopAudit struct {
	Initial, Trained, AttackLoss, DefenseLoss int64
	Forces                                    mistMarchForces
}

func (a mistMarchTroopAudit) check() error {
	return checkMistMarchTotal("city troops", []int64{a.Initial, a.Trained},
		[]int64{a.Forces.Garrison, a.Forces.Outbound, a.Forces.Returning, a.AttackLoss, a.DefenseLoss})
}

type mistMarchAudit struct {
	Sent, InTransit, Lost, Returned int64
}

func (a mistMarchAudit) check() error {
	return checkMistMarchTotal("march troops", []int64{a.Sent}, []int64{a.InTransit, a.Lost, a.Returned})
}

func checkMistMarchTraining(accepted, finished, pending int64) error {
	return checkMistMarchTotal("training troops", []int64{accepted}, []int64{finished, pending})
}

type mistMarchLootAudit struct {
	Taken, Traveling, Received, Overflow models.Goods
}

func (a mistMarchLootAudit) check() error {
	taken, traveling, received, overflow := a.Taken.Array(), a.Traveling.Array(), a.Received.Array(), a.Overflow.Array()
	for i, name := range [...]string{"wood", "clay", "iron", "crop"} {
		if err := checkMistMarchTotal(name+" loot", []int64{taken[i]}, []int64{traveling[i], received[i], overflow[i]}); err != nil {
			return err
		}
	}
	return nil
}

type mistMarchStockAudit struct {
	Initial, Produced, Received, Final, Spent, Taken models.Goods
}

func (a mistMarchStockAudit) check() error {
	initial, produced, received := a.Initial.Array(), a.Produced.Array(), a.Received.Array()
	final, spent, taken := a.Final.Array(), a.Spent.Array(), a.Taken.Array()
	for i, name := range [...]string{"wood", "clay", "iron", "crop"} {
		if err := checkMistMarchTotal(name+" stock", []int64{initial[i], produced[i], received[i]}, []int64{final[i], spent[i], taken[i]}); err != nil {
			return err
		}
	}
	return nil
}

func checkMistMarchTotal(label string, sources, destinations []int64) error {
	a, err := mistMarchSum(sources...)
	if err != nil {
		return fmt.Errorf("%s sources: %w", label, err)
	}
	b, err := mistMarchSum(destinations...)
	if err != nil {
		return fmt.Errorf("%s destinations: %w", label, err)
	}
	if a != b {
		return fmt.Errorf("%s: sources %d differ from destinations %d", label, a, b)
	}
	return nil
}

func mistMarchSum(values ...int64) (int64, error) {
	var total int64
	for _, n := range values {
		if n < 0 || n > math.MaxInt64-total {
			return 0, ErrInvalid
		}
		total += n
	}
	return total, nil
}
