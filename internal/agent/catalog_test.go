// This file tests the tool catalog (catalog.go): which servers a turn
// offers in full, the catalog text, and loading a server mid-turn.

package agent

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aarora79/meru/internal/engine"
	"github.com/aarora79/meru/internal/rpc"
)

// catalogSpecs is a tool list with the built-ins, load_tools and three
// groups, made up for the tests.
func catalogSpecs() []engine.ToolSpec {
	return []engine.ToolSpec{spec("read_file"), spec("datetime"), spec("load_tools"),
		spec("google.search_gmail_messages"), spec("google.list_calendars"), spec("google.get_events"), spec("google.manage_event"),
		spec("robinhood.get_equity_positions"), spec("robinhood.get_equity_tax_lots"),
		spec("cmd.disk-free")}
}

// TestKeptGroups checks the signs that keep a group in full.
func TestKeptGroups(t *testing.T) {
	notes := []engine.Message{{Role: engine.RoleUser, Content: "q"},
		{Role: engine.RoleAssistant, Content: "An answer.\n\n" + toolNotesStart + " this turn ran.)\n- robinhood.get_equity_positions {} ok: …"}}
	tests := []struct {
		name       string
		question   string
		history    []engine.Message
		skillTools []string
		want       []string
	}{
		{"names the server", "what does robinhood say I hold?", nil, nil, []string{"robinhood"}},
		{"a tool noun", "add a calendar event for Friday", nil, nil, []string{"google"}},
		{"a record word", "what did I spend at the hotel?", nil, nil, []string{"google"}},
		{"a command noun", "how much disk is free?", nil, nil, []string{"commands"}},
		{"a picked skill's tools", "which shares could I sell?", nil, []string{"robinhood.get_equity_tax_lots"}, []string{"robinhood"}},
		{"the last answers' calls", "and the rest?", notes, nil, []string{"robinhood"}},
		{"nothing", "tell me a joke", nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keep := keptGroups(tt.question, tt.history, tt.skillTools, catalogSpecs())
			var got []string
			for g := range keep {
				got = append(got, g)
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("kept %v, want %v", got, tt.want)
			}
		})
	}
}

// TestCatalogText checks the catalog's shape and the one-line summaries.
func TestCatalogText(t *testing.T) {
	deferred := map[string][]engine.ToolSpec{
		"robinhood": {{Name: "robinhood.get_equity_positions", Description: "Lists open positions. Returns symbol and quantity."}},
		"commands":  {{Name: "cmd.disk-free", Description: strings.Repeat("Shows free disk space ", 10)}},
	}
	got := catalogText(deferred)
	if !strings.HasPrefix(got, catalogHead) {
		t.Errorf("catalog doesn't open with its head:\n%s", got)
	}
	if strings.Index(got, "commands:") > strings.Index(got, "robinhood:") {
		t.Errorf("groups aren't in name order:\n%s", got)
	}
	if !strings.Contains(got, "- robinhood.get_equity_positions: Lists open positions.\n") &&
		!strings.HasSuffix(got, "- robinhood.get_equity_positions: Lists open positions.") {
		t.Errorf("summary isn't the first sentence:\n%s", got)
	}
	if !strings.Contains(got, "…") {
		t.Errorf("a long description isn't cut:\n%s", got)
	}
	if catalogText(nil) != "" {
		t.Error("an empty catalog has text")
	}
}

// TestCatalogTurn runs a calendar question. The first round gets the
// built-ins and google in full and the rest in the catalog; the model
// loads robinhood, and the next round offers its tools too.
func TestCatalogTurn(t *testing.T) {
	eng := &fakeEngine{rounds: []fakeRound{
		{calls: []engine.ToolCall{call("load_tools", `{"server":"robinhood"}`)}},
		{pieces: []string{"Done reading."}},
	}}
	tools := &fakeTools{specs: catalogSpecs(), results: map[string]fakeResult{"load_tools": {text: "Loaded."}}}
	a := New(testConfig(t), eng, &fakeRouter{dec: Decision{Route: "tools", Confidence: 0.9, Outcome: "ok"}}, nil, tools, nil, nil, quietLog())
	if _, err := run(context.Background(), a, rpc.Request{Op: rpc.OpAsk, Text: "what's on my calendar tomorrow?"}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	names := func(specs []engine.ToolSpec) []string {
		var out []string
		for _, s := range specs {
			out = append(out, s.Name)
		}
		return out
	}
	first, second := eng.calls[0], eng.calls[1]
	if got := names(first.tools); slices.Contains(got, "robinhood.get_equity_positions") || !slices.Contains(got, "google.get_events") || !slices.Contains(got, "read_file") {
		t.Errorf("first round offered %v, want the built-ins and google only", got)
	}
	sys := first.msgs[0].Content
	if !strings.Contains(sys, catalogHead) || !strings.Contains(sys, "- robinhood.get_equity_tax_lots") || strings.Contains(sys, "- google.get_events") {
		t.Errorf("system prompt's catalog is wrong:\n%s", sys)
	}
	if got := names(second.tools); !slices.Contains(got, "robinhood.get_equity_tax_lots") || slices.Contains(got, "cmd.disk-free") {
		t.Errorf("second round offered %v, want robinhood loaded and commands still listed", got)
	}
}

// TestCatalogOffWithoutLoadTools checks that a turn whose tools lack
// load_tools offers every tool in full, as before the catalog.
func TestCatalogOffWithoutLoadTools(t *testing.T) {
	specs := slices.DeleteFunc(catalogSpecs(), func(s engine.ToolSpec) bool { return s.Name == "load_tools" })
	eng := &fakeEngine{pieces: []string{"ok"}}
	tools := &fakeTools{specs: specs}
	a := New(testConfig(t), eng, &fakeRouter{dec: Decision{Route: "tools", Confidence: 0.9, Outcome: "ok"}}, nil, tools, nil, nil, quietLog())
	if _, err := run(context.Background(), a, rpc.Request{Op: rpc.OpAsk, Text: "what's on my calendar tomorrow?"}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if got := len(eng.lastCall().tools); got != len(specs) {
		t.Errorf("offered %d tools, want all %d", got, len(specs))
	}
	if strings.Contains(eng.lastCall().msgs[0].Content, catalogHead) {
		t.Error("system prompt has a catalog with no load_tools")
	}
}
