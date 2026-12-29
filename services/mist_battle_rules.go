package services

import (
	"fmt"
	"io/fs"
	"math"
	"math/bits"
	"sort"
	"strconv"
	"time"

	"my-clan-wars/models"
)

const mistBattleVersion = "mist-battle-v1"

type mistWallEffect struct {
	Permille, Flat int64
}

type mistBattleEffects struct {
	Walls [21]mistWallEffect // Level zero contributes nothing.
	Hides [11]int64          // Per-resource protection in micro-units.
}

func prepareMistBattleEffects(dir fs.FS) (mistBattleEffects, error) {
	var out mistBattleEffects
	rows, err := mistBuildingLevels(dir)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		code := row[2]
		if code != "wall" && code != "hide" {
			continue
		}
		level, err := strconv.Atoi(row[3])
		if err != nil || level < 1 {
			return mistBattleEffects{}, fmt.Errorf("invalid battle effect level %s %q", code, row[3])
		}
		if code == "wall" {
			value, err := strconv.ParseInt(row[15], 10, 64)
			percent, percentErr := mistTrainingPermille(row[13])
			if err != nil || percentErr != nil || value <= 0 || level >= len(out.Walls) ||
				row[12] != "防御加成%" || row[14] != "固定防御值" || out.Walls[level].Flat != 0 {
				return mistBattleEffects{}, fmt.Errorf("invalid wall effect at level %d", level)
			}
			out.Walls[level] = mistWallEffect{percent, value}
			continue
		}
		value, err := strconv.ParseInt(row[13], 10, 64)
		if err != nil || value <= 0 || value > math.MaxInt64/models.Unit || level >= len(out.Hides) ||
			row[12] != "单项保护量" || out.Hides[level] != 0 {
			return mistBattleEffects{}, fmt.Errorf("invalid hide effect at level %d", level)
		}
		out.Hides[level] = value * models.Unit
	}
	for level, wall := range out.Walls[1:] {
		if wall.Flat == 0 {
			return mistBattleEffects{}, fmt.Errorf("missing wall effect at level %d", level+1)
		}
	}
	for level, hide := range out.Hides[1:] {
		if hide == 0 {
			return mistBattleEffects{}, fmt.Errorf("missing hide effect at level %d", level+1)
		}
	}
	return out, nil
}

func (e mistBattleEffects) protection(levels []int) (int64, error) {
	var total int64
	for _, level := range levels {
		if level < 0 || level >= len(e.Hides) || e.Hides[level] < 0 || e.Hides[level] > math.MaxInt64-total {
			return 0, ErrInvalid
		}
		total += e.Hides[level]
	}
	return total, nil
}

type mistBattleResult struct {
	Winner                     int // 1 attack, 2 defense, 3 draw
	Attack, Defense            int64
	AttackerLoss, DefenderLoss int64
}

// mulDivNonnegative returns the quotient and remainder of an exact product.
func mulDivNonnegative(a, b, divisor int64) (int64, int64, error) {
	if a < 0 || b < 0 || divisor <= 0 {
		return 0, 0, ErrInvalid
	}
	hi, lo := bits.Mul64(uint64(a), uint64(b))
	if hi >= uint64(divisor) {
		return 0, 0, ErrInvalid
	}
	q, r := bits.Div64(hi, lo, uint64(divisor))
	if q > math.MaxInt64 {
		return 0, 0, ErrInvalid
	}
	return int64(q), int64(r), nil
}

func resolveMistBattle(attackers, attackPerTroop, defenders, defensePerTroop int64, wall mistWallEffect) (mistBattleResult, error) {
	var out mistBattleResult
	if attackers <= 0 || attackPerTroop <= 0 || defenders < 0 || defensePerTroop < 0 ||
		defenders > 0 && defensePerTroop == 0 || wall.Permille < 0 || wall.Permille > 1000 || wall.Flat < 0 {
		return out, ErrInvalid
	}
	attack, _, err := mulDivNonnegative(attackers, attackPerTroop, 1)
	if err != nil {
		return out, err
	}
	defense, _, err := mulDivNonnegative(defenders, defensePerTroop, 1)
	if err != nil {
		return out, err
	}
	defense, _, err = mulDivNonnegative(defense, 1000+wall.Permille, 1000)
	if err != nil || wall.Flat > math.MaxInt64-defense {
		return out, ErrInvalid
	}
	defense += wall.Flat
	out = mistBattleResult{Winner: 3, Attack: attack, Defense: defense, AttackerLoss: attackers, DefenderLoss: defenders}
	switch {
	case attack > defense:
		out.Winner = 1
		out.AttackerLoss, _, err = mulDivNonnegative(attackers, defense, attack)
	case defense > attack:
		out.Winner = 2
		out.DefenderLoss, _, err = mulDivNonnegative(defenders, attack, defense)
	}
	return out, err
}

// Arrival and return verification use the same immutable departure terms.
func (terms marchSnapshot) resolveBattle(attackers, defenders, defense int64, wall mistWallEffect) (mistBattleResult, error) {
	result, err := resolveMistBattle(attackers, int64(terms.Attack), defenders, defense, wall)
	if err != nil || terms.Mode != modeRaid {
		return result, err
	}
	if result.Winner == 1 {
		result.AttackerLoss /= 2
	}
	result.DefenderLoss /= 2
	return result, nil
}

func allocateMistLoot(stock models.Goods, protection, survivors, carry int64) (models.Goods, error) {
	return (marchSnapshot{Carry: carry}).allocateLoot(stock, protection, survivors)
}

func (terms marchSnapshot) allocateLoot(stock models.Goods, protection, survivors int64) (models.Goods, error) {
	if protection < 0 {
		return models.Goods{}, ErrInvalid
	}
	capacity, _, err := mulDivNonnegative(survivors, terms.Carry, 1)
	if err != nil {
		return models.Goods{}, err
	}
	var total int64
	exposed := stock.Array()
	for i, n := range exposed {
		if n < 0 {
			return models.Goods{}, ErrInvalid
		}
		exposed[i] = max(n-protection, 0)
		if terms.Mode == modeRaid {
			exposed[i] /= 2
		}
		if exposed[i] > math.MaxInt64-total {
			return models.Goods{}, ErrInvalid
		}
		total += exposed[i]
	}
	take := min(capacity, total)
	if take == 0 {
		return models.Goods{}, nil
	}
	var loot, remainder [4]int64
	left := take
	for i, n := range exposed {
		loot[i], remainder[i], err = mulDivNonnegative(take, n, total)
		if err != nil {
			return models.Goods{}, err
		}
		left -= loot[i]
	}
	rank := []int{0, 1, 2, 3}
	sort.SliceStable(rank, func(i, j int) bool { return remainder[rank[i]] > remainder[rank[j]] })
	for _, i := range rank {
		if left == 0 {
			break
		}
		if loot[i] < exposed[i] {
			loot[i]++
			left--
		}
	}
	return models.GoodsFrom(loot), nil
}

type mistLootReturn struct {
	Stock              models.MistEconomy
	Received, Overflow models.Goods
}

func returnMistLoot(stock models.MistEconomy, at time.Time, loot models.Goods) (mistLootReturn, error) {
	settled, err := stock.At(at)
	if err != nil {
		return mistLootReturn{}, err
	}
	caps := [4]int64{settled.Warehouse, settled.Warehouse, settled.Warehouse, settled.Granary}
	balances := settled.Balance.Array()
	var received, overflow [4]int64
	for i, n := range loot.Array() {
		if n < 0 {
			return mistLootReturn{}, ErrInvalid
		}
		received[i] = min(n, caps[i]-balances[i])
		overflow[i] = n - received[i]
		balances[i] += received[i]
		if balances[i] == caps[i] {
			settled.Carry[i] = 0
		}
	}
	settled.Balance = models.GoodsFrom(balances)
	return mistLootReturn{settled, models.GoodsFrom(received), models.GoodsFrom(overflow)}, nil
}
