package services

import (
	"container/list"
	"context"
	"errors"
	"sync"

	"my-clan-wars/internal/citystate"
)

// The caller executes its own turn. Enqueuing a pair under one mutex gives
// all overlapping mailboxes the same order. No turn owns a database lock
// while waiting. The mutex never covers SQL or gameplay computation.
type cityActors struct {
	mu     sync.Mutex
	cities map[QueueID]*cityActor
	idle   list.List
}
type cityActor struct {
	key    QueueID
	queue  []*actorTurn
	idle   *list.Element
	memory citystate.Memory
	fence  fenceTicket
}
type actorTurn struct {
	owner     *cityActors
	actors    []*cityActor
	ready     chan struct{}
	started   bool
	readOnly  bool
	candidate [2]citystate.Memory
	tickets   []fenceTicket
}

const maxCityActors = 2048
const maxMailbox = 64

func (s *GameService) enterCities(ctx context.Context, world, city, peer int64) (*actorTurn, error) {
	if !s.CityActors || city == 0 {
		return nil, nil
	}
	// A queued scan is not an in-flight transaction. Do not use drain
	// grace to start a turn that was still waiting for another city.
	var stop <-chan struct{}
	if parent, ok := ctx.Value(intakeKey{}).(context.Context); ok {
		stop = parent.Done()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a := &s.actors
	keys := []QueueID{{world, city}}
	if peer != 0 && peer != city {
		keys = append(keys, QueueID{world, peer})
	}
	turn := &actorTurn{owner: a, ready: make(chan struct{})}
	a.mu.Lock()
	if a.cities == nil {
		a.cities = make(map[QueueID]*cityActor)
	}
	needed := 0
	for _, key := range keys {
		v := a.cities[key]
		if v == nil || len(v.queue) == 0 {
			needed++
		} else if len(v.queue) >= maxMailbox {
			a.mu.Unlock()
			return nil, ErrBacklog
		}
	}
	if len(a.cities)-a.idle.Len()+needed > maxCityActors {
		a.mu.Unlock()
		return nil, ErrBacklog
	}
	for _, key := range keys {
		v := a.cities[key]
		if v == nil {
			v = &cityActor{key: key}
			a.cities[key] = v
		}
		if v.idle != nil {
			a.idle.Remove(v.idle)
			v.idle = nil
		}
		v.queue = append(v.queue, turn)
		turn.actors = append(turn.actors, v)
	}
	for len(a.cities) > maxCityActors {
		v := a.idle.Remove(a.idle.Front()).(*cityActor)
		delete(a.cities, v.key)
	}
	turn.tryStart()
	a.mu.Unlock()
	select {
	case <-turn.ready:
		if ctx.Err() == nil && !IntakeStopped(ctx) {
			if visit, _ := ctx.Value(scanVisitKey{}).(*scanVisit); visit != nil && visit.admit != nil {
				if err := visit.admit(); err != nil {
					turn.finish(false)
					return nil, err
				}
			}
			if err := s.acquireActorFences(ctx, turn); err != nil {
				if len(turn.actors) == 2 && errors.Is(err, ErrActorBusy) {
					s.releaseActorTickets(ctx, turn)
				}
				turn.finish(false)
				return nil, err
			}
			if IntakeStopped(ctx) || ctx.Err() != nil {
				s.releaseActorTickets(ctx, turn)
				turn.finish(false)
				return nil, context.Canceled
			}
			if visit, _ := ctx.Value(scanVisitKey{}).(*scanVisit); visit != nil && visit.admit != nil {
				if err := visit.admit(); err != nil {
					s.releaseActorTickets(ctx, turn)
					turn.finish(false)
					return nil, err
				}
			}
			return turn, nil
		}
	case <-stop:
	case <-ctx.Done():
	}
	turn.finish(false)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, context.Canceled
}

// Caller holds owner.mu. The active turn stays at the front until every
// transaction resource is closed, including on cancellation or unknown commit.
func (t *actorTurn) tryStart() {
	if t.started {
		return
	}
	for _, a := range t.actors {
		if a.queue[0] != t {
			return
		}
	}
	t.started = true
	for i, a := range t.actors {
		t.candidate[i] = a.memory
	}
	close(t.ready)
}

func (t *actorTurn) finish(committed bool) {
	if t == nil {
		return
	}
	r := t.owner
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, a := range t.actors {
		if t.started && len(t.actors) == 1 && !t.readOnly {
			a.memory.DropProjection()
		}
		if t.started && len(t.actors) == 2 {
			if committed {
				a.memory = t.candidate[i]
			} else {
				a.memory = citystate.Memory{}
			}
		}
		for j, item := range a.queue {
			if item == t {
				copy(a.queue[j:], a.queue[j+1:])
				a.queue[len(a.queue)-1] = nil
				a.queue = a.queue[:len(a.queue)-1]
				break
			}
		}
		if len(a.queue) == 0 {
			a.idle = r.idle.PushBack(a)
		}
	}
	for _, a := range t.actors {
		if len(a.queue) > 0 {
			a.queue[0].tryStart()
		}
	}
}
func (t *actorTurn) setReadOnly(v bool) {
	if t != nil {
		t.readOnly = v
	}
}
func (t *actorTurn) memory(city int64) *citystate.Memory {
	if t != nil {
		for i, a := range t.actors {
			if a.key.City == city {
				return &t.candidate[i]
			}
		}
	}
	return nil
}
