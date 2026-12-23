package baseline

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/services"
)

func TestTrainingRolloutNodes(t *testing.T) {
	bin := buildTrainingBinary(t)
	d := trainingDataset(t, 1)
	ctx, actor := t.Context(), d.cities[0]
	must(t, d.game.SetTrainingIntake(ctx, d.world, false))
	a := trainingNode(t, d, bin, "api")
	path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, actor.city)
	var options services.TrainingOptions
	a.check(t, path+"/training/options", "", 200, &options)
	if options.Enabled || len(options.Options) != 1 {
		t.Fatal(options)
	}
	must(t, d.game.SetTrainingIntake(ctx, d.world, true))
	body := nodeTrainingBody(t, d, 0, "rollout-restart", 3)
	first := trainingHTTP(t, a.api, "POST", path+"/training", body)
	if first.Code != 200 {
		t.Fatal(first)
	}
	must(t, d.game.SetTrainingIntake(ctx, d.world, false))
	a.kill()
	a = trainingNode(t, d, bin, "api")
	replayed := trainingHTTP(t, a.api, "POST", path+"/training", body)
	if replayed.Code != 200 || replayed.Data != first.Data {
		t.Fatal(replayed, first)
	}
	var changed map[string]any
	must(t, json.Unmarshal([]byte(body), &changed))
	changed["request_id"] = "closed-new-request"
	raw, err := json.Marshal(changed)
	must(t, err)
	rejected := trainingHTTP(t, a.api, "POST", path+"/training", string(raw))
	if rejected.Code != 409 || rejected.ErrorCode != "training_disabled" {
		t.Fatal(rejected)
	}
	a.check(t, path+"/training/options", "", 200, &options)
	if options.Enabled {
		t.Fatal(options)
	}
	worker := trainingNode(t, d, bin, "worker")
	wake := func(receipt services.TrainingReceipt) {
		t.Helper()
		var id int64
		must(t, d.game.DB.QueryRow("SELECT id FROM world_event WHERE subject_id=? AND event_type=2", receipt.Order.ID).Scan(&id))
		eventually(t, 5*time.Second, func() bool { return !time.Now().Before(receipt.Order.Finish) })
		worker.set(t, "wake-probe", fmt.Sprintf(`{"world_id":"%d","city_id":"%d","event_id":"%d"}`, d.world, actor.city, id))
	}
	wake(first.Data)
	var city models.City
	a.check(t, path, "", 200, &city)
	if len(city.Garrison) != 1 || city.Garrison[0].Quantity != 3 || city.Economy.Rate.Crop != 4000000 {
		t.Fatal(city)
	}
	old := trainingHTTP(t, a.api, "GET", path+"/training/result?request_id=rollout-restart", "")
	if old.Code != 200 || old.Data != first.Data {
		t.Fatal(old)
	}
	must(t, d.game.SetTrainingIntake(ctx, d.world, true))
	a.check(t, path+"/training/options", "", 200, &options)
	if !options.Enabled {
		t.Fatal(options)
	}
	body = nodeTrainingBody(t, d, 0, "rollout-reopened", 1)
	second := trainingHTTP(t, a.api, "POST", path+"/training", body)
	if second.Code != 200 {
		t.Fatal(second)
	}
	must(t, d.game.SetTrainingIntake(ctx, d.world, false))
	wake(second.Data)
	a.check(t, path, "", 200, &city)
	if city.Garrison[0].Quantity != 4 || city.Economy.Rate.Crop != 3000000 || city.ActiveTraining != nil {
		t.Fatal(city)
	}
	checkTrainingDetails(t, d, actor.city)
	t.Log("intake shutdown, real API restart, durable receipt replay, natural completions and reopening passed")
}
