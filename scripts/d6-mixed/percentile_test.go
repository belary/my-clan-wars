package main

import "testing"

func TestNearestRank(t *testing.T) {
	for _, tc := range []struct {
		values []int64
		p      int
		want   int64
	}{
		{nil, 95, 0}, {[]int64{7}, 99, 7}, {[]int64{1, 2, 3, 4, 5, 6, 7, 8}, 95, 8},
		{[]int64{1, 2, 3, 4, 5, 6, 7, 8}, 50, 4},
	} {
		if got := percentile(tc.values, tc.p); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
}
