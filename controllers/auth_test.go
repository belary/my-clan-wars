package controllers

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"my-clan-wars/services"
)

func TestDeploymentBoundary(t *testing.T) {
	game := &services.GameService{}
	if r, err := DeploymentAPI(game, ""); err == nil || r != nil {
		t.Fatal("missing registry")
	}
	r := routes(game, func(_ context.Context, token string) (int64, error) {
		switch token {
		case "good":
			return 7, nil
		case "outage":
			return 0, errors.New("secret")
		default:
			return 0, nil
		}
	}, false)
	count := 0
	for _, route := range r.Routes() {
		if strings.HasPrefix(route.Path, "/play") {
			t.Fatal("development asset exposed")
		}
		if !strings.HasPrefix(route.Path, "/api/") {
			continue
		}
		count++
		req := httptest.NewRequest(route.Method, route.Path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 401 || !strings.Contains(w.Body.String(), `"error_code":"unauthorized"`) {
			t.Fatal(route.Path, w.Code)
		}
	}
	if count != 17 {
		t.Fatal(count)
	}
	const payload = `{"name":"test","faction_id":"1"}`
	for _, tc := range []struct {
		token, query, extra, body string
		status                    int
	}{
		{"bad", "", "", "", 401},
		{"good", "", "Authorization", "", 401},
		{"good", "?player_id=3", "", "", 400},
		{"good", "", "X-Player-ID", "", 400},
		{"good", "", "X-World-Player-Id", "", 400},
		{"good", "", "", `{"name":"test","faction_id":"1","player_id":"2"}`, 400},
		{"good", "", "", payload + `{"player_id":"2"}`, 400},
		{"good", "", "", payload + strings.Repeat(" ", 16384), 400},
		{"outage", "", "", "", 503},
	} {
		req := httptest.NewRequest("POST", "/api/v1/worlds/1/join"+tc.query, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		if tc.extra != "" {
			req.Header.Add(tc.extra, "2")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "secret") || (tc.status == 503 && (!strings.Contains(w.Body.String(), `"retryable":true`) || w.Header().Get("Retry-After") != "1")) {
			t.Fatal(tc.status, w.Code, w.Body.String())
		}
	}
}
