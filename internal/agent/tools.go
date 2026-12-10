// This file holds the tool rounds of a turn: which routes offer tools, the
// loop that calls the main model until it stops calling tools, and the step
// that runs one round's calls through dispatch at the same time.

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/aarora79/meru/internal/builtin"
	"github.com/aarora79/meru/internal/dispatch"
	"github.com/aarora79/meru/internal/engine"
	"github.com/aarora79/meru/internal/rpc"
	"github.com/aarora79/meru/internal/skills"
	"github.com/aarora79/meru/internal/transcript"
)

// toolsNote joins the system prompt on turns that offer tools. It tells the
// model that it may call them, and that the user may say no, so a declined
// call doesn't surprise it.
const toolsNote = "You may call the tools offered with this question when they help you answer. " +
	"Some calls ask the user first, and the user may say no. " +
	"When a tool asks for the user's email address, use the one in what you know about the user; don't search for it."

// fileToolsNote joins the system prompt on a file turn that offers the
// file tools, in "auto" mode (see fileToolsNoteFor). It tells the model
// when to reach for them: when the excerpts from search don't hold enough.
const fileToolsNote = "When the excerpts below aren't enough, you may read whole files with read_file, " +
	"list folders with list_folder, find every matching line with grep, and search again in other words with search_files."

// tableNote follows the file tools note on a file turn that offers
// analyze_table. Search puts a sheet's rows in the prompt as excerpts, and
// a model that sees "Amount EUR 64.50" on a dozen rows will add them up
// itself and get the total wrong; the note sends it to the tool, which
// reads every row and adds exactly.
const tableNote = " For a total, a count, an average, the largest or the smallest over a CSV or Excel file, " +
	"call analyze_table; never add up rows yourself."

// exploreNote takes fileToolsNote's place when [index] retrieval is
// "agentic". No excerpts sit in the prompt, so it tells the model to look
// for itself, in the order that finds things fastest, and carries the rule
// on citing that citeRule carries in "auto" mode. The two-or-three-rounds
// limit keeps a small model from searching until it runs out of rounds.
const exploreNote = "To answer from the user's files, look in them first: call search_files, which finds passages " +
	"by meaning and by words, or grep for an exact name or phrase; use list_folder to see what a folder holds. " +
	"Then read_file the files that matter, and answer. Stop after two or three rounds of tool calls. " +
	"search_files numbers each excerpt: cite the ones you use by their number in square brackets, like [1]. " +
	"Never invent a file, a quote or a citation. If what you find doesn't answer the question, say so."

// webFallbackNote follows toolsNote on a turn that offers both web_search
// and a file tool. A real turn showed why. Asked "help me understand btop
// with some simple commands", a small model grepped the user's folders,
// found only pages that name btop in passing, never called web_search,
// and answered with flags btop doesn't have. The note tells it to go to
// the web when the files come up empty, and not to invent flags or
// versions.
const webFallbackNote = "When the user's files don't answer the question, because a search, grep or read " +
	"found nothing on it, call web_search before you answer from memory. " +
	"Never make up a command's flags or options, or a version number: look them up, or say you don't know."

// webNote follows toolsNote on every turn that offers web_search, the
// direct route included. A real turn showed why. Asked what the words of
// a song meant, a question the router sent direct, the model knew the
// song only in part and told the user it had no web search, while merud
// had one ready. A model trained months ago doesn't know it is missing a
// fact, so the note names the kinds of fact it most often gets wrong.
const webNote = "When you aren't sure of a fact, such as a song, a film, a book, a person, a product, " +
	"a place or anything that may have changed, call web_search before you answer, and cite the pages you use. " +
	"Never tell the user you can't search the web."

// webFetchNote follows webNote on a turn that offers web_fetch too. A real
// turn showed why. Asked for the latest news on a site, the model searched,
// held the link to the site's top stories, and said it had no tool that
// could fetch the site. Asked about a browser, it said it had none. webNote
// spoke only of search.
const webFetchNote = "web_fetch is your browser: call it to read a page, such as the best search result " +
	"when the user wants the latest news from a site. " +
	"Never tell the user you have no browser or can't read a web page."

// noteFor returns the tools note for a turn that offers specs: toolsNote
// when any is a tool other than the file tools: an MCP tool, an A2A
// skill, a local command, or a built-in such as datetime; and "" when the
// turn offers only file tools, or none. The file tools get a note of their
// own; see fileToolsNoteFor.
//
// A local command needs no note of its own. Its description, from its
// [[commands]] entry, says what program it runs. A separate note for the
// cmd. tools never reached a prompt with the default config, since every
// route offers datetime, and turning it on changed no answer on the
// benchmark's command questions (issue #135), so it went.
//
// When specs hold web_search, webNote follows toolsNote, with webFetchNote
// when they hold web_fetch too, and when they hold a file tool as well,
// webFallbackNote follows that. Both depend only on
// which tools the turn offers, not on the question, so they stay the same
// from one such turn to the next and sit with the other parts Ollama
// reuses (see budget.go). Since every route offers web_search while
// config allows it, the note is the same on nearly every turn. web_fetch
// alone doesn't bring either note: with no search, the model would have
// to guess a URL, and web_fetch asks the user before it fetches a URL that
// no search result gave.
//
// When specs reach more than one of the user's own data sources, the
// sources note from sourcesNote comes last (see there).
func noteFor(specs []engine.ToolSpec) string {
	note := toolsNoteFor(specs)
	if src := sourcesNote(specs); src != "" && note != "" {
		note += " " + src
	}
	return note
}

// toolsNoteFor returns toolsNote with the web lines that suit specs, as
// noteFor's comment describes, or "" when specs hold no tool.
func toolsNoteFor(specs []engine.ToolSpec) string {
	var other, files, web, fetch bool
	for _, s := range specs {
		switch {
		case builtin.IsFileTool(s.Name):
			files = true
		default:
			other = true
			switch s.Name {
			case builtin.WebSearch:
				web = true
			case builtin.WebFetch:
				fetch = true
			}
		}
	}
	webLines := webNote
	if fetch {
		webLines += " " + webFetchNote
	}
	// A switch with no value after the keyword runs the first case whose
	// test is true, so the web line wins over the plain toolsNote.
	switch {
	case web && files:
		return toolsNote + " " + webLines + " " + webFallbackNote
	case web:
		return toolsNote + " " + webLines
	case other:
		return toolsNote
	}
	return ""
}

// sourcesNote returns the line that tells the model where the user's own
// data sits, when specs reach more than one such place: the indexed files,
// Apple Notes, and each MCP server, such as google or obsidian. It returns
// "" for one place or none, and for web tools, commands and A2A agents,
// which hold no record of the user's own life.
//
// A real turn showed why. Asked what a recent hotel stay cost, the model
// searched the user's old expense folders, answered from a stay ten months
// back, and never looked at mail, where the receipt from last week sat. The
// line names every place and says to search newest first for "last" or
// "recent". It depends only on the tools offered, so it stays with the
// parts of the prompt Ollama reuses.
func sourcesNote(specs []engine.ToolSpec) string {
	var files, notes bool
	var servers []string
	for _, s := range specs {
		switch {
		case builtin.IsFileTool(s.Name):
			files = true
		case builtin.IsNotesTool(s.Name):
			notes = true
		case toolKind(s.Name) == dispatch.KindMCP:
			server, _, _ := strings.Cut(s.Name, ".")
			if !slices.Contains(servers, server) {
				servers = append(servers, server)
			}
		}
	}
	// Sorting keeps the line the same whatever order the tools come in.
	slices.Sort(servers)
	var places []string
	if files {
		places = append(places, "the user's files")
	}
	if notes {
		places = append(places, "Apple Notes")
	}
	for _, s := range servers {
		places = append(places, "the "+s+" tools")
	}
	if len(places) < 2 {
		return ""
	}
	return "The user's own records sit in several places here: " + joinAnd(places) + ". " +
		"For a question about the user's own life, such as a trip, a purchase, a meeting or a message, " +
		"check each place that could hold the answer before you answer or say it isn't there. " +
		"When the question says last, latest or recent, search by date, newest first, and answer from the newest match."
}

// joinAnd joins items with commas and a final "and": "a", "a and b",
// "a, b and c".
func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// offersWebSearch reports whether specs hold the web_search tool.
func offersWebSearch(specs []engine.ToolSpec) bool {
	return slices.ContainsFunc(specs, func(s engine.ToolSpec) bool { return s.Name == builtin.WebSearch })
}

// fileToolsNoteFor returns the note on the file tools for a turn that
// offers specs: fileToolsNote, or exploreNote with agentic retrieval, when
// fileTurn is true and specs hold a file tool, with tableNote after it when
// specs hold analyze_table; "" otherwise. fileTurn comes from aboutFiles.
//
// A turn that isn't about files, such as a web question, gets no note even
// when it offers the file tools. Its prompt stays shorter, and the model
// isn't told to go looking in the user's folders for an answer that lives
// on the web or in their mail.
func (a *Agent) fileToolsNoteFor(specs []engine.ToolSpec, fileTurn bool) string {
	if !fileTurn || !slices.ContainsFunc(specs, func(s engine.ToolSpec) bool { return builtin.IsFileTool(s.Name) }) {
		return ""
	}
	note := fileToolsNote
	if a.agentic {
		note = exploreNote
	}
	if slices.ContainsFunc(specs, func(s engine.ToolSpec) bool { return s.Name == builtin.AnalyzeTable }) {
		note += tableNote
	}
	return note
}

// ToolRunner lists the tools the model may use and runs the calls it makes.
// merud passes *dispatch.Dispatcher, the one path every tool call takes
// (AGENTS.md, non-negotiable 4); tests pass a fake.
type ToolRunner interface {
	// Tools returns the allowed tools' schemas, as the model sees them.
	Tools() []engine.ToolSpec
	// Dispatch runs one call and says how it ended. It never fails: a call
	// that couldn't run comes back as an outcome other than "ok", with a
	// Result the model can read.
	Dispatch(ctx context.Context, c dispatch.Call) (dispatch.Result, dispatch.Outcome)
	// Asks reports whether a call to the named tool would ask the user
	// first.
	Asks(name string) bool
	// Refresh lists each connected tool server's tools again, gives each
	// server that isn't connected one try, and returns when all of that has
	// ended. Handle calls it once per turn that offers tools, before it
	// lists them.
	Refresh(ctx context.Context)
	// Servers reports each tool source's state; Handle reads it for the
	// servers that wait for the user to sign in (see signin.go).
	Servers() []rpc.ServerInfo
}

// turn holds what the rounds need to know about the turn they run in.
// Handle fills it in as the turn goes.
type turn struct {
	// model is the turn's answer model and noThink its think setting,
	// picked once when the turn starts: the main model, or a local one when
	// the user said no to sending the turn off the machine (see
	// consent.go). Every step of the turn reads these, never a.Main(), so a
	// model switch during the turn doesn't split it between two models.
	model   string
	noThink bool
	// tier is where model fills in: "main", "fast" when the router gave
	// the turn to the fast model, or "large" when the user asked for it.
	// noFast keeps the fast model away from a turn that escalated. See
	// pick.go.
	tier   string
	noFast bool
	// keptHere, when set, is the notice that the turn answered on this
	// computer instead of at its endpoint, and why; see consent.go.
	keptHere string
	// saved lists the files write_file wrote this turn, in order, for the
	// links savedLinks adds under the answer.
	saved  []savedFile
	sess   *transcript.Session
	source rpc.Source
	// scope is where the user let the turn look, one of the rpc.Scope
	// constants; see scope.go.
	scope string
	// images are the bytes of the images the question carried, for the
	// question's message; nil for none. See images.go.
	images [][]byte
	// similar holds the indexed images like the first attached one, found
	// before the model runs; empty for a turn with no image or no image
	// search. See similar.go.
	similar fileHits
	traceID string
	emit    func(rpc.Event) error
	approve rpc.ApproveFunc
	// rounds counts the model calls so far. The turn span and metric
	// report it as the turn's iterations.
	rounds int
	// calls counts the tool calls so far, to number their IDs.
	calls int
	// viewed counts the view_image calls that may show the model a
	// picture this turn, up to maxViewed; see runCalls.
	viewed int
	// blind names the answer model when it can't look at pictures, for
	// the notice under an answer that names some; "" when it can, or when
	// the turn never got as far as its tool list. See withoutViewing.
	blind string
	// called holds the name of each tool the turn called, whatever the
	// outcome, for the check on answers that say they called one; see
	// toolClaims.
	called []string
	// tried holds each call the model made, in call order, with how it
	// ended, for the words of a turn that used every round; see capAnswer.
	tried []triedCall
	// webDenied is true once the turn has told the model it does have web
	// tools; see nudgesWebDenial. A turn gets one such nudge.
	webDenied bool
	// webFailed is true once a web_search or web_fetch call of this turn
	// ended in anything but ok. The model may then fairly say it couldn't
	// read the web, so nudgesWebDenial stays out of it.
	webFailed bool
	// planNudged is true once the turn has asked the model to take the step
	// it announced; see planNudge. A turn gets one nudge.
	planNudged bool
	// succeeded counts the calls that ended "ok" and could have changed
	// something: every call but a built-in that only reads (see
	// builtin.ReadOnly). A turn where it stays 0 changed nothing, so Handle
	// checks its answer for a claim that it did; see claimsAction. A real
	// turn ran grep three times, wrote nothing, and answered "I've fixed
	// all instances in the HTML file"; when every success counted, the
	// greps hid the claim.
	succeeded int
	// question is what the user typed, for dispatch.Call.Question: see
	// userWords.
	question string
	// seen maps each call the turn ran, by callKey, to the result the
	// model read, so a repeat gets the same result without running again.
	// Only converse's goroutine touches it, so it needs no lock.
	seen map[string]string
	// repeats counts the calls the model repeated this turn. At maxRepeats
	// the turn stops offering tools.
	repeats int
	// shortened counts the earlier tool results fitWindow cut short to
	// keep the prompt inside the context window this turn.
	shortened int
	// windowFull is true once fitWindow couldn't make the next prompt
	// fit; the turn then offers no more tools.
	windowFull bool
	// emptyRetry is true once the turn has asked the model a second time
	// after a round with no text (see retriesEmpty). A turn does it once.
	emptyRetry bool
	// outputRetry is true once the turn has run a round again because
	// Ollama couldn't read what the model wrote (see retriesOutput). A turn
	// does it once, apart from the empty-reply retry.
	outputRetry bool
	// noTools names the answer model when the turn dropped its tools
	// because that model can't call them, and "" otherwise; see
	// notools.go.
	noTools string
	// badCalls counts the tool calls the model wrote this turn that Meru
	// couldn't run as written; see malformed.go.
	badCalls int
	// skills is the registry the turn read, nil for none. A call named
	// after one of its skills gets a hint back; see skillHint.
	skills *skills.Registry
	// offer is the tools the current round offers, which skillHint reads.
	// converse sets it before each round.
	offer []engine.ToolSpec
	// job is the scheduled job this turn runs for, and skill the skill it
	// names; both "" for a question someone asked. See Handle.
	job, skill string
	// handoff is what a Continue turn's model reads in place of a
	// question: the last turn's question and its tool calls; "" on any
	// other turn. See continue.go.
	handoff string
	// webFirst says why the turn went to the web before the model's first
	// round: webFirstAsked, webFirstNamed, or "" for no reason.
	webFirst string
	// web holds what the turn's web calls brought back, for the assistant
	// line's notes; see webnotes.go. Only runCalls adds to it, after its
	// calls end, so it needs no lock.
	web []webHit

	// mu guards cites, which the calls of one round, each in its own
	// goroutine, count up at the same time, and read and readChars.
	mu sync.Mutex
	// cites counts the citation numbers handed out so far: to the
	// excerpts in the prompt, then to those tools return (see nextCites).
	cites int
	// read holds what the turn showed the model that the user didn't write
	// as an answer: each successful tool result, the excerpts and memories
	// in the prompt, the question and the user's earlier messages. The
	// amounts check compares the answer's money amounts against it (see
	// amounts.go). readChars is its length, capped at maxReadChars;
	// readTools counts the successful tool results in it. sawPicture is
	// true once a tool returned a picture, such as view_image on a receipt:
	// its amounts reach the model as pixels, not text, so the check can't
	// tell read from made up, and stays quiet.
	read       []string
	readChars  int
	readTools  int
	sawPicture bool
	// outside says the chat has read content from outside the machine:
	// set from the transcript when the turn starts, and after any round
	// whose calls brought some in (see outside.go). Every call carries it
	// to dispatch, which then makes a tool that asks ask every time. Only
	// the turn's own goroutine reads and writes it: runCalls reads it
	// before its goroutines start and sets it after they end.
	outside bool
	// chatLinks holds the links earlier turns' tool results and the
	// user's lines hold, read from the transcript when the turn starts,
	// for the check on made-up links (see links.go).
	chatLinks map[string]bool
	// lastRoute is the route the chat's last answered turn took, read
	// from the transcript when the turn starts; "" in a new chat. A
	// question the router is unsure of keeps it (see unsure.go).
	lastRoute string
	// stopped is how many tool calls the chat's last question made when
	// it stopped before it answered, read from the transcript when the
	// turn starts; 0 otherwise (see stopped.go).
	stopped int
	// skillTools are the tools the picked skills name, set in respond;
	// the catalog keeps their groups in full (see catalog.go).
	skillTools []string
	// deferred holds, by group, the tools the catalog listed by name
	// only; a load_tools call moves a group from here into the offer.
	deferred map[string][]engine.ToolSpec
	// copiedNote says the model wrote one of Meru's own notes, such as a
	// record of tool calls, into its answer, and Meru cut it.
	copiedNote bool
	// wroteFiles counts the turn's successful write_file and edit_file
	// calls, for the check on answers that say they made a file (see
	// claimsFileWork).
	wroteFiles int
	// sources holds every excerpt the turn has shown the model, numbered,
	// for the "sources" event. runTools adds the ones tools return.
	sources []rpc.Citation
}

// nextCites reserves n citation numbers and returns the first. runTools
// hands it to dispatch through the context, so a tool such as search_files
// numbers its excerpts after the prompt's and after any other call's, and
// the model's [n] marks name one excerpt across the whole turn.
func (t *turn) nextCites(n int) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	first := t.cites + 1
	t.cites += n
	return first
}

// userWords returns question, then each earlier question of the user's in
// history, newest first, one per line. It holds only what the user typed:
// never the prompt's excerpts, memories or tool results, where a URL could
// come from a file or a web page instead of the user. web_fetch's guard
// reads it to tell a URL the user gave from one the model made up.
func userWords(question string, history []engine.Message) string {
	words := []string{question}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == engine.RoleUser {
			words = append(words, history[i].Content)
		}
	}
	return strings.Join(words, "\n")
}

// toolSpecs returns the tool schemas to offer on route: every tool the
// ToolRunner allows on "tools" and "search+tools"; on "search", the file
// tools, the local commands that don't ask first, and the tools every
// route gets; on "direct", the tools every route gets alone; and nil when
// tools are off. A model can't call a tool it hasn't seen, and the prompt
// stays shorter (ARCHITECTURE.md, "Who decides what").
//
// Every route gets datetime and about_meru, and web_search and web_fetch
// while web_search is on; see everyRoute.
//
// "search" gets the file tools because a question such as "write about
// everything in my work folder" lands there, and ten excerpts can't cover
// a folder. The tools only read what search could already reach. It gets
// the commands that don't ask because the user declared them to report on
// something, and a question such as "what changed in the meru repo this
// week?" lands on "search" when meru is an indexed folder. A command that
// asks first changes something, so it waits for a tools route.
func (a *Agent) toolSpecs(route string) []engine.ToolSpec {
	if a.tools == nil {
		return nil
	}
	all := a.tools.Tools()
	if route == "tools" || route == "search+tools" {
		return all
	}
	webOn := offersWebSearch(all)
	var specs []engine.ToolSpec
	for _, s := range all {
		switch {
		case everyRoute(s.Name, webOn):
			specs = append(specs, s)
		case route == "search" && (builtin.IsFileTool(s.Name) ||
			(toolKind(s.Name) == dispatch.KindCommand && !a.tools.Asks(s.Name))):
			specs = append(specs, s)
		}
	}
	return specs
}

// everyRoute reports whether the tool called name goes with every route,
// "direct" included: datetime and about_meru always, and web_search and
// web_fetch when webOn says config allows web_search, which takes both
// [builtin] tools and [web] searxng_url. datetime is there because "what
// day is Christmas?" routes direct, and about_meru because "which model
// are you?" does too.
//
// The web tools joined every route after a real turn. Asked what the words
// of a song meant, the router sent the question direct with confidence
// 0.97, and direct offered no web tool. The model knew the song only in
// part, called the web-research skill as if it were a tool, and then told
// the user it couldn't search the web. A question the router takes for
// general knowledge is often one a model half knows; with the web tools on
// offer, it can check. Both schemas are short. web_fetch without
// web_search stays off, since the model would have to guess a URL.
func everyRoute(name string, webOn bool) bool {
	return builtin.EveryRoute(name) || (webOn && builtin.IsWebTool(name))
}

// schemaChars returns the size of the tool schemas in characters: each
// tool's name, description and argument schema. Divided by four, it gives
// the rough token count the context-budget metric records.
func schemaChars(specs []engine.ToolSpec) int {
	n := 0
	for _, s := range specs {
		n += utf8.RuneCountInString(s.Name) + utf8.RuneCountInString(s.Description) + utf8.RuneCount(s.Parameters)
	}
	return n
}

// toolKind says which kind of source a tool's full name points at:
// "a2a.<agent>.<skill>" is an A2A agent, "cmd.<name>" a local command,
// "<server>.<tool>" an MCP server, and a name with no dot a built-in tool.
func toolKind(name string) string {
	switch {
	case strings.HasPrefix(name, "a2a."):
		return dispatch.KindA2A
	case strings.HasPrefix(name, "cmd."):
		return dispatch.KindCommand
	case strings.Contains(name, "."):
		return dispatch.KindMCP
	default:
		return dispatch.KindBuiltin
	}
}

// maxRepeats is how many repeated calls a turn allows before it stops
// offering tools. A model that asks for the same thing a second time has
// ignored the note that the first repeat carried, so a third ask is
// unlikely to go better.
const maxRepeats = 2

// The notes a repeated call's result carries, after the earlier result.
const (
	repeatNote = "[Meru didn't run this call again: you made the same call earlier in this answer, " +
		"and the result above is the one it gave. Use it, or call a different tool.]"
	lastRepeatNote = "[Meru didn't run this call again: you made the same call earlier in this answer, " +
		"and the result above is the one it gave. Tools are off for the rest of this answer: answer now with what you have.]"
)

// converse runs the turn's rounds (ARCHITECTURE.md, "Agent loop", steps 3
// to 5). Each round streams one answer from the main model with specs on
// offer. When the model calls tools, converse runs them through runRound,
// adds the calls and their results to msgs, and starts the next round. The
// turn ends when the model answers without calling a tool.
//
// The last round a.maxRounds allows offers no tools, so the model has to
// answer with what it has. So does every round after the model has
// repeated a call maxRepeats times. With no specs, a turn has one round.
// A round that ends the turn with no text gets one more try when the turn
// has a round left: see retriesEmpty. So does a round whose output Ollama
// couldn't read: see retriesOutput.
//
// It returns the final round's text and stop reason, with the usage
// counters summed over every round and the time of the turn's first text
// token. It fails when a model call fails, when emit fails, or when ctx
// ends; the reply then holds the text the failed round streamed. A round
// whose output Ollama couldn't read, with no retry left, fails with an
// error that wraps engine.ErrModelOutput, and Handle ends the turn
// endBadOutput.
func (a *Agent) converse(ctx context.Context, t *turn, msgs []engine.Message, specs []engine.ToolSpec) (reply, error) {
	var total reply
	// base is where the turn's tool rounds start in msgs; fitWindow
	// shortens results from there on and leaves the rest alone.
	base := len(msgs)
	// nudge is true for the round that retries one whose output Ollama
	// couldn't read. That round's call alone carries outputNudge.
	nudge := false
	for {
		t.rounds++
		start := time.Now()
		offer := specs
		if t.rounds >= a.maxRounds || t.repeats >= maxRepeats || t.windowFull {
			offer = nil
		}
		call := msgs
		// The last round of a turn that had tools says why they're gone.
		// Without it, a real turn that held the receipt it needed by round
		// five spent its last round writing "Let me check your email more
		// broadly" and ended capped with no answer.
		if len(specs) > 0 && t.rounds >= a.maxRounds {
			call = slices.Concat(msgs, []engine.Message{{Role: engine.RoleUser, Content: lastRoundNote}})
		}
		if nudge {
			// slices.Concat builds a new slice, so msgs keeps no nudge for
			// the rounds after this one.
			call = slices.Concat(call, []engine.Message{{Role: engine.RoleUser, Content: outputNudge}})
			nudge = false
		}
		t.offer = offer
		rep, err := a.answer(ctx, t, call, offer, t.emit)
		total.add(rep)
		if err != nil {
			total.text = rep.text
			if !errors.Is(err, engine.ErrModelOutput) {
				return total, err
			}
			a.malformed(ctx, t, rep.model, whyUnreadable)
			retry := a.retriesOutput(ctx, t)
			// Ollama's own words go to the log, never to the chat. The
			// model name comes from config, so it is one of a few values.
			a.log.WarnContext(ctx, "ollama couldn't read the model's output", "model", rep.model,
				"round", t.rounds, "retry", retry, "err", err)
			if !retry {
				return total, err
			}
			t.outputRetry = true
			// The user has read the failed round's text, if any. A blank
			// line keeps the retry's text from running on from it.
			if strings.TrimSpace(rep.text) != "" {
				if err := t.emit(rpc.Event{Type: rpc.EventToken, Text: "\n\n"}); err != nil {
					return total, err
				}
			}
			nudge = true
			continue
		}
		// Count the calls Meru can't run as written: a tool this round
		// didn't offer, or arguments that aren't a JSON object.
		a.checkCalls(ctx, t, rep.model, rep.calls, offer)
		// A model that calls a tool when none was offered gets no call
		// run: the round is its answer.
		if len(rep.calls) == 0 || len(offer) == 0 {
			a.log.DebugContext(ctx, "round finished", "round", t.rounds, "tool_calls", 0,
				"ms", time.Since(start).Milliseconds())
			// Meru's own notes, copied by the model, never count as an
			// answer: cut them before the checks below, so a reply that held
			// only a plan and a copied note gets the plan nudge.
			if cut := withoutMeruNotes(rep.text); cut != strings.TrimSpace(rep.text) {
				a.log.WarnContext(ctx, "the model copied one of Meru's notes into its answer; cut it", "round", t.rounds)
				// The client already showed the copy as it streamed, so the
				// answer gets a notice too (see copiedNoteNotice).
				t.copiedNote = true
				rep.text = cut
				total.text = cut
			}
			if a.retriesEmpty(t, rep) {
				return a.retryEmpty(ctx, t, msgs, total, emptyNudge)
			}
			// A model that says it has no web tools while they're on offer
			// gets one nudge, with those tools still on offer.
			if a.nudgesWebDenial(t, rep, offer) {
				t.webDenied = true
				if err := t.emit(rpc.Event{Type: rpc.EventToken, Text: "\n\n"}); err != nil {
					return total, err
				}
				msgs = append(msgs,
					engine.Message{Role: engine.RoleAssistant, Content: rep.text},
					engine.Message{Role: engine.RoleUser, Content: webDenialNudge})
				a.log.DebugContext(ctx, "the model denied having web tools; telling it they're on offer", "round", t.rounds)
				continue
			}
			// A model that had tools and announced a step instead of
			// taking it gets one nudge, with its tools still on offer.
			if a.nudgesPlan(t, rep, offer) {
				t.planNudged = true
				if err := t.emit(rpc.Event{Type: rpc.EventToken, Text: "\n\n"}); err != nil {
					return total, err
				}
				msgs = append(msgs,
					engine.Message{Role: engine.RoleAssistant, Content: rep.text},
					engine.Message{Role: engine.RoleUser, Content: planNudge})
				a.log.DebugContext(ctx, "the model only planned; asking it to act", "round", t.rounds)
				continue
			}
			// A model whose tools went off still asked for some: its text
			// is likely a plan, such as "I'll read the top four articles",
			// with no answer after it. See retriesDropped.
			if a.retriesDropped(t, rep, offer) {
				if strings.TrimSpace(rep.text) != "" {
					if err := t.emit(rpc.Event{Type: rpc.EventToken, Text: "\n\n"}); err != nil {
						return total, err
					}
				}
				return a.retryEmpty(ctx, t, msgs, total, droppedNudge)
			}
			total.text, total.doneReason = rep.text, rep.doneReason
			return total, nil
		}

		// The model reads its own calls back before their results, as
		// Ollama's chat format expects.
		newest := len(msgs)
		msgs = append(msgs, engine.Message{Role: engine.RoleAssistant, Content: rep.text, ToolCalls: rep.calls})
		results, err := a.runRound(ctx, t, rep.calls)
		if err != nil {
			return total, err
		}
		msgs = append(msgs, results...)
		// A round that loaded a server from the catalog puts its tools on
		// offer from the next round. slices.Concat builds a new slice, so
		// the caller's specs stay as they were.
		if more := t.loadGroups(rep.calls); len(more) > 0 {
			specs = slices.Concat(specs, more)
			a.log.DebugContext(ctx, "loaded tools from the catalog", "round", t.rounds, "tools", len(more))
		}
		if a.fitWindow(ctx, t, msgs, base, newest, rep.usage.PromptTokens, specs) {
			t.windowFull = true
		}
		a.log.DebugContext(ctx, "round finished", "round", t.rounds, "tool_calls", len(rep.calls),
			"ms", time.Since(start).Milliseconds())
	}
}

// retriesEmpty says whether converse should ask the model once more after
// rep, a round that ended the turn with no text. A thinking model can spend
// a whole round reasoning and then stop with nothing to show. A real turn
// ran web_search and got eight good results; the next round held 205
// tokens of hidden thinking and no answer, and the user read "Sorry, I
// couldn't answer that." with seven rounds left. Asked again, the same
// question worked.
//
// It says yes once per turn, only when the turn has a round left, and never
// after a round that stopped at the token cap: a model that thought until
// max_output_tokens ran out would likely do it again, and the user would
// wait twice as long for the same apology. A turn out of time never gets
// here, because its last round fails with the deadline's error.
func (a *Agent) retriesEmpty(t *turn, rep reply) bool {
	return strings.TrimSpace(rep.text) == "" && rep.doneReason != "length" &&
		!t.emptyRetry && t.rounds < a.maxRounds
}

// nudgesPlan says whether converse should ask the model to take the step
// its reply rep only announced: the round offered tools and the model
// called none, the text only plans (plansOnly), the turn has a round left,
// and it hasn't been nudged yet.
func (a *Agent) nudgesPlan(t *turn, rep reply, offer []engine.ToolSpec) bool {
	return len(offer) > 0 && len(rep.calls) == 0 && !t.planNudged &&
		t.rounds < a.maxRounds && plansOnly(rep.text)
}

// retriesDropped says whether converse should ask the model once more
// after rep, a round that offered no tools and still called some. The
// turn turned its tools off, because the prompt filled the context window
// (fitWindow) or the model repeated itself, and the model didn't know.
// In a real turn it wrote "I'll pull the full text of the top 4 articles"
// with five calls that couldn't run, and the user read that plan as the
// answer. It shares the one retry a turn gets with retriesEmpty, and
// needs a round left.
func (a *Agent) retriesDropped(t *turn, rep reply, offer []engine.ToolSpec) bool {
	return len(rep.calls) > 0 && len(offer) == 0 && rep.doneReason != "length" &&
		!t.emptyRetry && t.rounds < a.maxRounds
}

// droppedNudge is the message the retry after dropped calls adds, for
// that one call, as emptyNudge does.
const droppedNudge = "Tools are off for the rest of this answer, so the calls you just made didn't run. " +
	"Write the answer now from the tool results above and what you know. Don't call a tool."

// emptyNudge is the message the empty-reply retry adds after the turn's
// messages. It goes in as a user message, because some models' chat
// templates accept a system message only in first place (see
// buildMessages). It lives only in that one model call. The transcript
// never records it, so the session's history holds only what the user typed.
const emptyNudge = "Answer the question now in plain text, from the tool results above " +
	"and what you know. Don't call a tool."

// retryEmpty makes the one retry that retriesEmpty allows. It calls the
// model with msgs, the turn so far, plus emptyNudge, and offers no tools,
// so the model has to answer in text. The empty round's hidden thinking
// stays out: feeding it back would hand the model its own dead end.
//
// It returns total, the turn's stats so far, with this call's usage added
// and its text and stop reason as the turn's. When this call is empty too,
// Handle ends the turn with the usual apology. It fails as answer does.
func (a *Agent) retryEmpty(ctx context.Context, t *turn, msgs []engine.Message, total reply, nudge string) (reply, error) {
	t.rounds++
	t.emptyRetry = true
	a.log.DebugContext(ctx, "asking the model once more, with no tools, to answer now", "round", t.rounds,
		"after_dropped_calls", nudge == droppedNudge)
	start := time.Now()
	// slices.Concat builds a new slice, so msgs itself doesn't change.
	nudged := slices.Concat(msgs, []engine.Message{{Role: engine.RoleUser, Content: nudge}})
	rep, err := a.answer(ctx, t, nudged, nil, t.emit)
	total.add(rep)
	total.text, total.doneReason = rep.text, rep.doneReason
	if errors.Is(err, engine.ErrModelOutput) {
		a.malformed(ctx, t, rep.model, whyUnreadable)
	}
	if err != nil {
		return total, err
	}
	a.checkCalls(ctx, t, rep.model, rep.calls, nil)
	a.log.DebugContext(ctx, "round finished", "round", t.rounds, "tool_calls", 0,
		"empty_retry", true, "ms", time.Since(start).Milliseconds())
	return total, nil
}

// retriesOutput says whether converse should run a round again after
// Ollama couldn't read what the model wrote (engine.ErrModelOutput). A real
// turn showed why. qwen3.6:35b on Ollama 0.34 wrote a malformed tool call,
// Ollama's tool-call parser sent "XML syntax error on line 8: element
// <function> closed by </parameter>" in the middle of the stream, and the
// user read that error as the answer. A model that slips once often gets
// the call right when asked again.
//
// It says yes once per turn, only when the turn has a round left and time
// to spend. This retry counts apart from the empty-reply one: each fixes a
// different slip, and max_rounds and turn_timeout still bound the turn.
func (a *Agent) retriesOutput(ctx context.Context, t *turn) bool {
	return !t.outputRetry && t.rounds < a.maxRounds && ctx.Err() == nil
}

// outputNudge is the message the retry after unreadable output adds after
// the turn's messages, for that one call. Like emptyNudge it goes in as a
// user message and never reaches the transcript. The retry offers the same
// tools the failed round did (none when it is the turn's last round), and
// the failed round's text and broken call stay out: feeding them back would
// show the model the mistake to copy.
const outputNudge = "Your last tool call didn't parse, so it didn't run. " +
	"Call the tool again with valid arguments, or answer in plain text."

// add folds one round's reply into r: the token counts and durations sum,
// firstToken and ttft keep the turn's first text, lastToken moves to the
// latest round that wrote text, and model becomes the latest round's. It leaves r.text alone; converse sets it from the final
// round.
//
// add has a pointer receiver (r *reply), so it changes the caller's reply
// instead of a copy.
func (r *reply) add(next reply) {
	r.usage.PromptTokens += next.usage.PromptTokens
	r.usage.OutputTokens += next.usage.OutputTokens
	r.usage.LoadDuration += next.usage.LoadDuration
	r.usage.PromptEvalDuration += next.usage.PromptEvalDuration
	r.usage.EvalDuration += next.usage.EvalDuration
	r.usage.TotalDuration += next.usage.TotalDuration
	if r.firstToken.IsZero() {
		r.firstToken = next.firstToken
		r.ttft = next.ttft
	}
	if !next.lastToken.IsZero() {
		r.lastToken = next.lastToken
	}
	if next.model != "" {
		r.model = next.model
	}
}

// runRound answers one round's tool calls and returns one RoleTool message
// per call, in call order. A call the model already made this turn, with
// the same name and arguments (see callKey), doesn't run again: its message
// holds the earlier result and repeatNote, or lastRepeatNote once the turn
// reaches maxRepeats. The rest run through runTools. A call that appears
// twice in one round runs once, and the second copy counts as a repeat.
//
// A repeat is not a tool call. It never reaches dispatch, runs nothing, and
// gets no "tool_call" event, transcript line or tool_calls row, so the
// audit log holds what ran and nothing else. Only a debug log line and the
// turn span's meru.turn.repeated_calls count record it. Running a repeat
// through dispatch would log a second call that did no new work, and would
// ask the user a second time for a call that asks first.
//
// It fails when runTools does.
func (a *Agent) runRound(ctx context.Context, t *turn, calls []engine.ToolCall) ([]engine.Message, error) {
	if t.seen == nil {
		t.seen = make(map[string]string)
	}
	keys := make([]string, len(calls))
	fresh := make([]bool, len(calls)) // true for a call to run now
	var run []engine.ToolCall
	for i, c := range calls {
		keys[i] = callKey(c)
		_, before := t.seen[keys[i]]
		if before || slices.Contains(keys[:i], keys[i]) {
			continue
		}
		fresh[i] = true
		run = append(run, c)
	}

	out := make([]engine.Message, len(calls))
	if len(run) > 0 {
		results, err := a.runTools(ctx, t, run)
		if err != nil {
			return nil, err
		}
		// results come back in the order of run, which keeps call order.
		j := 0
		for i := range calls {
			if fresh[i] {
				out[i] = results[j]
				t.seen[keys[i]] = results[j].Content
				j++
			}
		}
	}
	for i, c := range calls {
		if fresh[i] {
			continue
		}
		t.repeats++
		note := repeatNote
		if t.repeats >= maxRepeats {
			note = lastRepeatNote
		}
		a.log.DebugContext(ctx, "tool call repeated; handed back the earlier result",
			"tool", c.Name, "repeats", t.repeats, "tools_off", t.repeats >= maxRepeats)
		out[i] = engine.Message{Role: engine.RoleTool, ToolName: c.Name, Content: t.seen[keys[i]] + "\n\n" + note}
	}
	return out, nil
}

// callKey returns the text that tells one call from another: the tool's
// name and its arguments in canonical JSON. Decoding the arguments and
// encoding them again puts object keys in sorted order and drops spaces, so
// {"a":1, "b":2} and {"b":2,"a":1} match. Missing arguments count as {}.
// Arguments that aren't valid JSON are compared as they came.
func callKey(c engine.ToolCall) string {
	args := argsOf(c.Arguments)
	// any holds whatever the JSON decodes to; json.Marshal writes the keys
	// of a map in sorted order.
	var v any
	if err := json.Unmarshal(args, &v); err == nil {
		if b, err := json.Marshal(v); err == nil {
			args = b
		}
	}
	return c.Name + "\x00" + string(args)
}

// runTools runs one round's tool calls, the ones the model asked for,
// through runCalls, and returns one RoleTool message per call, in call
// order, for the model to read next round. It fails when runCalls does.
func (a *Agent) runTools(ctx context.Context, t *turn, calls []engine.ToolCall) ([]engine.Message, error) {
	ran, err := a.runCalls(ctx, t, calls, "")
	if err != nil {
		return nil, err
	}
	out := make([]engine.Message, len(ran))
	for i, r := range ran {
		out[i] = r.msg
	}
	return out, nil
}

// ranCall is one call runCalls ran: the RoleTool message the model reads,
// and how the call ended, one of the dispatch Outcome constants.
type ranCall struct {
	msg     engine.Message
	outcome string
}

// runCalls runs tool calls through dispatch, all at the same time, and
// returns what each gave, in call order. caller goes on each dispatch.Call:
// "" for the model's calls, dispatch.CallerMeru for the ones merud makes
// itself before the first round (see webfirst.go). Only the model's calls
// that end "ok" count in t.succeeded, the count that backs a claim of an
// action (see honest.go): a web search merud chose doesn't back "I sent
// the email".
//
// It gives each call an ID ("call-1", "call-2", ... across the turn, or the
// engine's own ID when it sent one) and sends a "tool_call" event for each
// before any runs. Each call then runs in its own goroutine and sends its
// "tool_result" event as it ends, so a quick call reports before a slow one.
// Dispatch writes the calls' transcript lines through Call.Append.
//
// A call that returns excerpts from the user's files, such as search_files,
// numbers them through t.nextCites, and its tool_result event carries them.
// Once every call has ended, runTools adds them to t.sources and sends a
// "sources" event with every source so far, which the clients read in
// place of the one before, so their Sources: list covers the excerpts the
// model found through tools.
//
// It fails when emit fails or ctx ends. Either way it waits for every call
// to return first, so no goroutine outlives the turn.
// A call named after a skill carries a hint for the model, from
// skillHint, which dispatch hands back in place of its usual refusal.
//
// Once every call has ended, runCalls adds what the web calls that
// succeeded brought back to t.web (see webHitsOf).
func (a *Agent) runCalls(ctx context.Context, t *turn, calls []engine.ToolCall, caller string) ([]ranCall, error) {
	ids := make([]string, len(calls))
	// capped marks each view_image call past the turn's limit on pictures.
	// The slots go out here, in call order, before any goroutine starts, so
	// the goroutines below only read their own mark and need no lock.
	capped := make([]bool, len(calls))
	for i, c := range calls {
		if c.Name == builtin.ViewImage {
			capped[i] = t.viewed >= maxViewed
			if !capped[i] {
				t.viewed++
			}
		}
		t.calls++
		t.called = append(t.called, c.Name)
		ids[i] = c.ID
		if ids[i] == "" {
			ids[i] = fmt.Sprintf("call-%d", t.calls)
		}
		ev := &rpc.ToolEvent{ID: ids[i], Name: c.Name, Kind: toolKind(c.Name), Args: c.Arguments}
		if err := t.emit(rpc.Event{Type: rpc.EventToolCall, Tool: ev}); err != nil {
			return nil, err
		}
	}

	// appendLine records a span and a debug line for each transcript line
	// dispatch writes, as it does for the agent's own lines.
	appendTo := func(l transcript.Line) error { return a.appendLine(ctx, t.sess, l) }
	// allowed names every tool config allows, for skillHint.
	allowed := a.offeredNames()
	// fence names the tools the model's calls may reach on a turn whose
	// scope the user picked: the round's offer, and nothing else. A scope
	// such as "My files" promises what the turn touches, and a model can
	// name a tool it wasn't shown. merud's own web-first calls aren't
	// fenced; the scope chose them. nil, on an auto turn, fences nothing
	// (see dispatch.Call.Offered).
	var fence []string
	if caller == "" && t.scope != rpc.ScopeAuto {
		// make with length 0 gives an empty, non-nil slice, so a round
		// that offered no tool still fences every call.
		fence = make([]string, 0, len(t.offer))
		for _, s := range t.offer {
			fence = append(fence, s.Name)
		}
	}

	// Every call in the round carries the chat's mark as it stood before
	// the round: the model asked for these calls before it saw any of
	// their results.
	outside := t.outside
	asks := a.asksFirst()

	// Each goroutine writes only its own slot of out and found, so they
	// need no lock.
	out := make([]engine.Message, len(calls))
	found := make([][]rpc.Citation, len(calls))
	outcomes := make([]string, len(calls))
	// errgroup.WithContext returns a group and a ctx that ends when any of
	// the group's functions returns an error. g.Go starts a function in a
	// new goroutine; g.Wait waits for all of them and returns the first
	// error.
	g, gctx := errgroup.WithContext(ctx)
	gctx = dispatch.WithCiteNumbers(gctx, t.nextCites)
	for i, c := range calls {
		g.Go(func() error {
			// A tool that takes a while, such as web_fetch installing its
			// page reader, sends a line through dispatch.Progress; it
			// reaches the client as a progress event with this call's ID.
			// emit is safe to call from these goroutines.
			cctx := dispatch.WithProgress(gctx, func(text string) {
				_ = t.emit(rpc.Event{Type: rpc.EventProgress, Text: text,
					Tool: &rpc.ToolEvent{ID: ids[i], Name: c.Name, Kind: toolKind(c.Name)}})
			})
			// A call past the limit still goes through dispatch, so it gets
			// its tool_calls row; view_image reads the mark and refuses.
			if capped[i] {
				cctx = builtin.WithViewCapped(cctx, maxViewed)
			}
			res, outcome := a.tools.Dispatch(cctx, dispatch.Call{
				ID:       ids[i],
				Name:     c.Name,
				Args:     argsOf(c.Arguments),
				Session:  t.sess.ID(),
				Question: t.question,
				Source:   t.source,
				Append:   appendTo,
				Approve:  t.approve,
				TraceID:  t.traceID,
				Caller:   caller,
				Hint:     skillHint(t.skills, c.Name, t.offer, allowed),
				Offered:  fence,
				// An incognito chat's calls get a tool_calls row without
				// their arguments or results; see dispatch.Call.
				Incognito: t.sess.Incognito(),
				Outside:   outside,
			})
			// res.Images, from view_image, rides on the tool message: the
			// model looks at the picture on its next round. Dispatch logged
			// res.Text alone.
			out[i] = engine.Message{Role: engine.RoleTool, ToolName: c.Name, Content: res.Text, Images: res.Images}
			found[i] = res.Sources
			outcomes[i] = outcome.Outcome
			return t.emit(rpc.Event{Type: rpc.EventToolResult, Tool: &rpc.ToolEvent{
				ID: ids[i], Name: c.Name, Kind: toolKind(c.Name),
				Outcome: outcome.Outcome, DurationMillis: outcome.Duration.Milliseconds(),
				Sources: res.Sources,
			}})
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	ran := make([]ranCall, len(calls))
	for i, o := range outcomes {
		ran[i] = ranCall{msg: out[i], outcome: o}
		// The goroutines have all ended, so this loop sees the calls in the
		// order the model made them.
		if caller == "" {
			t.tried = append(t.tried, triedCall{name: calls[i].Name, outcome: o})
		}
		// A call that ran brought its words in, even one that failed; a
		// denied or declined one brought nothing.
		if (o == dispatch.OutcomeOK || o == dispatch.OutcomeError) &&
			readsOutside(toolKind(calls[i].Name), calls[i].Name, calls[i].Arguments, a.outputDir, a.home, asks) {
			t.outside = true
		}
		if o != dispatch.OutcomeOK {
			t.webFailed = t.webFailed || builtin.IsWebTool(calls[i].Name)
			continue
		}
		t.noteRead(out[i].Content)
		t.mu.Lock()
		t.readTools++
		if len(out[i].Images) > 0 {
			t.sawPicture = true
		}
		t.mu.Unlock()
		if caller == "" && !builtin.ReadOnly(calls[i].Name) {
			t.succeeded++
		}
		if calls[i].Name == builtin.WriteFile || calls[i].Name == builtin.EditFile {
			t.wroteFiles++
			if name, link, ok := builtin.Written(out[i].Content); ok {
				t.saved = append(t.saved, savedFile{name: name, link: link})
			}
		}
		t.web = append(t.web, webHitsOf(calls[i].Name, out[i].Content)...)
	}
	// A call cut short by a cancelled turn still returns, with the
	// "cancelled" outcome; the turn stops here instead of asking the model
	// again.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := t.addSources(found); err != nil {
		return nil, err
	}
	return ran, nil
}

// addSources adds the excerpts one round's calls returned to t.sources,
// in number order, and sends a "sources" event with them all. A round
// whose calls returned none sends nothing. It fails only when emit does.
func (t *turn) addSources(found [][]rpc.Citation) error {
	added := false
	for _, f := range found {
		if len(f) > 0 {
			t.sources = append(t.sources, f...)
			added = true
		}
	}
	if !added {
		return nil
	}
	// Calls that ran at the same time took their numbers in the order they
	// asked, not call order, so sort by number.
	slices.SortFunc(t.sources, func(x, y rpc.Citation) int { return x.N - y.N })
	return t.emit(rpc.Event{Type: rpc.EventSources, Sources: slices.Clone(t.sources)})
}

// argsOf returns a call's arguments, or an empty JSON object when the model
// sent none, since dispatch expects an object.
func argsOf(args json.RawMessage) json.RawMessage {
	if len(args) == 0 {
		return json.RawMessage(`{}`)
	}
	return args
}
