package controllers

import (
	"github.com/gin-gonic/gin"
	"my-clan-wars/services"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDevelopmentAuthAndPayloads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	token := "local-test-token-at-least-24-characters"
	r := InitController(&services.GameService{}, token, 1)
	for _, test := range []struct {
		name, token, path, body string
		want                    int
	}{
		{"missing auth", "", "/api/v1/worlds/1/join", `{}`, 401},
		{"invalid world", token, "/api/v1/worlds/zero/join", `{}`, 400},
		{"numeric bigint refused", token, "/api/v1/worlds/1/join", `{"faction_id":1,"name":"lord"}`, 400},
		{"unknown field", token, "/api/v1/worlds/1/join", `{"faction_id":"1","name":"lord","player_id":"99"}`, 400},
		{"empty command", token, "/api/v1/worlds/1/cities/1/upgrades", `{"building_id":"1","request_id":""}`, 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", test.path, strings.NewReader(test.body))
			req.Header.Set("Content-Type", "application/json")
			if test.token != "" {
				req.Header.Set("Authorization", "Bearer "+test.token)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != test.want {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}
