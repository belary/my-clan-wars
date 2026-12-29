package controllers

import (
	"net/http/httptest"
	"strings"
	"testing"

	"my-clan-wars/services"
)

func TestMarchRequestBoundary(t *testing.T) {
	r := InitController(&services.GameService{}, "march-test", 1)
	const path = "/api/v1/worlds/1/cities/1/marches"
	const body = `{"x":0,"y":1,"target_city_id":"2","troop_code":"obs_shield","quantity":"1","request_id":"test","quote_version":"v"}`
	for _, c := range []struct {
		name, method, url, body, token string
		status                         int
	}{
		{"scout-raid", "POST", path, strings.TrimSuffix(body, "}") + `,"scout":true,"mode":"raid"}`, "march-test", 400},
		{"scout-raid-preview", "GET", path + "/preview?x=0&y=1&troop_code=obs_shield&quantity=1&scout=true&mode=raid", "", "march-test", 400},
		{"unauthenticated", "POST", path, body, "", 401},
		{"duplicate-troop", "POST", path, strings.Replace(body, `"troop_code":"obs_shield"`, `"troop_code":"for_spear","troop_code":"obs_shield"`, 1), "march-test", 400},
		{"forged-time", "POST", path, strings.TrimSuffix(body, "}") + `,"arrival_at":"2026-12-23T00:00:00Z"}`, "march-test", 400},
		{"null-x", "POST", path, strings.Replace(body, `"x":0`, `"x":null`, 1), "march-test", 400},
		{"fractional", "POST", path, strings.Replace(body, `"quantity":"1"`, `"quantity":"1.5"`, 1), "march-test", 400},
		{"repeated-query", "GET", path + "/preview?x=0&x=1&y=1&troop_code=obs_shield&quantity=1", "", "march-test", 400},
	} {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(c.method, c.url, strings.NewReader(c.body))
			if c.token != "" {
				req.Header.Set("Authorization", "Bearer "+c.token)
			}
			res := httptest.NewRecorder()
			r.ServeHTTP(res, req)
			if res.Code != c.status {
				t.Fatal(res.Code, res.Body.String())
			}
		})
	}
}
