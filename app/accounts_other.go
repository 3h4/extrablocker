//go:build !darwin

package main

// The wizard is only for a Mac so far.
func realAccounts() accountSystem { return newPretendMac() }
