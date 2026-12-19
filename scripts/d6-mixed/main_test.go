package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOwnedTargetGuard(t *testing.T) {
	for _, tc := range []struct {
		dsn string
		ok  bool
	}{
		{"root@tcp(127.0.0.1:13326)/slg_test_0123456789abcdef", true},
		{"root@tcp(127.0.0.1:3308)/my_clan_wars", false},
		{"root@tcp(172.20.176.1:13326)/slg_test_0123456789abcdef", false},
		{"root@tcp(127.0.0.1:13326)/my_clan_wars", false}, {"", false},
	} {
		if (checkDSN(tc.dsn) == nil) != tc.ok {
			t.Fatal("target guard")
		}
	}
}
func TestConflictEnvelope(t *testing.T) {
	if !conflict(409, []byte("{\"error_code\":\"request_id_conflict\"}")) {
		t.Fatal("error_code decode")
	}
	for _, tc := range []struct {
		code int
		body string
	}{{400, "{\"error_code\":\"request_id_conflict\"}"}, {409, "{\"error_code\":\"invalid_request\"}"}, {409, "not JSON"}} {
		if conflict(tc.code, []byte(tc.body)) {
			t.Fatal("false conflict accepted")
		}
	}
}
func TestLossOccursAfterOneServerSuccess(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); _, _ = w.Write([]byte("{\"code\":200}")) }))
	defer srv.Close()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: lostSuccess{transport}}
	_, e := client.Post(srv.URL, "application/json", strings.NewReader("{}"))
	if !errors.Is(e, io.ErrUnexpectedEOF) || calls.Load() != 1 {
		t.Fatal("success loss or automatic retry")
	}
}
