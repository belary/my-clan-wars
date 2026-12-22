package controllers

import (
	"my-clan-wars/services"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFinishBoundary(t *testing.T) {
	r := InitController(&services.GameService{}, "good", 1)
	for _, v := range []string{`1`, `"01"`, `"-1"`, `null`, `"9223372036854775808"`, `"2","unexpected":4`} {
		req := httptest.NewRequest("POST", "/api/v1/worlds/1/cities/1/orders/1/finish-now", strings.NewReader(`{"request_id":"abc","quote_version":"v","expected_balance":"4","expected_price":`+v+"}"))
		req.Header.Set("Authorization", "Bearer good")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 400 {
			t.Fatal(w.Code, v)
		}
	}
}
