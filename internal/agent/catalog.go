// This file holds the tool catalog: on a tools turn, the servers the
// question doesn't need go to the model as a list of names with a line
// each, in place of their full schemas, and the model loads a server with
// load_tools when it needs one. Meru's own tools always go in full. See
// ARCHITECTURE.md, "The tool catalog".

package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/aarora79/meru/internal/builtin"
	"github.com/aarora79/meru/internal/engine"
	"github.com/aarora79/meru/internal/rpc"
)

// maxCatalogLine caps the line the catalog gives each tool, in characters.
// The first sentence of a description says what the tool is for; the rest
// is detail the model reads once it loads the server.
const maxCatalogLine = 100

// catalogHead opens the catalog in the system prompt.
const catalogHead = "More tools, by server. Only their names and a line each are here, not their full descriptions. " +
	"To use one, first call load_tools with its server's name, such as {\"server\": \"google\"}; " +
	"that server's tools are on offer from your next step. Then call the tool you need."

// recordTool marks the tools of a group a records question needs: mail
// and calendar. See keptGroups.
var recordTool = []string{"mail", "calendar", "event"}

// catalog splits specs, a tools turn's tool list, into the tools the model
// gets in full and the catalog of the rest. It returns specs as they are,
// and no catalog, unless load_tools is among them and the turn's scope is
// auto: without load_tools the model couldn't load a server, and a scope
// the user picked already says which tools the turn has. The groups it
// leaves out wait in t.deferred, so a call can load them (see loadGroups).
//
// Before, a tools turn offered every allowed tool in full: 116 tools, about
// 30,000 tokens, ahead of everything else in the prompt. A small answer
// model read a minute of schemas before its first word and chose worse
// from the wide list.
func (a *Agent) catalog(t *turn, question string, history []engine.Message, specs []engine.ToolSpec) ([]engine.ToolSpec, string) {
	if t.scope != rpc.ScopeAuto || !offered(builtin.LoadTools, specs) {
		return specs, ""
	}
	keep := keptGroups(question, history, t.skillTools, specs)
	var full, rest []engine.ToolSpec
	for _, s := range specs {
		if g := builtin.GroupOf(s.Name); g == "" || keep[g] {
			full = append(full, s)
		} else {
			rest = append(rest, s)
		}
	}
	if len(rest) == 0 {
		return specs, ""
	}
	t.deferred = map[string][]engine.ToolSpec{}
	for _, s := range rest {
		g := builtin.GroupOf(s.Name)
		t.deferred[g] = append(t.deferred[g], s)
	}
	return full, catalogText(t.deferred)
}

// keptGroups returns the groups whose tools a turn offers in full: those
// the question names, whose tool nouns it uses ("calendar", "email"), that
// hold mail or calendar tools when it asks about the user's records, that
// a picked skill's tools belong to, and that the last two answers used.
// These are the same signs that give a turn its tools at all (toolTarget),
// read per group.
func keptGroups(question string, history []engine.Message, skillTools []string, specs []engine.ToolSpec) map[string]bool {
	byGroup := map[string][]engine.ToolSpec{}
	for _, s := range specs {
		if g := builtin.GroupOf(s.Name); g != "" {
			byGroup[g] = append(byGroup[g], s)
		}
	}
	keep := map[string]bool{}
	records := asksAboutRecords(question, specs)
	for g, group := range byGroup {
		switch {
		case namesFolder(question, []string{g}):
			keep[g] = true
		case nounMatch(question, groupNouns(group)):
			keep[g] = true
		case records && slices.ContainsFunc(group, isRecordTool):
			keep[g] = true
		}
	}
	for _, name := range skillTools {
		if g := builtin.GroupOf(name); g != "" {
			keep[g] = true
		}
	}
	for _, name := range notedCalls(history, serverTurnsBack) {
		if g := builtin.GroupOf(name); g != "" {
			keep[g] = true
		}
	}
	return keep
}

// isRecordTool reports whether s is a mail or calendar tool.
func isRecordTool(s engine.ToolSpec) bool {
	name := strings.ToLower(s.Name)
	return slices.ContainsFunc(recordTool, func(w string) bool { return strings.Contains(name, w) })
}

// groupNouns returns the nouns in the names of one group's tools, as
// toolNouns finds them, local commands included: "disk" from
// "cmd.disk-free", "calendar" from "google.list_calendars".
func groupNouns(group []engine.ToolSpec) []string {
	var nouns []string
	for _, s := range group {
		_, tool, _ := strings.Cut(strings.ToLower(s.Name), ".")
		if strings.HasPrefix(s.Name, "a2a.") {
			_, tool, _ = strings.Cut(tool, ".")
		}
		for _, w := range strings.FieldsFunc(tool, func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
			w = singular(w)
			if len(w) >= 4 && !genericToolWord(w) && !slices.Contains(nouns, w) {
				nouns = append(nouns, w)
			}
		}
	}
	return nouns
}

// catalogText writes the catalog of deferred, the tools by group: the
// head, then each group in name order with a line per tool. It returns ""
// for no tools.
func catalogText(deferred map[string][]engine.ToolSpec) string {
	if len(deferred) == 0 {
		return ""
	}
	groups := make([]string, 0, len(deferred))
	for g := range deferred {
		groups = append(groups, g)
	}
	slices.Sort(groups)
	var b strings.Builder
	b.WriteString(catalogHead)
	for _, g := range groups {
		b.WriteString("\n\n" + g + ":")
		for _, s := range deferred[g] {
			b.WriteString("\n- " + s.Name)
			if line := firstSentence(s.Description, maxCatalogLine); line != "" {
				b.WriteString(": " + line)
			}
		}
	}
	return b.String()
}

// firstSentence returns the first sentence of text on one line, cut to
// max characters with "…" when longer.
func firstSentence(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	if i := strings.Index(text, ". "); i >= 0 {
		text = text[:i+1]
	}
	if utf8.RuneCountInString(text) <= max {
		return text
	}
	r := []rune(text)
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

// loadGroups returns the specs of the deferred groups that calls load: a
// load_tools call names its group, and a call to a deferred tool by its
// full name loads that tool's group too, since the model knew what it
// wanted. It takes each group out of t.deferred, so it loads once. An
// unknown group loads nothing; load_tools itself tells the model so.
func (t *turn) loadGroups(calls []engine.ToolCall) []engine.ToolSpec {
	var more []engine.ToolSpec
	load := func(g string) {
		if specs, ok := t.deferred[g]; ok {
			more = append(more, specs...)
			delete(t.deferred, g)
		}
	}
	for _, c := range calls {
		if c.Name == builtin.LoadTools {
			var args struct {
				Server string `json:"server"`
			}
			if json.Unmarshal(argsOf(c.Arguments), &args) == nil {
				load(strings.ToLower(strings.TrimSpace(args.Server)))
			}
			continue
		}
		load(builtin.GroupOf(c.Name))
	}
	return more
}

// isDeferred reports whether name is a tool in one of t's deferred
// groups: the catalog listed it, so a call to it is no mistake.
func (t *turn) isDeferred(name string) bool {
	return offered(name, t.deferred[builtin.GroupOf(name)])
}
