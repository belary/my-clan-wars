package controllers

import (
	"net/http/httptest"
	"testing"

	"my-clan-wars/services"
)

func TestTrainingPreviewBoundary(t *testing.T) {
	router := InitController(&services.GameService{}, "good", 1)
	const path = "/api/v1/worlds/1/cities/1/training/preview"
	for _, tc := range []struct {
		query, token string
		status       int
	}{
		{"?quantity=1&troop_code=obs_shield", "", 401},
		{"?quantity=1.2&troop_code=obs_shield", "good", 400},
		{"?quantity=1&quantity=2&troop_code=obs_shield", "good", 400},
		{"?quantity=1&troop_code=for_spear&troop_code=obs_shield", "good", 400},
		{"?quantity=21&troop_code=obs_shield", "good", 400},
	} {
		req := httptest.NewRequest("GET", path+tc.query, nil)
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body)
		}
	}
}
