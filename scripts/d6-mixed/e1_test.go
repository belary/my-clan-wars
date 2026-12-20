package main

import "testing"

func TestE1SummaryDoesNotHideOmittedOrFailedRequests(t *testing.T) {
	rows := []e1Attempt{{Status: 200, LatencyMS: 10, OfferedLatencyMS: 12, DispatchLagMS: 2}, {Status: 503, Error: "http", LatencyMS: 30, OfferedLatencyMS: 35, DispatchLagMS: 5}, {Error: "driver_capacity"}, {Error: "timeout", LatencyMS: 5000, OfferedLatencyMS: 5008, DispatchLagMS: 8}}
	s := e1Summarize(rows, 2)
	if s.Planned != 4 || s.Started != 3 || s.Successful != 1 || s.Unexpected != 3 || s.DriverOmitted != 1 || s.Timeouts != 1 || s.ErrorRate != 0.75 || s.AchievedRPS != 1.5 || s.SuccessRPS != 0.5 || s.P95MS != 5000 || s.OfferedP95MS != 5008 || s.LagMaxMS != 8 {
		t.Fatalf("bad accounting: %+v", s)
	}
}
func TestE1QuantilesKeepTail(t *testing.T) {
	v := make([]float64, 100)
	for i := range v {
		v[i] = float64(100 - i)
	}
	if e1Quantile(v, 95) != 95 || e1Quantile(v, 99) != 99 || e1Quantile(v, 100) != 100 || e1Quantile(nil, 95) != 0 {
		t.Fatal("tail percentile lost")
	}
}
