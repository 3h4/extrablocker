package lang

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func texts(t *testing.T, code string) map[string]any {
	t.Helper()
	data, err := shared.ReadFile(code + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%s: %v", code, err)
	}
	return m
}

var placeholder = regexp.MustCompile(`\{[\w.]+\}`)

func placeholders(v any) []string {
	var all []string
	switch x := v.(type) {
	case string:
		all = placeholder.FindAllString(x, -1)
	case map[string]any:
		for _, f := range x {
			s, _ := f.(string)
			all = append(all, placeholder.FindAllString(s, -1)...)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// Every language has every shared text English has, and nothing else, with the same
// things to fill in, the plural forms it needs, and no semicolons or dashes.
func TestEveryLanguageHasEverySharedText(t *testing.T) {
	en := texts(t, "en")
	for _, code := range Languages {
		m := texts(t, code)
		for k, v := range en {
			got, ok := m[k]
			if !ok {
				t.Errorf("%s has no %s", code, k)
				continue
			}
			if !slices.Equal(placeholders(got), placeholders(v)) {
				t.Errorf("%s %s fills in %v, English %v", code, k, placeholders(got), placeholders(v))
			}
			forms := map[string]string{}
			switch x := got.(type) {
			case string:
				forms[""] = x
			case map[string]any:
				for _, f := range PluralForms(code) {
					if _, ok := x[f]; !ok {
						t.Errorf("%s %s needs the plural form %q", code, k, f)
					}
				}
				for f, s := range x {
					forms[f], _ = s.(string)
				}
			}
			for f, s := range forms {
				if strings.TrimSpace(s) == "" && k != "lang.machine" {
					t.Errorf("%s %s %s is empty", code, k, f)
				}
				if strings.ContainsAny(s, ";；؛–—") {
					t.Errorf("%s %s has a semicolon or a dash: %q", code, k, s)
				}
			}
		}
		for k := range m {
			if _, ok := en[k]; !ok {
				t.Errorf("%s has %s, which English does not", code, k)
			}
		}
	}
}

// sharedKey is a text key of the families the packages outside the app and the
// command ask for, wherever it stands in the code.
var sharedKey = regexp.MustCompile(`"((?:install|protect|try|stop|text|import|policy|store|notify|daemon|plan|step|check|detail|reason|rule|hint|list|day|time|join|dur|num|sched|status|why)\.[A-Za-z0-9.-]*[A-Za-z0-9])"`)

// Every key the Go code outside the app and the command names is in English, the
// language under all others, so no one ever reads a key.
func TestEveryKeyTheCodeNamesExists(t *testing.T) {
	en := texts(t, "en")
	root := filepath.Join("..", "..")
	found := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			switch rel {
			case ".git", ".claude", "app", "cmd/extrablocker", "docs", "dist", "build", "e2e":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range sharedKey.FindAllStringSubmatch(string(src), -1) {
			if ext := filepath.Ext(m[1]); ext == ".json" || ext == ".plist" || ext == ".txt" {
				continue // a file's name, such as policy.json
			}
			found++
			if _, ok := en[m[1]]; !ok {
				t.Errorf("%s names %s, which en.json does not have", rel, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 5; i++ {
		if _, ok := en["text.comment."+string(rune('0'+i))]; !ok {
			t.Errorf("text.comment.%d is missing", i)
		}
	}
	if found < 200 {
		t.Errorf("found only %d keys in the code, the search must be wrong", found)
	}
}

// T falls back to English, then to the key, and fills in plural forms.
func TestTextsFallBack(t *testing.T) {
	defer current.Store(nil)
	if got := T("stop.service"); got != "Stopped the service." {
		t.Errorf("English by default: %q", got)
	}
	Use(In("sv"))
	if got := T("stop.restored", "n", 2); got != "Återställde DNS för 2 nätverkstjänster." {
		t.Errorf("Swedish plural: %q", got)
	}
	if got := T("no.such.key"); got != "no.such.key" {
		t.Errorf("a missing text gives its key: %q", got)
	}
	if got := In("de").T("stop.restored", "n", 5); !strings.Contains(got, "5") {
		t.Errorf("German: %q", got)
	}
}

// Labels line up whatever the script.
func TestLabelsLineUp(t *testing.T) {
	defer current.Store(nil)
	for _, code := range Languages {
		Use(In(code))
		l := Labels("plan.remove", "plan.copy", "plan.to", "plan.folder", "plan.write", "plan.run")
		for _, s := range l[1:] {
			if Width(s) != Width(l[0]) {
				t.Errorf("%s: %q is %d wide, %q %d", code, s, Width(s), l[0], Width(l[0]))
			}
		}
	}
}

// What macOS calls its settings is in the Mac's language, whatever the program speaks,
// and in the program's when Extra Blocker does not speak the Mac's.
func TestMacNamesFollowTheMac(t *testing.T) {
	for _, c := range []struct{ mac, code, want string }{
		{"en-GB", "sv", "Godkänn profilen i System Settings under General, Device Management."},
		{"sv-SE", "sv", "Godkänn profilen i Systeminställningar under Allmänt, Enhetshantering."},
		{"nb-NO", "sv", "Godkänn profilen i Systeminställningar under"},
		{"sv-SE", "en", "Approve the profile in Systeminställningar under Allmänt, Enhetshantering."},
	} {
		t.Setenv("EXTRABLOCKER_MAC_LANG", c.mac)
		texts := Load(c.code, nil)
		if got := texts.T("protect.mac.approve"); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s on a Mac in %s: %q", c.code, c.mac, got)
		}
		if got, _ := texts.Raw()["protect.mac.approve"].(string); got != texts.T("protect.mac.approve") {
			t.Errorf("%s on a Mac in %s: the interface gets %q", c.code, c.mac, got)
		}
	}
	t.Setenv("EXTRABLOCKER_MAC_LANG", "en-GB")
	texts := Load("sv", nil)
	if got := texts.T("mac.install"); got != "Install" || texts.Raw()["mac.install"] != "Install" {
		t.Errorf("a button on its own: %q, %v", got, texts.Raw()["mac.install"])
	}
}

// Every {mac.name} in a text, the app's and the command's too, is a name that exists.
func TestEveryMacNameExists(t *testing.T) {
	files, _ := filepath.Glob("*.json")
	for _, dir := range []string{"../../app/frontend/lang", "../../cmd/extrablocker/lang"} {
		more, _ := filepath.Glob(dir + "/*.json")
		files = append(files, more...)
	}
	en, found := texts(t, "en"), 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`\{(mac\.\w+)\}`).FindAllStringSubmatch(string(data), -1) {
			found++
			if _, ok := en[m[1]]; !ok {
				t.Errorf("%s names %s, which en.json does not have", f, m[1])
			}
		}
	}
	if found < 9*10 {
		t.Errorf("found only %d names, the search must be wrong", found)
	}
}

// install.sh carries the names itself. They are the same as here.
func TestInstallScriptHasTheSameMacNames(t *testing.T) {
	data, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range Languages {
		label := code
		if code == "en" {
			label = "*"
		}
		names := macNames(code)
		want := "\n    " + label + ")\n"
		for _, n := range [][2]string{{"settings", "settings"}, {"general", "general"}, {"devices", "deviceManagement"}, {"applications", "applications"}} {
			want += "        mac_" + n[0] + "=\"" + names["mac."+n[1]] + "\"\n"
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("install.sh has other names for %s, want%s", code, want)
		}
	}
}
