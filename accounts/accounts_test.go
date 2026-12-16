package accounts

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// linux is a pretend computer: who is in which group, and what sudo says.
type linux struct {
	groups map[string][]string
	rules  map[string]string
	locked map[string]bool
	stuck  string // a group nobody can be taken out of
	log    []string
}

func (l *linux) run(stdin, name string, args ...string) (string, error) {
	last := args[max(0, len(args)-1):]
	l.log = append(l.log, name+" "+strings.Join(args, " "))
	switch name {
	case "getent":
		if args[0] == "group" {
			if last[0] != "sudo" {
				return "", errors.New("no such group")
			}
			return "sudo:x:27:\n", nil
		}
		out := "root:x:0:0:root:/root:/bin/bash\n"
		for u := range l.groups {
			if len(args) == 1 || last[0] == u {
				out += u + ":x:1000:1000::/home/" + u + ":/bin/bash\n"
			}
		}
		if len(args) > 1 && l.groups[last[0]] == nil {
			return "", errors.New("no such user")
		}
		return out, nil
	case "id":
		return strings.Join(l.groups[last[0]], " "), nil
	case "passwd":
		if l.locked[last[0]] {
			return last[0] + " L 2026-01-01", nil
		}
		return last[0] + " P 2026-01-01", nil
	case "gpasswd":
		u, g := args[1], args[2]
		if args[0] == "-a" {
			l.groups[u] = append(l.groups[u], g)
			return "", nil
		}
		if g == l.stuck {
			return "", errors.New("cannot change " + g)
		}
		l.groups[u] = slices.DeleteFunc(l.groups[u], func(x string) bool { return x == g })
		return "", nil
	case "sudo":
		if r := l.rules[last[0]]; r != "" {
			return "Matching Defaults entries for x on y:\n    env_reset\n\nUser x may run the following commands on y:\n    " + r + "\n", nil
		}
		return "User x is not allowed to run sudo on y.\n", nil
	case "useradd":
		l.groups[last[0]] = []string{last[0], "sudo"}
		return "", nil
	case "userdel":
		delete(l.groups, last[0])
		return "", nil
	case "chpasswd":
		if strings.Contains(stdin, "refused") {
			return "", errors.New("refused")
		}
		return "", nil
	}
	return "", errors.New("unexpected " + name)
}

func pretend(t *testing.T) *linux {
	l := &linux{rules: map[string]string{}, locked: map[string]bool{"root": true}, groups: map[string][]string{
		"alex": {"alex", "adm", "sudo", "lxd", "docker"}, "boss": {"boss", "sudo"}, "kid": {"kid"}}}
	old := command
	command = l.run
	t.Cleanup(func() { command = old })
	return l
}

func TestMakeStandard(t *testing.T) {
	l := pretend(t)
	left, err := MakeStandard("alex", "boss")
	if err != nil || len(left.Rules) > 0 || left.Root {
		t.Fatalf("%+v %v", left, err)
	}
	if !slices.Equal(l.groups["alex"], []string{"alex", "adm"}) || !IsAdmin("boss") {
		t.Fatalf("%v", l.groups)
	}
}

// What is left is told, and it does not stop the change.
func TestMakeStandardTellsWhatIsLeft(t *testing.T) {
	l := pretend(t)
	l.rules["alex"], l.locked["root"] = "(root) NOPASSWD: /usr/bin/id", false
	left, err := MakeStandard("alex", "boss")
	if err != nil || !left.Root || !slices.Equal(left.Rules, []string{"(root) NOPASSWD: /usr/bin/id"}) {
		t.Fatalf("%+v %v", left, err)
	}
}

// Nobody is locked out, and an account that would keep its rights keeps its groups too.
func TestMakeStandardPutsBack(t *testing.T) {
	for name, tc := range map[string]struct {
		admin string
		set   func(*linux)
	}{
		"itself":           {"alex", func(*linux) {}},
		"not an admin":     {"kid", func(*linux) {}},
		"nobody":           {"none", func(*linux) {}},
		"without password": {"boss", func(l *linux) { l.locked["boss"] = true }},
		"a stuck group":    {"boss", func(l *linux) { l.stuck = "docker" }},
		"a rule for all":   {"boss", func(l *linux) { l.rules["alex"] = "(ALL : ALL) NOPASSWD: ALL" }},
	} {
		l := pretend(t)
		tc.set(l)
		if _, err := MakeStandard("alex", tc.admin); err == nil {
			t.Errorf("%s: no error", name)
		}
		have := slices.Sorted(slices.Values(l.groups["alex"]))
		if !slices.Equal(have, []string{"adm", "alex", "docker", "lxd", "sudo"}) {
			t.Errorf("%s: %v", name, have)
		}
	}
}

func TestCreate(t *testing.T) {
	l := pretend(t)
	if err := Create("itadmin", "itadmin", "abcd-efgh"); err != nil || !IsAdmin("itadmin") {
		t.Fatal(err, l.groups)
	}
	if strings.Contains(strings.Join(l.log, "\n"), "abcd-efgh") {
		t.Error("the password is in an argument, where every program can read it")
	}
	if err := Create("other", "Other", "refused"); err == nil || Exists("other") {
		t.Error("an account without its password must not stay")
	}
	for _, bad := range [][3]string{{"boss", "Boss", "x"}, {"-r", "x", "x"}, {"a b", "x", "x"}, {"ok", "a:b", "x"}, {"ok", "x", "a\nroot:b"}, {"ok", "x", ""}} {
		if err := Create(bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if SetPassword("kid", "x") == nil || SetPassword("root", "x") == nil || SetPassword("boss", "x") != nil {
		t.Error("only a person who is an administrator gets a password")
	}
}

func TestPeople(t *testing.T) {
	got := people("root:x:0:0:root:/root:/bin/bash\nerik:x:1000:1000:Erik H,,,:/home/erik:/bin/bash\nsvc:x:1001:1001::/:/usr/sbin/nologin\nnobody:x:65534:65534:nobody:/:/bin/sh\nplain:x:1002:1002::/home/p:/bin/zsh\n")
	if !slices.Equal(got, []Person{{"erik", "Erik H"}, {"plain", "plain"}}) {
		t.Error(got)
	}
}

func TestGivesAll(t *testing.T) {
	for rule, want := range map[string]bool{
		"(ALL : ALL) ALL": true, "(ALL) NOPASSWD: ALL": true, "(root) ALL": true, "(ALL) /bin/a, NOPASSWD: ALL": true,
		"(root) NOPASSWD: /usr/bin/id": false, "(postgres) ALL": false, "(root) /bin/INSTALL": false,
	} {
		if givesAll(rule) != want {
			t.Errorf("%s: %v", rule, !want)
		}
	}
}
