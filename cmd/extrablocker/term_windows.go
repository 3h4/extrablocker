//go:build windows

package main

// Windows: no raw mode yet, so the menu falls back to numbered choices.

func makeRaw() (func(), bool) { return func() {}, false }

func termSize() (int, int) { return 80, 24 }
