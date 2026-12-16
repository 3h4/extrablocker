//go:build !darwin

package main

func systemIcon(string) ([]byte, bool) { return nil, false }

func displayName(string) string { return "" }
