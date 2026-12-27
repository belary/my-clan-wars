package citystate

import (
	"context"
	"database/sql"
	"slices"

	"my-clan-wars/models"
)

// Each group has an independent authority generation. The cache is populated
// only from successful authority reads (or a proven empty-city read). It is
// not populated from the untrusted JSON projection.
type assetGeneration struct{ garrison, orders, march, catalog uint64 }
type assetSnapshot struct {
	garrison []models.GarrisonTroop
	training *models.TrainingOrder
	active   *models.Order
	// Only absence of an active march is cached. A live march's target, request,
	// troop details and event relationship are independently verified.
	marchEmpty                             bool
	garrisonValid, ordersValid, marchValid bool
}

func (m *Memory) PrepareAssets(garrison, orders, march, catalog uint64) {
	if m == nil {
		return
	}
	g := assetGeneration{garrison, orders, march, catalog}
	if m.assets != nil {
		a := *m.assets
		if m.assetGen.garrison != garrison || m.assetGen.catalog != catalog {
			a.garrisonValid = false
		}
		if m.assetGen.orders != orders || m.assetGen.catalog != catalog {
			a.ordersValid = false
		}
		if m.assetGen.march != march {
			a.marchValid = false
		}
		m.assets = &a
	}
	m.assetGen = g
}
func (m *Memory) assetEnabled() bool {
	return m != nil && m.assetGen.garrison != 0 && m.assetGen.orders != 0 && m.assetGen.march != 0 && m.assetGen.catalog != 0
}
func (m *Memory) warmAssets() bool {
	return m.assetEnabled() && m.assets != nil && m.assets.garrisonValid && m.assets.ordersValid && m.assets.marchValid && m.assets.marchEmpty
}
func (m *Memory) rememberAssets(s State) {
	if !m.assetEnabled() {
		return
	}
	m.assets = &assetSnapshot{
		garrison: slices.Clone(s.Garrison), training: copyValue(s.Training), active: copyValue(s.Active),
		marchEmpty: s.March == nil, garrisonValid: true, ordersValid: true, marchValid: true,
	}
}
func (m *Memory) deriveBattleAssets(ctx context.Context, tx *sql.Tx, city int64, s *State) error {
	if m != nil && m.assets != nil && m.assets.garrisonValid {
		s.Garrison = slices.Clone(m.assets.garrison)
	} else if err := s.deriveGarrison(ctx, tx, city); err != nil {
		return err
	}
	if m != nil && m.assets != nil && m.assets.ordersValid {
		s.Training = copyValue(m.assets.training)
		s.Active = copyValue(m.assets.active)
	} else {
		if err := s.deriveTrainingOrder(ctx, tx, city); err != nil {
			return err
		}
		var err error
		if s.Active, err = ActiveOrder(ctx, tx, s.World, city); err != nil {
			return err
		}
	}
	if m == nil || m.assets == nil || !m.assets.marchValid || !m.assets.marchEmpty {
		if err := s.deriveMarch(ctx, tx, city); err != nil {
			return err
		}
	}
	return nil
}

// Battle changes at most one garrison row and one source march row. These
// are exactly the DML statements that advance their generations, while the
// two version rows are exclusively locked. Never predict another writer.
func (m *Memory) RememberBattleAssets(s State, garrisonChanged, marchChanged bool) {
	if !m.assetEnabled() {
		return
	}
	if garrisonChanged {
		m.assetGen.garrison++
	}
	if marchChanged {
		m.assetGen.march++
	}
	m.rememberAssets(s)
}
