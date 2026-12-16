package main

import "testing"

func TestBeside(t *testing.T) {
	screen := rect{0, 33, 1512, 900}
	wizard, main := rect{500, 200, 500, 620}, rect{196, 121, 1120, 740}
	for name, c := range map[string]struct {
		own, settings rect
		min           int
		want          rect
	}{
		"room to the left":           {wizard, rect{756, 87, 740, 842}, 500, rect{256, 87, 500, 620}},
		"only room to the right":     {wizard, rect{100, 87, 740, 842}, 500, rect{840, 87, 500, 620}},
		"in the middle, over a part": {wizard, rect{386, 87, 740, 842}, 500, rect{0, 87, 500, 620}},
		"far down":                   {wizard, rect{756, 600, 740, 842}, 500, rect{256, 313, 500, 620}},
		"the main window narrows":    {main, rect{756, 87, 740, 842}, 780, rect{0, 87, 976, 740}},
		"but not too much":           {main, rect{386, 87, 740, 842}, 780, rect{0, 87, 780, 740}},
	} {
		if got := beside(c.own, c.settings, screen, c.min); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
