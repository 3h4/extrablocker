package apps

import "errors"

var errNotHere = errors.New("closing apps is macOS only")

func listProcs() ([]Proc, error)      { return nil, errNotHere }
func signal(pid int, kill bool) error { return errNotHere }
func notify(uid int, message string)  {}
