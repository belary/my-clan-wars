package controllers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"my-clan-wars/services"
)

type noticeStub struct{ calls int }

func (s *noticeStub) Brief(_ context.Context, w, p int64, after string) (services.NoticePage, error) {
	s.calls++
	if w != 101 || p != 11 {
		return services.NoticePage{}, services.ErrForbidden
	}
	if after == "invalidA" {
		return services.NoticePage{}, services.ErrNoticeCursor
	}
	return services.NoticePage{Mode: "history", Items: []services.Notice{}, Cursor: "sample"}, nil
}

func TestNoticeHTTP(t *testing.T) {
	raw, err := os.ReadFile("../web/play/world-features/contract.test.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples struct{ Invalid []string }
	if err = json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	source := new(noticeStub)
	api := gin.New()
	api.GET("/worlds/:world/brief", requirePlayer(func(_ context.Context, token string) (int64, error) {
		if token == "sample" {
			return 11, nil
		}
		return 0, nil
	}, true), briefHandler(source))
	check := func(path, token string, status int) {
		t.Helper()
		req := httptest.NewRequest("GET", "/worlds/"+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		out := httptest.NewRecorder()
		api.ServeHTTP(out, req)
		if out.Code != status || out.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("status %d expected %d", out.Code, status)
		}
		if status == 200 && !strings.Contains(out.Body.String(), `"items":[]`) {
			t.Fatal("missing items")
		}
		if strings.Contains(path, "invalidA") && !strings.Contains(out.Body.String(), "notice_cursor_reset") {
			t.Fatal("missing reset")
		}
	}
	for _, q := range append(samples.Invalid, "after="+strings.Repeat("A", 513)) {
		check("101/brief?"+q, "sample", 400)
	}
	check("101/brief", "", 401)
	check("101/brief", "expired", 401)
	if source.calls != 0 {
		t.Fatal("invalid input reached reader")
	}
	check("101/brief", "sample", 200)
	check("102/brief", "sample", 403)
	check("101/brief?after=invalidA", "sample", 400)
}
