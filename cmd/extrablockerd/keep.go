package main

// Keeping the service running on Windows. launchd and systemd start it again when it
// ends, so that the computer's DNS does not go on pointing at a service that is gone. The
// Task Scheduler cannot be trusted with that. So there the task runs `extrablockerd keep`,
// which runs the service (run --kept) as a program of its own, again and again.

import (
	"io"
	"log"
	"os"
	"os/exec"
	"time"
)

// keepWait is how long the service is gone before it is started again. `extrablocker
// stop` ends both programs well within it.
var keepWait = 5 * time.Second

// keep runs the service, and again whatever ends it: a crash, or Windows, which can tell
// it to stop when somebody logs off. Only ending this program ends that.
func keep(logFile string, args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	leaveConsole()
	for ; ; time.Sleep(keepWait) {
		runKept(self, logFile, append([]string{"run", "--kept"}, args...))
	}
}

// runKept runs the service until it ends. What it writes goes to the log, the trace of a
// crash too.
func runKept(self, logFile string, args []string) {
	cmd := exec.Command(self, args...)
	if out, err := openLog(logFile); err == nil {
		defer out.Close()
		log.SetOutput(out)
		cmd.Stdout, cmd.Stderr = out, out
	}
	// The pipe closes when this program ends, however it does. See endWithKeeper.
	_, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Run()
	}
	if err != nil {
		log.Printf("the service has ended: %v", err)
	}
}

// endWithKeeper ends the service when the program that keeps it running is gone. It ends
// at once, as if it were killed: the DNS is for `extrablocker stop` to give back, or for
// the next service to take over.
func endWithKeeper() {
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(1)
	}()
}

// openLog opens the log in the service folder, since a scheduled task has nowhere else to
// write. It is kept below 5 MB by starting over.
func openLog(path string) (*os.File, error) {
	if info, err := os.Stat(path); err == nil && info.Size() > 5<<20 {
		_ = os.Remove(path)
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}
