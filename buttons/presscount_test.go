package buttons

import "testing"

// A press count that moves on by up to 8 is a new press; by 9 to 15 it is an older byte.
func TestPressCountWindow(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 0, false), 0, nil}, // baseline
		{Advert, b(1, 8, true), 1_000, []Action{NextView}},
		{Advert, b(1, 1, true), 2_000, nil}, // 9 on from 8: an older byte
	})
}
