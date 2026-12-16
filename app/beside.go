package main

// While the person follows the wizard in System Settings, the two windows are side by
// side. macOS lets the app see where the other window is but not move it, so the app's
// own window goes beside it.

type rect struct{ X, Y, W, H int } // from the top left corner of the main screen

// settingsSidebar is the part of System Settings that may be covered, as nothing the
// wizard points at is there.
const settingsSidebar = 220

// beside is where own goes next to settings on the screen: to the left, where only the
// sidebar may be covered, or to the right when only that has room. A window that is too
// wide for the left becomes narrower, but not than minWidth.
func beside(own, settings, screen rect, minWidth int) rect {
	left, right := settings.X-screen.X, screen.X+screen.W-settings.X-settings.W
	switch {
	case left < own.W && right >= own.W:
		own.X = settings.X + settings.W
	default:
		own.W = min(own.W, max(minWidth, left+settingsSidebar))
		own.X = max(screen.X, settings.X-own.W)
	}
	own.Y = max(screen.Y, min(settings.Y, screen.Y+screen.H-own.H))
	return own
}
