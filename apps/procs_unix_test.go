//go:build !windows

package apps

import "testing"

func TestParsePS(t *testing.T) {
	out := "    1     0 /sbin/launchd\n  188   501 /System/Library/CoreServices/loginwindow.app/Contents/MacOS/loginwindow\n" +
		" 1178   501 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome\n  999   501 (sh)\n\nbad line\n"
	procs := parsePS(out)
	if len(procs) != 4 || procs[2].Path != "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" || procs[2].UID != 501 || procs[2].PID != 1178 {
		t.Fatalf("%+v", procs)
	}
	if closable(procs[3]) || closable(procs[0]) || closable(procs[1]) || !closable(procs[2]) {
		t.Fatal("only the person's app outside the system is closable")
	}
}
