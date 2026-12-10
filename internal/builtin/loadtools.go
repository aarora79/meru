// This file holds load_tools, the built-in that gives the model one tool
// server's full tool descriptions on request, and GroupOf, the rule that
// names the server a tool belongs to. See ARCHITECTURE.md, "The tool
// catalog".

package builtin

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/aarora79/meru/internal/engine"
)

// LoadTools is load_tools' name, as the model sees it.
const LoadTools = "load_tools"

// loadToolsDescription tells the model what load_tools is for and when to
// call it. The catalog in the system prompt names the servers.
const loadToolsDescription = "Loads one server's tools, so you can call them. " +
	"The system prompt lists more tools by server, with a line each but without their full descriptions. " +
	"When you need one of them, call load_tools with its server's name, such as google; " +
	"the server's tools are on offer from your next step. Then call the tool you need."

// loadToolsSchema is load_tools' argument schema: one server name.
func loadToolsSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"server":{"type":"string",` +
		`"description":"The server's name, as the list of more tools gives it, such as google."}},"required":["server"]}`)
}

// loadToolsSpec returns load_tools' spec.
func loadToolsSpec() engine.ToolSpec {
	return engine.ToolSpec{Name: LoadTools, Description: loadToolsDescription, Parameters: loadToolsSchema()}
}

// GroupOf returns the name of the group the tool called name belongs to,
// which load_tools takes as its server: the MCP server in
// "google.get_events", "commands" for a local command such as
// "cmd.git-log", and the agent in "a2a.planner.plan". A built-in tool,
// whose name has no dot, belongs to no group and gets "".
func GroupOf(name string) string {
	server, rest, ok := strings.Cut(name, ".")
	switch {
	case !ok:
		return ""
	case server == "cmd":
		return "commands"
	case server == "a2a":
		agent, _, _ := strings.Cut(rest, ".")
		return agent
	}
	return server
}

// UseGroups gives load_tools the groups it may load: groups returns each
// group's tool names, as merud's dispatcher offers them now. merud calls it
// once, before the first turn. Without it, load_tools stays off.
func (t *Tools) UseGroups(groups func() map[string][]string) {
	t.groups = groups
}

// loadTools answers a load_tools call. The agent, which watches the call,
// puts the group's full tool specs on offer from the next round; this
// answer only tells the model which tools that is. It fails when args name
// no group, listing the groups there are.
func (t *Tools) loadTools(args json.RawMessage) (string, error) {
	var a struct {
		Server string `json:"server"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "", fmt.Errorf("load_tools: %w", err)
	}
	groups := t.groups()
	server := strings.ToLower(strings.TrimSpace(a.Server))
	names, ok := groups[server]
	if !ok {
		known := make([]string, 0, len(groups))
		for g := range groups {
			known = append(known, g)
		}
		slices.Sort(known)
		return "", fmt.Errorf("load_tools: no server called %q; the servers are %s", a.Server, strings.Join(known, ", "))
	}
	return fmt.Sprintf("Loaded the %d tools of %s: %s. They are on offer from your next step: call the one you need.",
		len(names), server, strings.Join(names, ", ")), nil
}
