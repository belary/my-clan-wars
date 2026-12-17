package controllers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDatabaseAdmission(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	h := DatabaseBoundary(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		<-r.Context().Done()
		if r.Context().Err() != context.DeadlineExceeded {
			t.Error("deadline")
		}
	}), 1, 30*time.Millisecond)
	go func() { defer close(done); h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)) }()
	<-entered
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 503 || w.Header().Get("Retry-After") != "1" {
		t.Fatal(w.Code)
	}
	close(release)
	<-done
}
