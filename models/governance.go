package models

import (
	"database/sql"
	"errors"
	"math"
	"time"
)

const (
	GovernanceNone     = "none"
	GovernanceCommerce = "commerce"
	GovernanceMilitary = "military"
	GovernanceWait     = time.Hour
)

type Governance struct {
	Mode      string
	Effective sql.NullTime
	Version   int64
}

type GovernanceOption struct {
	Mode   string `json:"mode"`
	Name   string `json:"name"`
	Effect string `json:"effect"`
}

type GovernanceView struct {
	Mode      string             `json:"mode"`
	Version   int64              `json:"version,string"`
	Effective *time.Time         `json:"effective_at"`
	Available *time.Time         `json:"switch_available_at"`
	Options   []GovernanceOption `json:"options"`
}

var governanceOptions = [...]GovernanceOption{
	{GovernanceCommerce, "商业", "木材、黏土、铁自然产量 +10%"},
	{GovernanceMilitary, "军事", "新接训练耗时约 −10%"},
}

func SelectableGovernance(mode string) bool {
	for _, option := range governanceOptions {
		if mode == option.Mode {
			return true
		}
	}
	return false
}

func (g Governance) Valid() bool {
	if g.Mode == "" || g.Mode == GovernanceNone {
		return g.Version == 0 && !g.Effective.Valid
	}
	return SelectableGovernance(g.Mode) && g.Version > 0 && g.Effective.Valid
}

func (g Governance) AvailableAt() time.Time {
	if !g.Effective.Valid {
		return time.Time{}
	}
	return g.Effective.Time.Add(GovernanceWait)
}

func (g Governance) View() *GovernanceView {
	v := &GovernanceView{Mode: g.Mode, Version: g.Version, Options: append([]GovernanceOption(nil), governanceOptions[:]...)}
	if v.Mode == "" {
		v.Mode = GovernanceNone
	}
	if g.Effective.Valid {
		available := g.AvailableAt()
		v.Effective, v.Available = &g.Effective.Time, &available
	}
	return v
}

// ApplyProduction receives freshly derived building rates.
func (g Governance) ApplyProduction(r *MistEconomy) error {
	if g.Mode != GovernanceCommerce {
		return nil
	}
	rates := r.Rate.Array()
	for i := range rates[:3] {
		if rates[i] < 0 || rates[i] > math.MaxInt64-rates[i]/10 {
			return errors.New("invalid governance production rate")
		}
		rates[i] += rates[i] / 10
	}
	r.Rate = GoodsFrom(rates)
	return nil
}

func (g Governance) TrainingPermille(facility int64) int64 {
	if g.Mode == GovernanceMilitary && facility >= 1 && facility <= 1000 {
		return (facility*9 + 9) / 10
	}
	return facility
}
