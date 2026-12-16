//go:build !darwin && !linux

package main

import "context"

func (*App) installStatusMenu(context.Context) {}

func onlyShield() {}

func shieldShows() bool { return false }
