package citystate

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"my-clan-wars/models"
)

// The state is a private, immutable snapshot of a locked stock row or of
// the transaction's successful transition. SQL remains the authority for
// scalars and detail rows, even if every raw projection field matches.
type projectionMemory struct {
	state State
	raw   [5][]byte
	valid [5]bool
}

func copyValue[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func cloneState(s State) State {
	s.Buildings = slices.Clone(s.Buildings)
	s.Garrison = slices.Clone(s.Garrison)
	s.Active = copyValue(s.Active)
	s.Training = copyValue(s.Training)
	s.March = models.Marches(s.March.All())
	return s
}

func equalValue[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// DecodeWithMemory reuses independently matched fields. A change of
// read_rev alone is insufficient to prove a cache hit. Exact SQL bytes
// (including NULL) and identity are checked on every read.
func (r *Record) DecodeWithMemory(m *Memory) error {
	if m == nil {
		return r.Decode()
	}
	m.bind(r.State)
	raw := [5][]byte{r.sites, r.order, r.training, r.garrison, r.march}
	if len(raw[0]) > 16384 || len(raw[1]) > 1024 || len(raw[2]) > 1024 || len(raw[3]) > 2048 || len(raw[4]) > 4096 {
		m.projection = nil
		return r.Decode()
	}
	old := m.projection
	match := func(i int) bool {
		return old != nil && old.valid[i] && (raw[i] == nil) == (old.raw[i] == nil) && bytes.Equal(raw[i], old.raw[i])
	}
	if match(0) {
		r.Buildings = slices.Clone(old.state.Buildings)
	} else if err := json.Unmarshal(raw[0], &r.Buildings); err != nil {
		return err
	}
	if match(1) {
		r.Active = copyValue(old.state.Active)
	} else if raw[1] != nil {
		r.Active = new(models.Order)
		if err := json.Unmarshal(raw[1], r.Active); err != nil {
			return err
		}
	}
	if match(2) {
		r.Training = copyValue(old.state.Training)
	} else if raw[2] != nil {
		if err := json.Unmarshal(raw[2], &r.Training); err != nil || r.Training == nil {
			return errors.New("invalid training projection")
		}
	}
	if match(3) {
		r.Garrison = slices.Clone(old.state.Garrison)
	} else if raw[3] != nil {
		if err := json.Unmarshal(raw[3], &r.Garrison); err != nil || r.Garrison == nil {
			return errors.New("invalid garrison projection")
		}
		if len(r.Garrison) == 0 {
			r.Garrison = nil
		}
	}
	if match(4) {
		r.March = models.Marches(old.state.March.All())
	} else if raw[4] != nil {
		if err := json.Unmarshal(raw[4], &r.March); err != nil || r.March == nil {
			return errors.New("invalid march projection")
		}
	}
	if err := r.Validate(); err != nil {
		return err
	}
	next := &projectionMemory{state: cloneState(r.State)}
	for i := range raw {
		next.valid[i] = true
		if match(i) {
			next.raw[i] = old.raw[i]
		} else {
			next.raw[i] = bytes.Clone(raw[i])
		}
	}
	m.projection = next
	return nil
}

// DropProjection leaves independently checked static material in place.
func (m *Memory) DropProjection() {
	if m != nil {
		m.projection = nil
	}
}

// RememberBattle stages the computed post-battle state. Only fields whose
// SQL representation remained unchanged retain their exact input keys.
// Changed fields must be read and decoded again, independent of read_rev.
// The actor publishes this private Memory only after the pair commits.
func (m *Memory) RememberBattle(s State) {
	if m == nil || m.projection == nil {
		return
	}
	old := m.projection
	next := *old
	next.state = cloneState(s)
	if !slices.Equal(s.Buildings, old.state.Buildings) {
		next.valid[0] = false
	}
	if !equalValue(s.Active, old.state.Active) {
		next.valid[1] = false
	}
	if !equalValue(s.Training, old.state.Training) {
		next.valid[2] = false
	}
	if !slices.Equal(s.Garrison, old.state.Garrison) {
		next.valid[3] = false
	}
	if !reflect.DeepEqual(s.March, old.state.March) {
		next.valid[4] = false
	}
	m.projection = &next
}
