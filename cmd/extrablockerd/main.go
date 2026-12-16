// extrablockerd: the root service behind the extrablocker command and the app.
//
//	extrablockerd run                    serve (launchd, systemd or a Windows task)
//	extrablockerd run --dev DIR          try it out as yourself: everything in DIR, the
//	                                   resolver on 127.0.0.1:5354, system DNS untouched
//	extrablockerd stop                   recovery: DNS back first, then everything stopped
//	extrablockerd import-ctbbl <file>    seed the policy from a Cold Turkey export
//	extrablockerd check                  validate the stored policy and print it
//	extrablockerd finish-update <dir>    the service's own: replaces it with a new version
//	extrablockerd dns-plan               show what the service would change, change nothing
//
// config.json in the service folder has the resolver's settings.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"extrablocker/admin"
	"extrablocker/core"
	"extrablocker/locale/lang"
	"extrablocker/resolver"
	"extrablocker/service"
	"extrablocker/sysdns"
	"extrablocker/update"
)

// speak makes the computer's language the one this program prints in.
func speak() {
	code, _ := lang.Match(lang.System())
	lang.Use(lang.In(code))
}

func main() {
	log.SetFlags(log.LstdFlags)
	log.SetPrefix("extrablockerd: ")
	paths := service.DefaultPaths()
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "run":
		fs := flag.NewFlagSet("run", flag.ExitOnError)
		dev := fs.String("dev", "", "try the service out in this folder, as yourself, without touching system DNS")
		listen := fs.String("listen", "127.0.0.1:5354", "resolver address in dev mode")
		var ups multi
		fs.Var(&ups, "upstream", "upstream DNS server in dev mode (repeatable)")
		_ = fs.Parse(os.Args[2:])
		if *dev != "" {
			runDev(*dev, *listen, ups)
			return
		}
		requireAdmin()
		logToFile(paths)
		run(paths)
	case "stop":
		requireAdmin()
		report, err := service.Recover(runtime.GOOS, sysdns.ExecRunner{}, sysdns.For(runtime.GOOS))
		speak() // after the DNS is back
		fmt.Print(report.Text())
		if err != nil {
			os.Exit(1)
		}
	case "import-ctbbl":
		requireAdmin()
		if len(os.Args) != 3 {
			log.Fatal("usage: extrablockerd import-ctbbl <file.ctbbl>")
		}
		speak()
		importExport(paths, os.Args[2])
	case "finish-update":
		requireAdmin()
		if len(os.Args) != 3 {
			log.Fatal("usage: extrablockerd finish-update <dir>")
		}
		if err := update.Finish(os.Args[2]); err != nil {
			log.Fatal(err)
		}
	case "check":
		speak()
		check(paths)
	case "dns-plan":
		speak()
		dnsPlan(paths)
	default:
		fmt.Println("usage: extrablockerd run [--dev DIR] | stop | import-ctbbl <file.ctbbl> | check | dns-plan")
		os.Exit(2)
	}
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func requireAdmin() {
	if !admin.Is() {
		log.Fatal("must run as an administrator (sudo, or an elevated prompt on Windows)")
	}
}

// logToFile sends the log to the service folder on Windows, where a scheduled task
// has nowhere else to write. Kept below 5 MB by starting over.
func logToFile(paths service.Paths) {
	if runtime.GOOS != "windows" {
		return
	}
	path := filepath.Join(paths.Dir, "extrablockerd.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 5<<20 {
		_ = os.Remove(path)
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		log.SetOutput(f)
	}
}

func run(paths service.Paths) {
	if err := os.MkdirAll(paths.Dir, 0o755); err != nil {
		log.Fatal(err)
	}
	cfg, err := service.LoadConfig(paths.Config)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	s := service.NewServer(paths, service.NewEngine(cfg, paths, runtime.GOOS, true))
	s.Updater = update.New(paths)
	serve(s, paths)
}

// runDev runs the whole service as the person running it: the policy, the unlock file
// and the socket live in dir, the resolver listens on a high port, and the system's
// DNS is never touched. An unlock file there is trusted when the person owns it.
func runDev(dir, listen string, ups []string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		log.Fatal(err)
	}
	paths := service.PathsUnder(abs)
	cfg, err := service.LoadConfig(paths.Config)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	cfg.Resolver.Listen = []string{listen}
	if len(ups) > 0 {
		cfg.Resolver.Upstreams = ups
	}
	s := service.NewServer(paths, service.NewEngine(cfg, paths, runtime.GOOS, false))
	s.Trusted = service.TrustedBy(os.Getuid())
	log.Printf("dev mode in %s, system DNS untouched", abs)
	serve(s, paths)
}

func serve(s *service.Server, paths service.Paths) {
	// Before the start, so that a stop at that very moment also gives the DNS back.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	s.Start()
	ln, err := service.Listen(paths.Socket)
	if err != nil {
		s.Stop()
		log.Fatalf("socket: %v", err)
	}
	log.Printf("serving on %s", paths.Socket)
	go func() {
		for range time.Tick(time.Minute) {
			s.Tick()
		}
	}()
	go func() {
		for range time.Tick(service.AppInterval) {
			s.CloseApps()
		}
	}()
	go func() {
		<-stop
		log.Printf("stopping")
		ln.Close()
	}()
	if err := s.Serve(ln); err != nil {
		log.Print(err)
	}
	s.Stop()
	_ = os.Remove(paths.Socket)
	log.Printf("stopped")
}

func importExport(paths service.Paths, file string) {
	data, err := os.ReadFile(file)
	if err != nil {
		log.Fatal(err)
	}
	p, report, err := core.ImportColdTurkey(data)
	if err != nil {
		log.Fatal(err)
	}
	p = core.EnsureDNSList(p)
	p.Normalize()
	js, _ := json.MarshalIndent(p, "", "  ")
	if err := os.MkdirAll(paths.Dir, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(paths.Policy, js, 0o644); err != nil {
		log.Fatal(err)
	}
	for _, l := range report.Lists {
		fmt.Println(lang.T("daemon.imported", "name", l.Name, "blocks", l.Blocks, "exceptions", l.Exceptions, "ctOnly", l.ColdTurkeyOnly))
	}
	fmt.Println(lang.T("daemon.saved", "path", paths.Policy))
}

func check(paths service.Paths) {
	data, err := os.ReadFile(paths.Policy)
	if err != nil {
		fmt.Println(lang.T("daemon.noPolicy", "path", paths.Policy))
		os.Exit(1)
	}
	var p core.Policy
	if err := json.Unmarshal(data, &p); err != nil {
		fmt.Println(lang.T("daemon.unreadable", "error", err.Error()))
		os.Exit(1)
	}
	for _, l := range p.Lists {
		fmt.Println(lang.T("daemon.list", "name", l.Name, "blocks", len(l.Blocks), "exceptions", len(l.Exceptions), "apps", len(l.Apps)))
	}
	if problems := core.Validate(p); len(problems) > 0 {
		fmt.Println(lang.T("daemon.problems"))
		for _, pr := range problems {
			fmt.Println("  " + pr)
		}
		os.Exit(1)
	}
	fmt.Println(lang.T("daemon.valid"))
}

// dnsPlan reads, changes nothing: what the service would point where. Works as an
// ordinary user.
func dnsPlan(paths service.Paths) {
	cfg, err := service.LoadConfig(paths.Config)
	if err != nil {
		fmt.Println(lang.T("daemon.configUnreadable", "error", err.Error()))
	}
	fmt.Println(lang.T("daemon.listen", "addresses", strings.Join(cfg.Resolver.Listen, ", ")))
	fmt.Println(lang.T("daemon.upstream", "servers", strings.Join(cfg.Resolver.Upstreams, ", ")))
	zones := strings.Join(cfg.Resolver.NetworkZones, ", ")
	if zones == "" {
		zones = lang.T("daemon.none")
	}
	fmt.Println(lang.T("daemon.zones", "zones", zones))
	sw := sysdns.For(runtime.GOOS)
	fmt.Println(lang.T("daemon.networkDNS", "servers", strings.Join(sw.NetworkDNS(), ", ")))
	if n, total, err := sw.Pointing(); err == nil {
		fmt.Println(lang.T("daemon.pointing", "count", n, "total", total))
	}
	if err := resolver.Health("127.0.0.1:53", time.Second); err == nil {
		fmt.Println(lang.T("daemon.alreadyAnswers"))
	}
	local := resolver.LocalServers(cfg.Resolver.Listen)
	fmt.Println(lang.T("daemon.wouldPoint", "addresses", strings.Join(local, ", ")))
}
