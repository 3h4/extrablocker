package main

import "testing"

// Only the login job opens the app without its window.
func TestStartsInBackground(t *testing.T) {
	if startsInBackground(nil) || startsInBackground([]string{"--lang=sv"}) {
		t.Error("an ordinary start must show the window")
	}
	if startsInBackground([]string{"--background"}) != hasShield {
		t.Error("the login start shows only the shield, where there is one")
	}
}
