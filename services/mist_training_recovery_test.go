package services

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestMySQLTrainingFaultsAndBarriers(t *testing.T) {
	f, target := readyTraining(t)
	db, ctx := f.s.DB, t.Context()
	_, batch := orderTroops(t, f, target, "obs_shield", "recover", 3)
	wake := trainingWake(t, f, batch)
	f.clock.Store(batch.Order.Finish.Unix())
	before := f.city(t)
	for _, table := range []string{"city_troop", "game_order", "world_event", "city_mist_stock"} {
		t.Run(table, func(t *testing.T) {
			verb := "UPDATE"
			if table == "city_troop" {
				verb = "INSERT"
			}
			exec(t, db, "CREATE TRIGGER training_complete_fail BEFORE "+verb+" ON "+table+" FOR EACH ROW SIGNAL SQLSTATE 'HY000' SET MYSQL_ERRNO=1205,MESSAGE_TEXT='training completion rollback'")
			err := f.s.HandleWake(ctx, wake)
			exec(t, db, "DROP TRIGGER training_complete_fail")
			if !Transient(err) || !reflect.DeepEqual(before, f.city(t)) ||
				scalar(t, db, "SELECT COUNT(*) FROM city_troop WHERE city_id=?", target.City) != 0 ||
				scalar(t, db, "SELECT retry_count FROM world_event WHERE id=?", wake.Event) != 0 {
				t.Fatal("failed completion was partly committed", err)
			}
		})
	}
	exec(t, db, "UPDATE world_event SET retry_after=? WHERE id=?", f.s.now().Add(time.Second), wake.Event)
	if err := f.s.HandleWake(ctx, wake); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE world_event SET retry_after=NULL,status=2 WHERE id=?", wake.Event)
	if _, err := f.s.ProcessOne(ctx, f.world); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE world_event SET status=0 WHERE id=?", wake.Event)
	f.s.MaxCatchup = 0
	if err := f.s.HandleWake(ctx, wake); !errors.Is(err, ErrBacklog) {
		t.Fatal(err)
	}
	f.s.MaxCatchup = 64
	// A real world-scoped head remains a barrier for the city.
	exec(t, db, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority)
 VALUES(?,0,1,1,900000,?,10)`, f.world, batch.Order.Finish)
	global := scalar(t, db, "SELECT id FROM world_event WHERE world_id=? AND subject_id=900000", f.world)
	if err := f.s.HandleWake(ctx, wake); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	exec(t, db, "DELETE FROM world_event WHERE id=?", global)
	if !reflect.DeepEqual(before, f.city(t)) {
		t.Fatal("barriers changed business state")
	}
	// Two independent scanners and reads compete on the same due queue.
	other := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
	var group sync.WaitGroup
	failures := make(chan error, 3)
	for _, service := range []*GameService{f.s, other} {
		group.Add(1)
		go func() { defer group.Done(); failures <- NewScanner(service, 64, 64, 2).Cities(ctx) }()
	}
	group.Add(1)
	go func() {
		defer group.Done()
		for range 4 {
			if _, err := other.City(ctx, target.World, target.Player, target.City); err != nil {
				failures <- err
				return
			}
		}
		failures <- nil
	}()
	group.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	if scalar(t, db, "SELECT quantity FROM city_troop WHERE city_id=?", target.City) != 3 {
		t.Fatal("scan double-issued")
	}
	compareTrainingProjection(t, f, target)
	_, successor := orderTroops(t, f, target, "obs_shield", "after-recovery", 1)
	f.clock.Store(successor.Order.Finish.Unix())
	if err := other.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT quantity FROM city_troop WHERE city_id=?", target.City) != 3 {
		t.Fatal("old wake drove successor")
	}
}
