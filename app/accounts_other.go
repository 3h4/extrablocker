//go:build !darwin && !linux

package main

import "errors"

// The wizard is only for a Mac and Linux so far.
const hasAccounts = false

func realAccounts() accountSystem { return newPretendMac() }

func openAccounts() error { return errors.ErrUnsupported }
