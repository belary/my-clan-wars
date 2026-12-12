package worker

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"testing"
	"time"

	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
	"my-clan-wars/settings"
)

// Use the production relay and consumer without Tick or HTTP catch-up, so
// the only way to complete the order is a real broker delivery.
func TestPulsarDelayedCity(t *testing.T) {
	addr := os.Getenv("SLG_TEST_PULSAR_URL")
	if addr == "" {
		t.Skip("SLG_TEST_PULSAR_URL unset")
	}
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "pulsar" || !net.ParseIP(u.Hostname()).IsLoopback() || u.User != nil || u.Path != "" || u.Port() == "" {
		t.Fatal("test broker must be a local Pulsar endpoint")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	game, err := services.New(testdb.Open(t))
	if err != nil {
		t.Fatal(err)
	}
	if err = settings.MigrateMist(ctx, game.DB, "../migrations"); err != nil {
		t.Fatal(err)
	}
	game.Now = func() time.Time { return time.Now().Add(-145 * time.Second) }
	world, err := game.CreateMistWorld(ctx, "broker", 42, os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := game.CreateDevPlayer(ctx, "broker-player")
	if err != nil {
		t.Fatal(err)
	}
	var fid int64
	if err = game.DB.QueryRow("SELECT MIN(id) FROM cfg_faction").Scan(&fid); err != nil {
		t.Fatal(err)
	}
	city, err := game.JoinMist(ctx, world, pid, fid, "test")
	if err != nil {
		t.Fatal(err)
	}
	order, err := game.Build(ctx, world, pid, city.CityID, services.SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, "broker")
	if err != nil {
		t.Fatal(err)
	}
	game.Now = time.Now
	cfg := config.Config{PulsarURL: addr, PulsarTopic: fmt.Sprintf("persistent://public/default/slg-test-%d", time.Now().UnixNano())}
	done := make(chan error, 1)
	go func() { done <- connect(ctx, game, cfg) }()
	joined := false
	defer func() {
		cancel()
		if joined {
			return
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("worker shutdown timeout")
		}
	}()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("missing delayed delivery")
		case err := <-done:
			joined = true
			t.Fatalf("connection stopped: %v", err)
		case <-ticker.C:
			var published, completed bool
			if err = game.DB.QueryRow("SELECT published_at IS NOT NULL,status=1 FROM world_event WHERE subject_id=?", order.ID).Scan(&published, &completed); err != nil {
				t.Fatal(err)
			}
			if !completed {
				continue
			}
			if !published || time.Now().Before(order.FinishAt) {
				t.Fatal("unexpected completion")
			}
			after, err := game.City(ctx, world, pid, city.CityID)
			if err != nil || after.Buildings[1].Level != 1 || after.Orders[0].Status != 1 {
				t.Fatal(after, err)
			}
			t.Log("broker completion lag", time.Since(order.FinishAt))
			return
		}
	}
}
