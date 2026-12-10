// This file tests load_tools and GroupOf (loadtools.go).

package builtin

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aarora79/meru/internal/config"
)

// TestGroupOf checks the group each kind of tool name belongs to.
func TestGroupOf(t *testing.T) {
	tests := map[string]string{
		"read_file":          "",
		"google.get_events":  "google",
		"cmd.git-log":        "commands",
		"a2a.planner.plan":   "planner",
		"notes.search.notes": "notes",
	}
	for name, want := range tests {
		if got := GroupOf(name); got != want {
			t.Errorf("GroupOf(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestLoadTools checks load_tools' answer for a known group, an unknown
// one, and that it stays off with no group list.
func TestLoadTools(t *testing.T) {
	dir := t.TempDir()
	tools := New(filepath.Join(dir, "config.toml"), config.Builtin{Tools: []string{LoadTools}}, config.Web{}, nil, "", nil, nil, nil)
	if len(tools.Tools()) != 0 {
		t.Error("load_tools offered with no group list")
	}
	tools.UseGroups(func() map[string][]string {
		return map[string][]string{"google": {"google.get_events", "google.manage_event"}, "commands": {"cmd.git-log"}}
	})
	res, err := tools.Call(context.Background(), LoadTools, json.RawMessage(`{"server":" Google "}`))
	if err != nil || res.IsError || !strings.Contains(res.Text, "Loaded the 2 tools of google: google.get_events, google.manage_event") {
		t.Errorf("known group: %+v, %v", res, err)
	}
	res, err = tools.Call(context.Background(), LoadTools, json.RawMessage(`{"server":"slack"}`))
	if err != nil || !res.IsError || !strings.Contains(res.Text, "the servers are commands, google") {
		t.Errorf("unknown group: %+v, %v", res, err)
	}
}
