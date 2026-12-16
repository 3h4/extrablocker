package lang

import "testing"

// A text for one system takes the ordinary one's place there, and only there.
func TestTextsForOneSystem(t *testing.T) {
	texts := func() *Texts { return &Texts{m: map[string]any{"a": "Mac", "a.linux": "Linux", "b": "both"}} }
	linux, mac := texts(), texts()
	linux.forSystem("linux")
	mac.forSystem("darwin")
	if linux.m["a"] != "Linux" || linux.m["b"] != "both" || mac.m["a"] != "Mac" {
		t.Error(linux.m, mac.m)
	}
}
