//go:build !darwin

package main

import "context"

func (*App) installStatusMenu(context.Context) {}

func onlyShield() {}
