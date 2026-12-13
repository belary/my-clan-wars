package controllers

import (
	"encoding/json"
	"fmt"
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

func TestFailureContract(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
		retry  bool
	}{
		{services.ErrConflict, 409, "request_id_conflict", false},
		{services.ErrFunds, 409, "insufficient_resources", false},
		{services.ErrTime, 409, "clock_regression", true},
		{services.ErrBlocked, 503, "queue_blocked", true},
		{services.ErrBacklog, 503, "queue_backlog", true},
		{fmt.Errorf("unknown"), 500, "internal_error", true},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		respond(c, nil, fmt.Errorf("wrapped: %w", tc.err))
		var result struct {
			Code      int
			ErrorCode string `json:"error_code"`
			Retryable *bool
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != tc.status || result.Code != tc.status || result.ErrorCode != tc.code ||
			result.Retryable == nil || *result.Retryable != tc.retry || (w.Header().Get("Retry-After") != "") != tc.retry || strings.Contains(w.Body.String(), "wrapped") {
			t.Fatal(tc, w.Body.String())
		}
	}
}
