package services

import (
	"math/big"
	"my-clan-wars/models"
	"sort"
)

type weightedBattleLog struct {
	mistBattleResult
	Inf        int64 `json:"attack_inf,string"`
	Cav        int64 `json:"attack_cav,string"`
	DefInf     int64 `json:"def_inf_x2,string"`
	DefCav     int64 `json:"def_cav_x2,string"`
	BeforeWall int64 `json:"before_wall,string"`
}

func (terms marchSnapshot) resolveWeighted(attackers, defenders int64, dual [2]int64, wall mistWallEffect) (mistBattleResult, weightedBattleLog, error) {
	var log weightedBattleLog
	totals, err := totalMarchTroops(terms.Troops)
	if err != nil {
		return log.mistBattleResult, log, err
	}
	attack, err := mistMarchSum(totals.Inf, totals.Cav)
	if err != nil || attack == 0 || totals.Quantity != attackers || dual[0] < 0 || dual[1] < 0 {
		return log.mistBattleResult, log, ErrInvalid
	}
	// Defense is stored in half points. Round the combined fraction once.
	var numerator, second, denominator big.Int
	numerator.Mul(big.NewInt(dual[0]), big.NewInt(totals.Inf))
	second.Mul(big.NewInt(dual[1]), big.NewInt(totals.Cav))
	numerator.Add(&numerator, &second)
	denominator.Lsh(big.NewInt(attack), 1)
	numerator.Quo(&numerator, &denominator)
	if !numerator.IsInt64() {
		return log.mistBattleResult, log, ErrInvalid
	}
	before := numerator.Int64()
	result, err := terms.resolveModePower(attackers, attack, defenders, before, wall)
	return result, weightedBattleLog{result, totals.Inf, totals.Cav, dual[0], dual[1], before}, err
}

// Callers provide groups in troop ID order. The input is never reordered.
func splitMistLosses(loss, total int64, sizes []int64) ([]int64, error) {
	if loss < 0 || loss > total {
		return nil, ErrInvalid
	}
	order := make([]int, len(sizes))
	remainders := make([]int64, len(sizes))
	losses := make([]int64, len(sizes))
	remaining := loss
	for i, n := range sizes {
		part, rem, err := mulDivNonnegative(loss, n, total)
		if err != nil {
			return nil, err
		}
		losses[i], remainders[i], order[i] = part, rem, i
		remaining -= part
	}
	if remaining < 0 || remaining > int64(len(order)) {
		return nil, ErrInvalid
	}
	sort.SliceStable(order, func(i, j int) bool { return remainders[order[i]] > remainders[order[j]] })
	for _, i := range order[:remaining] {
		losses[i]++
	}
	return losses, nil
}

type battleAttackerTroop struct {
	Troop    int64  `json:"troop_id,string"`
	Code     string `json:"troop_code"`
	Quantity int64  `json:"quantity,string"`
	Loss     int64  `json:"loss,string"`
	Survived int64  `json:"survived,string"`
}

func (m marchAuthority) attackerBattleTroops(loss int64) ([]battleAttackerTroop, error) {
	if len(m.Rows) == 0 {
		return nil, nil
	}
	sizes := make([]int64, len(m.Rows))
	for i, row := range m.Rows {
		sizes[i] = row.Initial
	}
	losses, err := splitMistLosses(loss, m.Initial, sizes)
	if err != nil {
		return nil, err
	}
	out := make([]battleAttackerTroop, len(m.Rows))
	for i, row := range m.Rows {
		out[i] = battleAttackerTroop{row.Troop, row.Code, row.Initial, losses[i], row.Initial - losses[i]}
	}
	return out, nil
}

func (m marchAuthority) battleCarry(survivors int64) (int64, error) {
	if len(m.Rows) == 0 {
		total, _, err := mulDivNonnegative(survivors, m.Terms.Carry, 1)
		return total, err
	}
	var capacity int64
	for i, row := range m.Rows {
		part, _, err := mulDivNonnegative(row.Live, m.Terms.Troops[i].Carry, 1)
		if err != nil {
			return 0, err
		}
		capacity, err = mistMarchSum(capacity, part)
		if err != nil {
			return 0, err
		}
	}
	return capacity, nil
}

func (m marchAuthority) allocateBattleLoot(stock models.Goods, protection, survivors int64) (models.Goods, error) {
	capacity, err := m.battleCarry(survivors)
	if err != nil {
		return models.Goods{}, err
	}
	return m.Terms.allocateLootCapacity(stock, protection, capacity)
}

func (m marchAuthority) prepareBattleSurvivors(loss int64) ([]battleAttackerTroop, error) {
	groups, err := m.attackerBattleTroops(loss)
	if err != nil {
		return nil, err
	}
	for i, g := range groups {
		m.Rows[i].Live = g.Survived
	}
	return groups, nil
}

func sumDefenseV3(groups []battleDefenderTroop) ([2]int64, error) {
	var dual [2]int64
	for _, g := range groups {
		inf, cav := mistDefenseV3(g.Troop.Code)
		if inf == 0 || g.DefInf != inf || g.DefCav != cav || g.Defense != inf/2 {
			return dual, ErrInvalid
		}
		for i, power := range [2]int64{g.DefInf, g.DefCav} {
			amount, _, err := mulDivNonnegative(g.Troop.Quantity, power, 1)
			if err != nil {
				return dual, err
			}
			dual[i], err = mistMarchSum(dual[i], amount)
			if err != nil {
				return dual, err
			}
		}
	}
	return dual, nil
}
