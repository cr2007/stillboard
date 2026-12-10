package config

import "testing"

// The edge values of each range parse. config_test.go has the values just outside.
func TestRangeEdges(t *testing.T) {
	for _, s := range []string{
		`{"display":{"refresh_gap_s":0,"full_after":0,"full_share":0},"alerts":{"volume":1}}`,
		`{"display":{"refresh_gap_s":3600,"full_after":100,"full_share":1},"alerts":{"volume":50}}`,
		`{"views":[{"name":"repos","active_days":365}]}`,
		`{"views":[{"name":"stocks","tickers":["A","B","C","D","E","F"]}]}`,
	} {
		if _, err := Parse([]byte(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}
