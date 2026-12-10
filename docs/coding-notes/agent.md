# agent

**Code:** `internal/agent/` (`doc.go`, `agent.go`, `tools.go`, `honest.go`, `amounts.go`, `rewrite.go`, `thanks.go`, `unsure.go`, `stopped.go`, `catalog.go`, `outside.go`, `links.go`, `profile.go`, `recall.go`, `skills.go`, `earlier.go`, `scope.go`, `images.go`, `webfirst.go`, `webnotes.go`, `self.go`, `signin.go`, `webfirst_test.go`, `webturn_test.go`, `images_test.go`, `agent_test.go`, `tools_test.go`, `files_test.go`, `about_test.go`, `agentic_test.go`, `search_test.go`, `observe_test.go`, `usage_test.go`, `profile_test.go`, `recall_test.go`, `skills_test.go`, `earlier_test.go`, `chats_test.go`, `skills_integration_test.go`, `e2e_test.go`, `emptyreply_test.go`, `honest_test.go`, `amounts_test.go`, `rewrite_test.go`, `thanks_test.go`, `unsure_test.go`, `stopped_test.go`, `catalog_test.go`, `outside_test.go`, `links_test.go`, `signin_test.go`, `failed_test.go`, `self_test.go`)
**Milestone:** v0.1; search in v0.2; tool rounds and usage in v0.3; the profile, recall, skills and earlier conversations in v0.4
**Architecture:** [Agent loop](../../ARCHITECTURE.md#agent-loop), [A question, end to end](../../ARCHITECTURE.md#a-question-end-to-end), [Who decides what](../../ARCHITECTURE.md#who-decides-what), [Retrieval](../../ARCHITECTURE.md#retrieval)

## What it does

`agent` runs one turn: the work between "a question arrived" and "the answer
is saved". `merud` hands `Agent.Handle` to the socket server, and the server
calls it once per question.

The router picks a route, and the route decides whether the turn looks in
your files first and whether the model may call tools:

| Route | Searches your files? | Offers tools? |
| --- | --- | --- |
| `direct` | no, unless the question names an indexed folder | only `datetime` and `about_meru` |
| `search` | yes | only the four file tools, `datetime`, `about_meru` and the local commands that don't ask |
| `tools` | yes (the router sends some file questions here, see below) | yes |
| `search+tools` | yes | yes |

With `[index] retrieval = "agentic"` no route searches first. The routes keep
the tools the table gives them, and the model finds text in your files with the
file tools: `search_files`, `grep`, `list_folder` and `read_file`.

Some turns also search the web before the model's first round: a question that
asks for the web or gives a URL, and one that names a thing your files don't
cover. See [Web first](#web-first-webfirstgo-webnotesgo).

A turn with no tools makes one model call. A turn with tools runs in
**rounds**: each round is one model call, and a round in which the model calls
tools runs them and starts another. The turn ends when the model answers
without calling a tool, or at the round cap.

## The picture

```mermaid
sequenceDiagram
    participant S as rpc server
    participant A as Agent.Handle
    participant T as transcript
    participant R as Router
    participant F as Engine (fast)
    participant E as Engine (main)
    participant D as ToolRunner (dispatch)
    S->>A: request
    A->>T: New or Open session
    A->>T: History(history_turns)
    A-->>S: emit session
    A->>T: Append user line
    par route and pick skills at once
        A->>R: Decide(question, history)
    and
        A->>F: Generate(pick prompt), when there are skills
    end
    opt route isn't direct, or the question names an indexed folder
        A->>A: Searcher.Search(question)
    end
    A-->>S: emit route (with the picked skills)
    A-->>S: emit sources (when the search found some)
    opt the route offers tools
        A->>D: Refresh (list tools again; one try per server that isn't connected)
    end
    opt the question asks for the web, gives a URL, or names a thing the files don't cover
        A->>D: web_search or web_fetch, caller "meru" (emit tool_call, tool_result)
    end
    A->>A: Profile.Recall(question), on every route
    loop each round, up to max_rounds
        A->>E: Stream(system + excerpts + history + question + earlier rounds, tool schemas)
        E-->>A: text deltas (emit token) and tool calls
        opt the model called tools
            A-->>S: emit tool_call (one per call)
            par each call at the same time
                A->>D: ToolRunner.Dispatch(call)
                D->>T: tool lines
                A-->>S: emit tool_result
            end
        end
    end
    A->>T: Append assistant line (text, tokens, route, ms, sources, web notes)
    A->>A: TurnRecorder.InsertTurn (turns row)
    A-->>S: emit done with stats
    A-->>S: return nil (server sends the done)
```

## Walk through the code

### The Router interface

```go
type Router interface {
    Decide(ctx context.Context, question string, history []engine.Message) (Decision, error)
}
```

An **interface** lists methods; any type with those methods satisfies it. The
agent declares only the one method it calls, so it doesn't import the router
package, and tests pass in a fake that returns a fixed route. `merud` wraps the
real router in a small adapter.

### The Searcher interface

```go
type Searcher interface {
    Search(ctx context.Context, query string) ([]retrieve.Result, error)
    SearchSessions(ctx context.Context, query, excludeSession string, n int) ([]retrieve.SessionResult, error)
}
```

The same trick as `Router`: the agent names the methods it needs. `merud`
passes `searchAdapter`, which calls `retrieve.Search` and
`retrieve.SearchSessions` over the store; tests pass `fakeSearcher`, which
returns fixed results. A `nil` Searcher turns search off, which is what most of
the older tests pass. `SearchSessions` (v0.4) recalls past conversations; see
[Earlier conversations](#earlier-conversations-earliergo).

### The ToolRunner interface

```go
type ToolRunner interface {
    Tools() []engine.ToolSpec
    Dispatch(ctx context.Context, c dispatch.Call) (dispatch.Result, dispatch.Outcome)
    Asks(name string) bool
    Refresh(ctx context.Context)
    Servers() []rpc.ServerInfo
}
```

`Tools` lists the tools config allows, with the schemas the model reads.
`Dispatch` runs one call. Every tool call in Meru goes through dispatch, which
checks the allowlist, asks you when the tool needs a yes, writes the
transcript lines and the `tool_calls` row, and records the span and metrics.
The agent only builds the `dispatch.Call` and reads what comes back.
`Dispatch` returns no error: a call that couldn't run still comes back with
an outcome (`denied`, `declined`, `error`, `timeout` or `cancelled`) and a
`Result` whose text tells the model what happened. `Asks` says whether a call
to a tool would ask you first; `toolSpecs` uses it to pick the commands the
"search" route may offer. `Refresh` asks each connected tool server for its
tools again, gives each server that isn't connected one try, and returns when
all of that has ended (see
[The tool rounds](#the-tool-rounds-toolsgo)). `Servers` reports each tool
source's state; the turn reads it for the servers that wait for the user to
sign in (see [Servers that wait for a sign-in](#servers-that-wait-for-a-sign-in-signingo)).

`merud` passes `*dispatch.Dispatcher`, which has these five methods. Tests
pass `fakeTools`, which answers from a table by tool name. A `nil`
ToolRunner turns tools off.

### Outside content (outside.go)

Once a chat has read words someone else wrote, every server tool that asks
asks before every call, and `remember` asks too
([docs/design/security.md](../design/security.md)). `dispatch` applies that
rule; the agent only tells it when the chat has crossed the line, with
`dispatch.Call.Outside`.

`readsOutside(kind, name, args, outputDir, home, asks)` decides one call:

- an MCP, A2A or command tool counts when it runs without asking, which means
  it reads, such as a mail search. A tool that asks first, such as a send,
  doesn't: you saw that call, and its result is the server saying it ran.
  Counting it would mark the chat at the first approved send, so "for this
  chat" could never hold for a server's tool. `asks` comes from `asksFirst`,
  which treats a tool `Tools()` no longer lists as one that reads, so a removed
  server's old results still count;
- `web_search` and `web_fetch` count;
- `read_file` and `grep` count on a path under the output folder's
  `attachments` or `downloads` folder, where mail attachments and web downloads
  land. `underOutside` expands `~/` with `home` and cleans both paths first;
- every other built-in reads your own machine and doesn't count.

The turn keeps the mark in `t.outside`. `Handle` sets it from the chat's
transcript with `readOutside`, which pairs each `tool_call` line with its
`tool_result` by call ID and counts only calls that ended `ok` or `error`; a
denied or declined call brought nothing in. `fullName` rebuilds the model's
name for a tool from the line's kind, server and tool. Reading the transcript,
not a map in memory, means a restart of `merud` can't clear the mark. A
transcript that can't be read counts as outside, the side that asks more, with
a debug line.

`runCalls` copies `t.outside` into each call of a round before its goroutines
start, so the calls of one round all carry the mark as it stood before the
round: the model asked for them before it saw any result. After the round,
any call that ran and `readsOutside` sets `t.outside` for the next round.

`outside_test.go` holds `TestReadsOutside` and `TestReadOutside`, two tables;
`TestOutsideAcrossRounds`, a turn where a mail read in round one marks the
send in round two and the next turn starts marked; and
`TestCleanChatStaysClean`, a turn of local reads and a memory with no mark.

### The TurnRecorder interface

```go
type TurnRecorder interface {
    InsertTurn(ctx context.Context, t store.Turn) error
}
```

After each answered turn the agent hands a `store.Turn` row to its
TurnRecorder, and `meru usage` adds the rows up. `merud` passes
`turnRecorder`, which writes the row to the store and then replays the turn's
session into the past-conversation tables (v0.4), so another session can
recall this one at once. Tests pass `fakeTurns`, which keeps the rows in a slice. A `nil` TurnRecorder
keeps no rows, which is what most tests pass.

The agent writes the row, rather than `merud` reading it back from the
transcript, because the agent already holds every fact the row needs: the
session, the source, the final route and the tool-call count. `merud` would
have to reopen the session file after each turn to find them.

### The Profile interface

```go
type Profile interface {
    Profile() ([]memory.Memory, error)
    Recall(ctx context.Context, query string) ([]retrieve.Memory, error)
}
```

The profile is what Meru knows about you: the memory files in `me/` and
`preferences/` (`rpc.ProfileKinds()`). `merud` passes `profileAdapter`, which
reads those two folders with `memory.Store.ListKind`. Tests pass
`fakeProfile`. A `nil` Profile leaves the section out, and recall with it.

`Recall` returns the memories outside the profile kinds that fit a question,
best first. `profileAdapter` calls `retrieve.SearchMemories` over the store. The
two methods share one interface because both hand the agent your memories, and
one more parameter on `New` would touch every test that builds an agent.

`Profile` may return memories and an error together, when one file can't be
read and the rest can. The agent logs the error as a warning and uses what it
got. A folder it can't read at all gives no memories, and the turn goes on
without the section.

### New and filesNote

`New` builds the system prompt once and adds `filesNote(cfg.Index.Folders,
agentic)` to the end of it, so every turn tells the model which folders Meru
searches:

```text
Meru indexes and searches the user's files in these folders: ~/notes, ~/repos/meru. When a question needs them, Meru searches first and puts the best excerpts below. When you name a file on this computer, give it as a Markdown link to its full path, such as [report.html](file:///Users/you/meru-output/report.html), so the user can click it.
```

The last sentence is `fileLinkRule`. Asked for a clickable link to a page it
had saved, a model wrote the path in backticks, which both clients show as
plain text; a `file://` link opens with a click, and `write_file`'s result
hands the model one to copy.

With `[index] retrieval = "agentic"`, `New` sets `a.agentic`, and the note
leaves out the second sentence, since Meru searches nothing first. The note
says nothing about the file tools: that goes in a note of its own, which only
file turns get (see `fileToolsNoteFor` below). So the note every turn carries
stays the same, and Ollama can reuse its work on it. With no folders, the note says that Meru hasn't indexed any
files yet and that the user lists folders under `[index] folders` in
`~/.meru/config.toml`. Without the note a small model answered "I don't have
access to your files" while it read excerpts from them, and couldn't say what
Meru had indexed.

Before the files note comes `whoIsWho`: the person asking is the user, the files
are theirs, and "I", "me" and "my" in a question mean the user, never the model.
It joins every system prompt, a custom one from config too. Without it, the 2B
model read "did I visit Lisbon?" as a question about Meru, and answered that
Meru had no record of a visit while the excerpts named the user as the
traveller.

After `whoIsWho` comes `honestyRule` (in `honest.go`): never say you saved,
moved, sent, deleted, changed or scheduled something unless a tool call in
this turn did it and succeeded, and when no tool can do what the user asks,
say so first and then offer what you can. A real turn drove it. Asked to move
a folder that `write_file` had saved under `~/meru-output`, the model called no
tool and answered "Done. It's now at …/repos/hello-go/". Meru has no tool that
moves files, so nothing moved. Two more sentences came from a later turn:
never say you called, ran or used a tool or command you didn't call in this
conversation, and never make up what a tool would give, such as a time, a
file's contents or a search result. Asked the time, a model had made one up,
and then said "I called the `datetime` tool" when asked how it knew.

After `honestyRule` comes `a.selfIntro()`, also in `honest.go`, which
names Meru and the answer model through `selfLine`:

```text
Your name is Meru, and the model qwen3.6:35b writes your answers, through
Ollama on this computer. Never give yourself another name, and never name
another model as yours.
```

A real turn led to this line too. Asked "who are you" on the `search+tools` route,
`qwen3.6:35b` called no tool and answered "I'm Meru", then "My name is Jina. I
use a Mistral model." `selfNote` (below) had told it to call `about_meru`, and
it didn't. A fact in the prompt needs no tool call. `a.Main()` reads the answer
model under its lock, so a model switch shows up on the next turn. The switch
also loads another model, whose cache starts empty, so the line can sit with
the parts Ollama reuses. `selfLine` returns "" when no model is set, and `add`
then leaves the line out. For an answer model on an endpoint, `@lab`,
`selfIntro` uses `endpointSelfLine` instead, with the model's name from its
`[[endpoints]]` entry and the endpoint's: "through Ollama" would be false.

`New` also keeps `displayDir(home, cfg.Skills.OutputDir)` in `a.outputDir`:
the folder `write_file` writes in, as the model should read it, such as
`~/meru-output`. `prompt` hands it to `canDoNote` with every tool config
allows, and puts the line after the files note:

```text
You can write files only inside ~/meru-output, with write_file. Meru's own
tools can't move, rename or delete files, or run programs other than cmd.du,
cmd.git-log.
```

The line reads "You can't write files" when `write_file` is off, and drops
"other than …" when there are no `[[commands]]`. It lists what config allows,
not what the route offers, so it stays the same on every turn and Ollama keeps
reusing its work on the prompt's opening.

When `write_file` is on, `makePictureNote` follows the line, and when
`view_image` is on as well, `seePictureNote` follows that: "You can look at a
picture with view_image, such as a photo to choose for a card." A model with
the photos saved had told the user it couldn't view images.

`followsServerTurn` (toolnouns.go) keeps the tools on a reply to a turn that
used a server's tools. It reads the latest `serverTurnsBack` (two) assistant
messages in the history, the two that carry tool notes, looks for the notes
after `toolNotesStart`, and reports true when a note's call is named
`server.tool` (`toolKind` gives `KindMCP`). An answer with no notes doesn't
stop the search, so "check what you did", answered with no call, no longer
hides the broker call before it. `respond`
then sets `target` to `signFollowsServer`, and the usual `withTools` step
widens the route. `TestReplyKeepsServerTools` runs two turns: the first
downloads a photo through a mail tool, the second routes to `search` and
still gets the mail tool. `TestFollowsServerTurn` checks a server call one
answer back, which counts, and two answers back, which doesn't.

The text of `makePictureNote`:

```text
You can't create or edit a picture's pixels. To make a card, a poster or a
collage, write an HTML page with write_file and name the user's photos in
<img src="..."> by their paths in the output folder, such as a downloaded
attachment's; write_file puts the photos into the page.
```

A real chat asked for a greeting card from a family photo. The model offered
photo edits it can't make, then wrote a page with no photo in it. `canDoNote`
adds the note when its line starts "You can write files", and
`write_file` puts the photos in (see [builtin](builtin.md#inlinego)).

When config allows `about_meru`, `selfNote` follows the line:

```text
For questions about yourself or this setup, such as which model you are, what
you can reach or which folders you read, call about_meru; don't answer from
what you learned in training.
```

A real turn drove it. Asked "which model are you using" and then "tell me the
exact model name", which the router sent `direct`, `qwen3.6:35b` answered that
it was Qwen from Alibaba's Tongyi Lab and had no access to version numbers.
`merud` knew the exact name all along. The line depends only on config, so it
sits with the parts Ollama reuses.

`New` also keeps `folderNames(cfg.Index.Folders)`: the last part of each folder
path, in lower case, such as `meru` for `~/repos/meru`. It drops names under
three letters, which match too many ordinary words, and keeps each name once.

The desktop app can add or remove a folder while `merud` runs, so `merud` calls
`UseFolders` with a function that returns the folders as they are now. Each turn
then builds the note and the names from it, through `currentFilesNote` and
`currentFolderNames`. The note's text changes only when the folders do, so Ollama
still reuses its work on the prompt's opening.

The answer model can change while `merud` runs too: every switch, from
`/model`, `meru model use` or Settings, ends in `SetMain(model, noThink)`.
So `New` copies `[models] main` into the field `main`, and every place that
needs the answer model, `answer`, `checkVision` and the no-vision reply, reads
it through `Main()`. `noThink`, from a model set's `think = false`, sits beside
it, and `answer` reads both at once through `mainModel`, so it sends
`engine.Options.NoThink` with the model it belongs to. Turns run side by side
and `SetMain` can land during one, so a `sync.Mutex`, `mainMu`, sits next to the
fields and every method takes it. `TestSetMain` switches the model twice and
checks that each next turn asks the new one.

**Which model wrote the answer.** `reply` carries the `model` that answered and
its `ttft`, the time from sending the request to the first text. `reply.add`
keeps the first round's `ttft` that wrote text and the last round's model. Before
it writes the answer line, `Handle` calls `noteModel`, which reads the session's
last `model_switch` line through `Session.Model` and writes a new one when the
model differs, so a session's first answer gets one with an empty `from`. The
answer line then carries `ttft_ms`, `eval_ms`, `bad_calls` and `capped`, and the
turns row gets the same numbers with the model. A turn is `capped` when it
ended `capped`: it used every round `max_rounds` allows and wrote nothing, or
only a plan (see "Running out of rounds" below).

**Bad calls (malformed.go).** `malformed` adds one to the turn's `badCalls` and
to the `meru.model.malformed_calls` metric, and logs why at debug level with a
fixed reason, never the model's text. `converse` and `retryEmpty` call it when a
round fails with `engine.ErrModelOutput`, and `checkCalls` calls it for each call
in a round that names a tool the round didn't offer (`offered`) or whose
arguments aren't a JSON object (`isObject`). Counting changes nothing about how a
call runs: `dispatch` still refuses a made-up tool, and a call made when no
tools were offered still doesn't run. `TestBadCallsCounted` runs turns against
the fake Ollama with a broken stream and a call to a tool the round didn't offer.

### The profile section (profile.go)

`New` keeps the configured prompt with `whoIsWho` in `a.system`, and the files
note in `a.filesNote`. On each turn, `prompt` puts the profile between them:

```text
<system prompt>

<whoIsWho>

What you know about the user:
- Name is Dana Reyes
- Works on the AI registry team at Example Corp
- Likes short answers

<filesNote>
```

The profile follows `whoIsWho`, so the rule that "I" means the user and the
facts about who the user is sit side by side. Without them, the 2B model read a
hotel booking and guessed that you were the other guest it named.

The whole system prompt, in order: the configured prompt, `whoIsWho`,
`honestyRule`, `selfLine`, today's date (`today`), the profile, `filesNote`, the line from
`canDoNote`, `chatsNote` while the file tools are on, `toolsNote` on a turn
that offers tools, and the list of skills; then `fileToolsNote` or `exploreNote` on a file turn that offers the
file tools; then the recalled memories, the picked skills' instructions, the
files section, which holds the numbered excerpts and then the earlier
conversations, and what the web-first step found; and last the time of day
(`clock`). `prompt` takes the changing parts in one `sections` struct and
leaves out each empty part.

`today` writes the date, "Today is Monday, 28 September 2026.", and a pointer
to `datetime` for the time in another place, a weekday or days between dates.
The date changes once a day, so it sits with the parts that stay the same.
`clock` writes "The time now is 20:02 EDT (UTC-04:00).": the minute, the zone's
short name, and its offset from UTC. Go formats a time from a layout written as
one fixed example time, so `now.Format("15:04 MST (UTC-07:00)")` means "hour,
minute, zone name and offset" (the word UTC in the layout is plain text). The
line changes every minute, so it goes after everything else; a follow-up in a
later minute makes Ollama reprocess it, the history and the question, and
nothing before. It costs about 18 tokens. The prompt used to leave the time to
the tool, and a model asked "whats the date and time right now" called no tool
and made the time up.

### budget.go

`budget.go` holds the context budget in one place: a cap per section in
characters, and the order above. The order puts every part that stays the same
from turn to turn before every part the question changes. Ollama reuses its
work on a prompt's opening and stops at the first token that differs, so a
follow-up in the same session reprocesses only the changing parts, the history
and the question. Before v0.4's budget, the recalled memories sat right after
the profile, and each question's new memories cost Ollama the rest of the
prompt.

`skillsSection` returns two strings for that reason: the list of skills, which
stays put, and the picked skills' instructions, which move with the question.

`trimHistory` cuts the history to `maxHistoryChars`, oldest first. It drops a
question together with its answer, so the history never opens with an answer
to a question that isn't there. `[agent] history_turns` still caps the number
of turns; the character cap catches a few long answers that the turn count
would let through. `budget_test.go` checks both the cut and the order.

`formatProfile` builds the section, and it is a plain function so the tests can
call it with any memories:

- **Order.** `me` first, then `preferences`, oldest first inside each, so your
  name, usually the first fact saved, leads. `Created` holds only a date, so the
  file's modification time breaks a tie between two facts from one day, and the
  ID breaks any tie left.
- **One line each.** `strings.Fields` splits a fact at every run of spaces and
  line breaks, and joining the pieces with one space gives one line.
- **The cap.** The section holds at most 2,000 characters, header included. When
  the facts hold more, `formatProfile` walks them newest first and keeps each one
  that still fits, so a newer fact, which more often corrects an older one, wins.
  It returns how many it left out, and `profileSection` logs that at debug.
- **Empty means nothing.** With no facts, the section is `""` and the prompt has
  no header. `meru chat` is the one that tells you Meru doesn't know you yet.

`profileSection` reads the files on every turn, so a hand edit shows in the next
answer. Reading 20 files takes about 0.6 ms, too little to earn a cache.

### Recalled memories (recall.go)

`Handle` calls `memorySection` on every route, `direct` included, right before it
builds the prompt. A preference such as "always ask before sending mail" matters
most on a turn that runs tools, and a fact about a person matters on a direct
question about them. The query is the same `searchQuery` the file search uses, so a
follow-up borrows the earlier question's subject.

`memorySection` asks `Profile.Recall` and hands the result to `formatMemories`:

```text
Things you remember that may matter here:
- (people) Sam Lee is the user's manager
- (projects) Plans a vegetable garden
```

- **One line each, with the kind.** The kind tells the model what sort of fact it
  reads. A fact's line breaks become spaces, as in the profile.
- **Best first, capped.** The lines keep recall's order. The section holds at most
  2,400 characters (600 tokens at four characters a token), header included; a
  line that doesn't fit is left out, and a shorter one after it may still fit.
- **Its own section.** It sits right after the profile and before `filesNote`,
  apart from the numbered excerpts, so the model never cites a memory as a file.
- **A failure is a warning.** When recall fails, the turn goes on without the
  section.
- **The client hears which.** `memorySection` also returns the memories the
  section holds, from `formatMemories`' third result, `kept`. `finishPrompt` sends
  them as a `memories` event before the prompt goes to the model, so the desktop
  app can list them under Remembered with a Forget button. A turn that recalled
  nothing sends no event.

**One metric for both sections.** `prompt` records the profile and the recalled
memories together as `meru.context.tokens` with section `memories`, through
`recordMemoryTokens`. Two records under one label would count two samples per
turn and halve the average; one number gives the prompt's whole share of memory,
which is what a context budget needs.

### The remember rule

A third rule gives tools to a turn that asks Meru to remember something. The
router can send "remember that my name is Dana" to `direct`, which offers no
tool that saves, and the model then says it will remember and saves nothing. So when the
question holds `remember` as a whole word, the route lacks the full set of tools, and the
tools on offer include `remember`, `withTools` adds them, as for a tool server.
`asksToRemember` makes the check with `namesFolder`, so "remembered" doesn't
count. It is one of the seven signs `toolTarget` checks, so a `tools` turn that
asks Meru to remember also skips the search of your files. A wrong guess, such as "do you remember the trip?", costs a prompt
that holds the tool schemas; the model need not call any.

`savesToMemory` adds a second way in. It looks for "memorize", or for a word such
as `save` or `add` along with "your memory" or "to memory". A real chat sent
"save in your memory that I prefer tea" to `search`, which doesn't offer `remember`,
and the model said it had no memory to write to.

### Skills (skills.go)

A skill is a Markdown file of instructions for one kind of task (see
[skills](skills.md)). The agent lists every skill in the prompt and loads the
full instructions of only the ones a question needs. That split is called
**progressive disclosure**: a new skill costs the prompt one line until a
question calls for it.

```go
type Skills interface {
    Registry(ctx context.Context) *skills.Registry
}
```

`merud` passes its skill service, which loads the registry again when you edit
`~/.meru/skills` (see [merud](merud.md)). Tests pass `fixedSkills`. The agent
gets it through `UseSkills`, called once before the first turn, rather than as
a parameter of `New`, so the many tests that build an agent without skills
stay as they were. With no `Skills`, turns list and load none.

**The pick runs beside the router.** `routeAndPick` replaces the plain
`route` call in `Handle`. It starts two goroutines with an `errgroup`: one asks
the router for the route, the other asks the fast model which skills the
question needs. Neither needs the other's answer. Only the route can fail the
turn; a failed pick logs a warning and the turn goes on with no skills.

Side by side is also faster than it looks. On the development machine with
MiniCPM5-2B, `TestIntegrationRouteAndPick` measured 70 ms a turn for the route
then the pick, and 28 ms for both at once. One after the other, the two prompts
take turns in one Ollama slot and each throws away the other's cached prompt;
side by side, each keeps a slot and its cache.

**The pick call.** `pickSkills` skips the call when the registry is empty.
Otherwise it sends the fast model a short prompt with thinking off
(`engine.Options.NoThink`), temperature 0 and at most 20 tokens:

```text
You choose which skills help answer the user's message. A skill is a set of instructions for one kind of task.

Skills:
- explainer: Build a self-contained HTML explainer for a technical topic ...
- writing: Write prose people will actually read. ...

Reply with the names of the skills this message needs, at most 2, separated by commas. Reply "none" when no skill fits, as for a plain question, a lookup or small talk. Reply with names only, no other words.
```

The question follows as the user's message. `parsePick` splits the answer at
anything that can't be part of a skill name, keeps the words that name a loaded
skill, drops repeats and stops at two. "none", "None." or a made-up name all
give no skills, so the model can't load something that isn't there. On the
built-in skills, `TestIntegrationPickSkills` saw it pick `writing` for "write a
short email to my landlord" and for a paragraph to tidy, `web-research` for
"search the web for the latest Go release" and for the weather, nothing for
"what is the capital of France?" or "hi there", and `web-research` with
`explainer` for an explainer page, each in about 35 to 65 ms. It asserts the
landlord and Go release picks; the rest it logs, because a 2B model's second
choice moves with every skill added. With `web-research` loaded, questions about
the latest version also pull in `writing` as a second skill, which costs prompt
space but no wrong answer.

**Scoring the pick.** `make pick-eval` runs `TestPickEval`, which asks the pick
each question in `testdata/picks.jsonl` three times and prints the share it got
right, by kind and overall. The file holds 29 invented questions of six kinds:
how to use a program, current facts, the user's own files, plain chat,
pictures in the user's folders, and mail. The four mail questions came with
`mail-research`, such as "what did the hotel charge me for my stay last week?
check my email". On the `lite` fast model the pick got 9 of the 12 mail picks
right and 69 of 87 (79%) in all. On the 25 questions from before it got 60
of 75, the same as without it: one image question about receipts in a folder
now picks `mail-research` too, and one question about a release date stopped
picking `file-research`.
`pickRight` in `pickeval_test.go` decides what counts: the pick names every
wanted skill and no research skill (`file-research`, `mail-research` or `web-research`) the
question doesn't want. An extra `writing` or `explainer` still counts, since it
changes how the answer reads, not where the facts come from. On the `lite` fast
model the old descriptions scored 50 of 63 and sent the btop question to
`file-research` all three times; the new ones score 52 with no stray
`file-research`. A line in the pick prompt, "pick file-research only when the
message asks about the user's own files", scored 42: naming the skill drew the
model to it, so the prompt stays as it was. The three asks of one question
mostly agree, but the first can differ from the other two, because Ollama
reuses its work on the prompt from the second ask on.

**The prompt sections.** `skillsSection` builds the text that `prompt` puts
after the tools note and before the excerpts from your files:

```text
Skills you can use. A skill is a set of instructions, not a tool, so never call a skill by name:
- explainer: Build a self-contained HTML explainer ...
- web-research: Look things up on the web ... To use it, call web_search or web_fetch.
- writing: Write prose people will actually read. ...

Follow these instructions for this answer:

Skill: writing

# Writing Skill
...
```

The list goes into every turn that has skills; the second part only when the
pick chose some. `skillsSection` takes the turn's tools, `specs`, and
`skillList` names a skill only when `skillFits` says it belongs: the skill
names no tool Meru knows, or the turn offers at least one of the tools it
names. A picked skill that doesn't fit leaves its instructions out too. A real
turn showed why: the list named `web-research` on a `direct` turn that offered
no web tool, and the model called a tool named "web-research", got a refusal,
and told the user it couldn't search the web. `formatBodies` caps the instructions at 3,000 tokens (12,000
characters). The first skill goes in whole even past the cap, because half a
skill's steps can mislead the model more than none. A second skill gets what is
left, cut at a line break and closed with a note that Meru cut the rest.
`skillsSection` records the whole section's size as `meru.context.tokens` with
section `skills`.

**A skill isn't a tool.** The list's header says so, and `skillToolNames`
adds "To use it, call web_search or web_fetch." to each skill whose tools the
turn offers. In `auto` every route offers the same web tools while
`web_search` is on, so the list stays the same from turn to turn there. A
model can still call a skill by name. `runCalls` then sets
`dispatch.Call.Hint` from `skillHint(reg, name, offer, allowed)`, where
`allowed` names every tool config allows. When the round offers a tool the
skill uses, the hint reads "web-research is a skill, not a tool. Call
web_search or web_fetch.". When config allows the skill's tools but the round
doesn't offer them, as on "Just talk", it names them and says this answer
doesn't offer them, so the model answers without them. A skill whose tools
config turns off gets no hint. `TestSkillHint` covers each case.
`dispatch` denies the call as it denies any tool no backend offers, and hands
the model the hint in place of its usual refusal. `checkCalls` counts the call
as malformed, with its own reason, `whySkillName`. The turn keeps the registry
in `t.skills`, and `converse` puts each round's tools in `t.offer`, for
`skillHint` to read.

**Who sees the pick.** The `route` event carries the names in `Skills`, each an
`rpc.SkillInfo` with only `Name` set, and `meru chat` shows them in the route
badge, as in `direct · 0.91 · writing`. The turn span gets `meru.skills`, the
names joined with commas; they come from the registry, so the attribute stays
a small set. The pick has its own `meru.skills.pick` span with a `gen_ai.chat`
span under it, and a `skills picked` debug line.

**A picked skill brings its tools.** A skill's `allowed-tools` key names the
tools its steps use (see [skills](skills.md)). The bug that led here: "help me
understand btop with some simple commands" routed `direct` at 0.761 (`tools`
0.022), and the pick chose `web-research`, whose first step is "search first
with web_search". A `direct` turn then offered only `datetime`, so the 2B model
called `datetime` with no arguments in all eight rounds. The router can't fix
this: it never sees the skill.

`skillTools` runs in `respond` after the other route rules and before the
route event. For each picked skill it keeps the names that look like Meru
tools (`toolShaped`: a built-in name, or a name with a dot) and checks which of
them the `ToolRunner` lists:

```go
picked.names, skillTools = a.skillTools(ctx, picked)
if missing := notOffered(skillTools, a.toolSpecs(dec.Route)); len(missing) > 0 {
    if r, ok := withTools(dec.Route); ok {
        a.log.DebugContext(ctx, "route changed: a picked skill uses tools the route lacks", ...)
        dec.Route = r
    }
}
```

The `ToolRunner` is dispatch, and dispatch lists only what config allows, so a
skill can't turn on a tool you left off. When a missing tool would come from
an MCP server or A2A agent, `skillTools` first calls `Refresh`, as a
tools route does. A skill whose tools are all off, such as `web-research` with
no SearXNG and no `web_fetch`, drops out of `picked.names`, so its body stays
out of the prompt and its name off the route event. A debug line says why.

Widening from `direct` to `tools` would normally make the turn a file turn
(see `aboutFiles`) and search your files first. A skill that adds only web
tools shouldn't do that, so `fileTurn` changes only when the added tools
include a file tool. `slices.ContainsFunc` reports whether any item passes the
function.

The same goes for a turn the router already sent to `tools`. When the picked
skills bring `web_search` and no file tool (`webSkill`), the turn is about the
web, and `fileTurn` turns false, so it doesn't search your files first. The
case that led here: "can you search for things from the last 2 days", a
follow-up in a chat about a rocket launch, named no web phrase, routed to
`tools`, picked `web-research`, and still put nine unrelated excerpts and
43,000 tokens in the prompt (#174). `TestWebSkillSkipsFileSearch` runs the turn
with the skill picked and with none.

### Scopes (scope.go)

The desktop app's "Where Meru looks" switch sends `Request.Scope`. `Handle` checks
it with `scopeOf`, which turns `""` into `auto` and refuses any value outside
`rpc.Scopes()`: the scope goes into the turn's log line and span, and those take
only a small fixed set of values.

`respond` hands a turn whose scope isn't `auto` to `respondScoped`, which skips
the router:

| Scope | Route (`scopeRoute`) | Searches first | Tools (`scopeSpecs`) |
| --- | --- | --- | --- |
| `files` | `search` | yes | `toolSpecs("search")` without the web tools |
| `mail` | `tools` | no | every tool of the servers `mailServers` picks, with `datetime` and `about_meru` |
| `web` | `tools` | no | `web_search`, `web_fetch`, `datetime`, `about_meru` |
| `talk` | `direct` | no | none |
| `auto`, a question with images | `direct` | no | `toolSpecs("search")` |

The route rules that widen a route stay out, and so do a picked skill's tools: a
scope promises what the turn may touch. That is also why `files` drops the
web tools the search route offers in `auto` (`builtin.IsWebTool` names them). Skills are still picked, since the
writing skill shapes an answer without a tool. The `route` event carries
confidence 1, because nothing guessed.

The offer is also a fence. `runCalls` (`tools.go`) puts the names of the round's
offered tools on each of the model's calls as `dispatch.Call.Offered` when the
scope isn't `auto`, and `dispatch` denies any other tool. Without it, a model on
"My files" that wrote a `web_search` call from memory would search the web, since
config allows the tool. The fence is built before the goroutines start, from
`t.offer`, so every call of a round shares it; `make([]string, 0, n)` keeps it
non-nil even when the round offered nothing. Meru's own web-first calls
(`caller == dispatch.CallerMeru`) get no fence: the scope chose them. An `auto`
turn passes nil and fences nothing, because a route offers fewer tools to keep
the prompt short, not as a promise.

`mailServers` groups the tools by server (`serverOf`) and keeps a server when one
of its tool names holds a noun ending in "mail", or "calendar" or "event", read
with `toolNouns`, the same nouns the router's prompt lists. The google server
qualifies through `search_gmail_messages`, and its Drive tools come along;
obsidian doesn't.

Both paths end in `finishPrompt`: recall, the `memories` event, the prompt,
the question's images (see below), and the rounds.

### Answer models without tools (notools.go)

Ollama refuses any request that offers tools to a model whose `/api/show`
lacks `tools`, with a 400: `registry.ollama.ai/library/gemma3:12b does not
support tools`. Every route offers some tool, `datetime` and `about_meru` at
least, so with `gemma3:12b` as the answer model every turn failed with that
line as its error.

`merud` hands the agent a check with `UseToolCheck`, and `finishPrompt` runs
`offerable` on the turn's tools before it builds the prompt. When the answer
model can't call tools, `offerable` returns nil, so the prompt holds no tools
note and the model call carries no tools, and the model answers from what it
knows and any excerpts search put in the prompt. When the tools it dropped
held more than the tools every route offers (`everyRoute`: `datetime`,
`about_meru`, and the web tools while `web_search` is on), or the scope is
web, it also puts the model's name in `t.noTools`, and `Handle` sends a
`notice` under the answer:

```text
gemma3:12b can't call tools, so Meru answered without them: no mail, calendar,
notes, web or file tools. To use them, pick another answer model under Settings,
Models in the desktop app, or in [models] main in config.toml.
```

A plain question on the `direct` route drops only the tools every route
offers and gets no notice, which would otherwise sit under every answer. The notice
goes in the assistant line's `notice` field, before the unbacked-claim warning
when both apply, and the turn span records `meru.turn.no_tools`. A check that
fails, as when Ollama is down, leaves the tools in, and the model call then
fails with Ollama's own reason. `TestNoToolsModel` covers a model with tools,
one without on a tools route and on a direct question, a check that fails, and
no check.

### The startup warm-up (warm.go)

`merud` loads the answer model in the background once its socket takes
requests. `StartWarm` marks the load as running, before the server starts, and
returns the function that does it; `merud` runs that function in its
errgroup. `answer` calls `WaitWarm` before every model call, so a question that
comes during the load waits for it rather than make Ollama load the model a
second time, and `merud`'s model switch calls it too, so it never unloads a
model Ollama is loading. `WaitWarm` returns at once when nothing started a load,
as in every test that builds an agent with `New`.

`warm` sends the answer model the opening of a real prompt: `stablePart`, the
part of the system prompt that stays the same from turn to turn, with the
tools note and skills list of a `direct` turn, then "hi", for one token, with
the model set's think setting. `prompt` builds its own opening with
`stablePart` too, so the two match, and Ollama keeps the warm-up's opening for
the first question to reuse. It logs `loading the answer model`, then `answer
model warm` with the time it took, or `couldn't load the answer model` with
the `ollama pull` command to run.

An answer model on an endpoint, `@name` (see [engine](engine.md)), gets no
warm-up: it runs on another server, so there is nothing to load here, and the
warm-up's prompt holds the profile and memories, which should reach an
endpoint only with a real question. `warm` logs `the answer model runs at an
endpoint; nothing to load` and returns. `TestWarmSkipsAnEndpoint`, in
`warm_test.go`, checks that a local model gets one call and an endpoint none.

Why not "hi" alone: in a real session `merud` warmed a 38 GB
mixture-of-experts model with "hi", and Ollama kept it loaded, yet the first
question 26 minutes later spent 2 minutes 17 seconds on a prompt of 1,349
tokens, where the next spent 6 seconds on 1,460. Such a model runs each token
through a few of its many experts, so a three-token prompt touched a sliver of
the weights, and the first long prompt read the rest from disk. A prompt of a
thousand tokens or more touches most of them before the user asks.

`TestStartupWarmsAnswerModel`, in `cmd/merud`, runs `merud` with a model set
over a fake engine whose answer model loads until the test lets it go: a ping
answers during the load, a question waits for it, the model loads once, and
the load carries thinking off and the system prompt.

### Images like an attached one (similar.go)

When the index reads images, `merud` calls `UseImageSearch`, and a turn with an
attached image runs `findSimilar` first, in `respond`, before `checkVision`. It
embeds the first image through `ImageSearcher.SearchImages` and keeps the eight
nearest indexed images in `t.similar`, a `fileHits` like the one `searchFiles`
returns. The order matters: a model without vision answers with that list, so
the search must run before the vision check stops the turn.

- **No vision:** `checkVision` sends the route event, `emitSimilar` sends the
  images as the `sources` event, and `endTurn` answers with `similarAnswer`: the
  list as `[1]`, `[2]`, a line saying the model can't look at pictures, and
  `visionSuggestion`. The numbers let `rpc.Cited` show them under the answer in
  both clients.
- **Vision:** `respondScoped` sends the sources after its route event and puts
  the list in the prompt. It skips the text search, so the answer's numbers point
  at one list. `similarSection` writes that list under its own header, which
  tells the model Meru ran the search already. Under the usual "Excerpts from
  the user's files", a model asked to "find similar images" missed the list,
  said it had no tool for that, and offered a web search.

A failed or empty search logs a warning and leaves `t.similar` empty, and the
turn runs as it did before image search.

### Images (images.go)

A question from the desktop app can carry images in `Request.Images`: the full
paths of copies in `<output_dir>/uploads/`. `merud` wires two functions in
with `UseImages`: `read`, the built-in tools' `Image`, which refuses any other
path, and `vision`, which asks Ollama's `/api/show` whether a model lists
`vision`. A function passed in this way needs no interface: the agent calls
two functions, and `merud` decides where they come from.

1. `Handle` calls `loadImages` before the turn span starts. It refuses more than
   `rpc.MaxImages`, reads each path through `read`, and fails on the first bad
   one, so a bad request writes no transcript line. With no vision check wired
   in it refuses too: it can't tell whether the model would see them.
2. The user line gets the paths in `Images`; the bytes go on the `turn`, in
   `t.images`.
3. `respond` calls `checkVision` first. When the main model lacks vision, it
   sends a `route` event, `direct` with confidence 1, and returns
   `errNoVision`. `Handle` treats that error as an ending, as it treats the
   turn's deadline: `endOf` maps it to `endNoVision`, and `endTurn` sends
   `noVisionAnswer`, which names the model and ends with `visionSuggestion`.
   No model runs, and the assistant line's outcome is `no_vision`.
4. Otherwise `respond` hands the turn to `respondScoped` even in `auto`. The
   router's fast model reads only text, so its guess about a photo would be
   noise. `scopeRoute` gives `auto` the route `direct`, and `scopeSpecs` the
   tools the `search` route offers: the file tools, the commands that don't
   ask, `datetime`, `about_meru` and the web tools. A user who attaches a
   screenshot and asks about a PDF the chat found can then have it read;
   with the `direct` tools alone, the model tried `web_fetch` on a `file://`
   link and gave up. The turn searches nothing first. `TestImageTurnOffersFileTools`
   in `scope_test.go` checks the list. A scope the user picked still holds.
5. `finishPrompt` calls `withImages`, which sets `Images` on the last message,
   the question. Tool rounds reuse the same `msgs`, so every round of this turn
   sees the images, and no later turn does: `transcript.History` gives a later
   turn a `[image: garden-bed.jpg]` note in their place.

Logs and spans get counts: `meru.turn.images` on the span, `images` on the info
line, and a debug line `images attached` with the count and total bytes.

### Looking at a picture in the folders (images.go, tools.go)

The answer model sees a picture from the user's folders through the built-in
`view_image`, which returns the bytes in `dispatch.Result.Images` (see
[builtin](builtin.md)). Three pieces here make that work.

1. **Only a model that can see gets the tool.** `finishPrompt` calls
   `withoutViewing` beside `offerable`. It asks `a.vision` about the main model,
   through the engine's cached `/api/show` answer, and drops `view_image` from
   the specs when the model lacks `vision`, or when the check fails. It then
   records the model's name in `t.blind`. `slices.Clone` copies the specs first,
   because `slices.DeleteFunc` works in place and the caller's slice may be
   shared.
2. **The picture rides on the tool message.** `runCalls` builds each call's
   message as `engine.Message{Role: RoleTool, Content: res.Text, Images:
   res.Images}`. The engine already sends `images` for any role, so Ollama shows
   the picture to the model on its next round. The repeat cache, `t.seen`, keeps
   `Text` alone, so a repeated call never sends the bytes twice.
3. **At most `maxViewed` pictures a turn.** Eight: `view_image` shrinks each to
   about 1,800 prompt tokens, and the prompt holds 32,768. `runCalls` hands out the slots in
   its first loop, in call order, before any goroutine starts, and marks each
   call past the limit in `capped`. The goroutines only read their own mark, so
   they need no lock. A marked call still goes through `dispatch`, with
   `builtin.WithViewCapped` on its context, so it gets its `tool_calls` row and
   the tool refuses it with text the model reads.

**Telling the model.** `stablePart` adds `seeNote`, which returns
`pictureNote` when config allows `view_image` and the main model has vision.
A turn showed why: asked to itemize "these receipts" a turn after listing them,
`qwen3.6:35b` was offered the tool, called nothing, and said it couldn't read
text in images, as its own earlier answer had said. With the line, it opened
all eight. A model without vision never gets the line.

**The text-only notice.** When the turn ends with a full answer, `t.blind` is
set, and `namesImages` finds a picture in the answer, `Handle` adds
`noVisionText` to the `notice` event, after `noToolsText` and the unbacked-claim
warning. `namesImages` looks for a cited source of kind `"image"`, or a file name
that ends in `.png`, `.jpg`, `.jpeg`, `.gif` or `.webp` in the answer's text,
with the regular expression `imagePath`. The second test catches an answer that
names pictures it found through `list_folder` or a command, which it doesn't
cite.

**The suggestion.** `noVisionText`, `noVisionAnswer` and `similarAnswer` all end
with `visionSuggestion(sets)`, so the sentence lives in one place. `merud` passes
`UseVisionSets` a function that lists the model sets in config whose `main` lists
both `vision` and `tools`: a model needs tools to call `view_image`. The
suggestion names the first, as in "qwen3.6:35b can: switch to it with `/model
qwen-4bit` in meru chat, or Use for answers in Settings, Models." With none, it
points to `/model` and Settings, Models. The names come from config, never from
code.

### Which model answers (pick.go)

A turn starts with `t.tier = "main"` and the main model. A request with
`Large` set calls `useLarge`, which puts `[models] large` in `t.model` and
`"large"` in `t.tier`, or fails with `errNoLarge` when config names none.

`respond` calls `pickFast` once every routing rule has had its say, just
before it sends the `route` event. With `[router] answers = "routed"`, it gives
the turn to the fast model when the route is `direct`, the router chose it
itself (`Outcome == "ok"`) at least `easy_above` sure, `asksForFacts` says
the question asks for no facts, and the turn has no picture, no skill, no
web-first search and no Continue hand-off. Any other turn keeps main.

`asksForFacts` lowercases the question and returns true when it ends with
`?` or its first word, with trailing punctuation trimmed, is in
`factOpeners`: question words such as "what" and "who", the verbs a yes-or-no
question opens with ("is", "does", "can"), and commands such as "tell",
"explain" and "list". `slices.Contains` from the standard library does the
lookup. The rule is a plain word test, with no model call, because the fast
model can't judge its own facts: asked for the capital of Japan, it answered
"Nara" and sounded as sure as when it answered "Tokyo". `consent` runs at the start of `finishPrompt`, after the pick,
so a fast turn never asks.

`Handle` runs `respond` in a loop. When the turn's tier is fast and
`weakEnding` says its ending is `cut_off`, `capped`, `window_full`, `gave_up`
or `bad_output`, it sends an `escalate` event and builds a fresh turn with
`escalated`. That turn keeps what identifies the turn (the session, the
question, the approver, the tool call count, so IDs don't repeat) and drops
the rest. Its `noFast` keeps the router from picking fast again, so the loop
runs at most twice. The weak answer never reaches the transcript. The `done`
event names the writer in `Model`, and sets `OfferLarge` when a main answer
ended weak and a large model is set. `pick_test.go` covers each pick, an
escalation, a second weak answer that stands, and a missing large model.

### Asking before a turn leaves (consent.go)

A turn picks its answer model once, right after it opens the session:
`t.model, t.noThink = a.mainModel()`. Every later step reads `t.model`, never
`a.Main()`: the window (`answerWindow(t.model)`), the self line
(`selfIntro`), the picture note, the vision and tools checks, `answer`
itself, and the model the transcript names. A model switch during a turn
then can't split the turn between two models, and a no can swap the model
for this turn alone.

When `t.model` names an endpoint at `near-edge`, on the user's own network,
`consent` asks
before the turn builds its prompt. It sends an `rpc.Approval` with
`Kind: rpc.KindConsent`, the endpoint as `Name`, only the choices once,
session and deny, and an `rpc.ConsentInfo` that names the endpoint, its
reach, its model and `carries`: what the prompt holds, "your question", the
count of earlier turns and pictures, the profile and memories, file excerpts
and tool results. It goes through `t.approve`, the same channel a tool's
approval uses, so all three clients and `meru run --json` get it with no new
op.

- **once** sends this turn; the next asks again.
- **session** goes in `a.consented`, a map from session and endpoint to
  true, behind a mutex, held in memory only: a restart asks again.
- **deny**, or any choice it didn't offer, calls `keepHere`, which puts the
  fast model in `t.model` and the reason in `t.keptHere`, and `Handle` shows
  that as the notice: "Answered on this computer by …, since you said no to
  sending it to @lab."

An incognito chat, a job's run and a turn with no approver never ask: they
go to `keepHere` with their own reason. Each answer writes a `consent` line
to the transcript. `offMachine` puts the endpoint and its reach on the
`done` event when the answer came from one. `consent_test.go` covers each
answer, "this chat" across turns and chats, the turns that stay here, a
local endpoint that never asks, and the list.

### Handle

`Handle` has the signature of `rpc.Handler`, so `merud` passes `a.Handle`
straight to `rpc.Serve`. Its steps follow the diagram, and each is a short
method that opens its own span under `meru.turn` and writes one debug line:
`openSession` (`meru.session`), `appendLine` (`meru.transcript.append`),
`routeAndPick` (the router's `meru.route` and `meru.skills.pick`, side by
side), `searchFiles` (`meru.search`, with
retrieval's `meru.retrieve` under it), `prompt` (`meru.prompt`) and `answer`
(`gen_ai.chat`, once per round). Two details:

**The turn span and metrics are recorded in one deferred function.**

```go
func (a *Agent) Handle(ctx context.Context, req rpc.Request, emit func(rpc.Event) error, approve rpc.ApproveFunc) (err error) {
    ...
    defer func() {
        outcome := outcomeOf(ctx, err)
        ...
        span.End()
        obs.RecordTurn(context.WithoutCancel(ctx), obs.Turn{...})
    }()
```

`err` is a **named result**: the deferred function reads the error `Handle`
returns, from any of its `return` statements, and records
`ok`, `error` or `cancelled`, with the number of rounds as
`meru.turn.iterations`. `context.WithoutCancel` keeps the trace but drops
the cancel, so a cancelled turn still gets its metric. The same function
writes the turn's one info line, `logTurn`.

`approve` is the rpc server's way to ask you about a tool call. The agent
never calls it; it hands it to dispatch in each `dispatch.Call`.

**`respond` does the middle of the turn.** Routing, the route rules, the
search, the prompt and the rounds live in `respond`, which returns a
`response`: the route, the reply and the files it read. `Handle` keeps the
start (session, user line) and the end (assistant line, `turns` row, `done`).
The split lets `Handle` decide in one place what to do when the middle stops
early.

**A turn has a deadline.** `Handle` wraps the context:

```go
tctx, cancel := context.WithTimeout(ctx, a.turnTimeout)
defer cancel()
...
res, err := a.respond(tctx, t, question, history)
badOutput := errors.Is(err, engine.ErrModelOutput) && ctx.Err() == nil
if err != nil && !badOutput && (tctx.Err() == nil || ctx.Err() != nil) {
    return err // Ollama down or refusing the request, or the user hung up
}
```

`context.WithTimeout` returns a child context that ends when the parent ends
or when the time runs out, whichever comes first. `cancel` frees its timer;
`defer` runs it when `Handle` returns. Every model and tool call under `tctx`
stops when it ends: the engine's HTTP request to Ollama is cancelled, so
Ollama stops too. When `tctx` ended but `ctx` didn't, the turn ran out of time
and still answers; when `ctx` ended, you hung up and the turn fails as before.

**A turn that ends without a full answer still answers.** `endOf` names how it
ended: `timeout`, `cut_off` (the last model call stopped with
`done_reason = "length"`), `gave_up` (the answer holds no text, as when the
last round only called tools, or a thinking model stayed silent through the
one retry that `converse` gives it; see the tool rounds below) or
`bad_output` (Ollama couldn't parse what the model wrote, even after its one
retry). `endTurn` then sends the words as ordinary `token` events, so `meru`
and `meru chat` show them with no change:

- `bad_output`: `The model wrote a tool call that Ollama couldn't read, twice.
  Try asking again, or rephrase the question.`, after a blank line when some
  text streamed first. A turn that had no round left to retry gets the same
  words without "twice". `endTurn` reads `t.outputRetry` to choose.
- no text yet: `Sorry, I couldn't answer that. Try asking again, or rephrase the question.`
- some text already streamed: that text stays, and a note follows it, one for
  the deadline and one for the length limit.

**Running out of rounds (plans.go).** After `endOf`, `reachedCap` turns the
ending into `capped` when the turn used every round and wrote nothing
(`gave_up`) or a reply that `plansOnly` reads as a plan. `endTurn` then names
what the turn tried, from `t.tried`:

| The last round held | The user reads | Outcome |
| --- | --- | --- |
| a full answer | the answer | `ok` |
| nothing, with rounds left (after the one retry) | "Sorry, I couldn't answer that…" | `gave_up` |
| nothing, at the cap | "Meru used all 8 rounds of tool calls… It tried: web_search, grep ×2 (failed)…" | `capped` |
| only a plan, at the cap | the plan, then `capNote` | `capped` |
| only a plan, before the cap | nothing yet: the next round runs with `planNudge` | (the turn goes on) |

`plansOnly` reads a reply as a plan when it is under 280 characters, opens on
"Let me", "I'll", "I'm going to", "Next, I" or "Now I", and holds no list or
table; "Let me know…" and "I'll need…" don't count. A short reply whose last
sentence opens so counts too, whatever came before: "Perfect! Now I have all
three photos. Let me view the third one and then judge:" and "Looking at this
photo, beautiful family shot! Now let me check the other two photos." both
ended real turns where the next step should have run. A last sentence that
opens "Let me know" still closes an answer. `t.tried` gets one entry per
call the model made, in call order, filled after a round's goroutines all end,
so the list never depends on which call finished first. `tried` writes each
tool once with a count and its failures, such as "grep ×2 (you said no)".
`nudgesPlan` lets a round with tools on offer that ended on a plan run once
more: `converse` adds the plan and `planNudge` to the turn's messages and loops.
The transcript never holds the nudge. A real session's last round wrote "Let
me find the specific date with 20 stars." and stopped, and the turn was logged
as a full answer; another spent its 8 rounds on a web search, a refused fetch,
`top` and `pgrep`, and the user read only the sorry.

`nudgesWebDenial`, in `webdenial.go`, works the same way for a model that says
it has no web tool while the turn offers both `web_search` and `web_fetch`.
While SearXNG is down the turn has `web_fetch` alone, so "I can't search the
web" is true and gets no nudge. `deniesWebTools` looks for that
claim with a regular expression, a small pattern language for matching text.
The turn nudges once, and stays quiet after a web call failed (`t.webFailed`),
because "I can't read that page" is then true.

Both clients offer Continue after `capped`, and `continuation` tells the model
the turn ran out of tool rounds, so it chooses its calls with care.

`errors.Is(err, engine.ErrModelOutput)` looks through every error that wraps
another with `%w` (here `answer` adds `main model …:` in front) and reports
whether `ErrModelOutput` sits anywhere in the chain. A test on the error's
text would break when Ollama changes its wording.

The outcome replaces `ok` in the turn span, the `turn` log line and
`meru.turn.duration`, and goes in the assistant line's `Outcome` field. All
four values come from a fixed list, so the metric stays bounded.

**History is read before the question is written**, so the new question doesn't
show up twice in the prompt.

### Claims no tool backs (honest.go)

After the rounds, `Handle` checks the answer:

```go
if ended == "" && t.succeeded == 0 && claimsAction(rep.text) {
    notice = unbackedNotice
    unbacked = true
    if err := emit(rpc.Event{Type: rpc.EventNotice, Text: notice}); err != nil {
        return err
    }
}
```

`ended == ""` keeps the check to full answers. A turn that ended `bad_output`,
`timeout`, `cut_off` or `gave_up` gave no answer, and its text ends in Meru's
own message, so it claims nothing even when a failed round's words said
"Done." `TestBadOutputGetsNoNotice` in `badoutput_test.go` pins this.
`t.succeeded` counts the tool calls that ended `ok`; `runTools` adds them up
after each round. A turn where it stays 0 changed nothing, so an answer that
says "Done." or "I've moved the folder" is wrong. `claimsAction` looks for
such a sentence. It takes the code blocks out (`withoutCode`), splits the rest
into sentences (`sentences`), and tests each one against a few regular
expressions:

| Pattern | Catches |
| --- | --- |
| `claimDone` | a sentence that opens with "Done" and a stop: "Done.", "**All done!**" |
| `claimNowAt` | "It's now at ~/Projects/garden", "The folder is now in ~/Projects" |
| `claimPassive` | "The file has been saved to ~/Projects" |
| `claimFirst` | "I've moved the folder", "I just sent the email" |
| `claimMade` with `namesThing` | "I've created the file ~/notes/plan.md", but not "I've created a short plan:" |
| `claimOpening` with `namesThing` | "Updated the HTML dashboard with a new column", but not "Updated weekly, the page lists releases" |

A sentence that ends in `?`, or that `notClaim` matches ("if", "want me", "I
can", "I'll", "not", any "n't"), is a question, an offer or a denial, and
never counts. `claimMade` needs `namesThing` because a model also creates,
updates and writes text in the chat itself: "I've updated the function below"
changes nothing on the computer and says so. `claimOpening` came from a turn
that called no tool and answered "Updated the HTML dashboard with a Daily
Calls column…": no "I", so no rule matched. It wants the verb first, then
"the", "your", "a", "an", "it" or "them", and a thing `namesThing` knows, which
now includes a page, a dashboard, a document, a report, a draft and a
spreadsheet. `claimMade` also takes fixed, corrected, edited, changed, replaced
and added.

The check runs only when `t.succeeded` is 0, and `runCalls` counts a call
there only when it ends "ok" and `builtin.ReadOnly` says the tool can change
something. A real turn ran `grep` three times on a page, wrote nothing, and
answered "I've fixed all instances … in the HTML file". When every success
counted, the greps silenced the check, and the next turn built on the false
claim. A read can't back a claim of a change, so the read-only built-ins no
longer count; `write_file`, an MCP tool or a command still does.

The warning goes out as a `notice` event, after the last token and before
`done`, and into the assistant line's `Notice` field. The turn span gets
`meru.turn.unbacked_claim` and the `turn` log line `unbacked_claim=true`, never
the text.

The rules will miss a claim in words they don't list, and flag a "Done." at
the top of a poem you asked for. They are plain enough to read in a minute and
test in a table, which matters more here than catching every phrasing: a
warning that fires by surprise would teach you to ignore it.

A second check catches an answer that says it called a tool when it didn't,
as in "I called the `datetime` tool" or "I ran date". It runs on every full
answer, because a turn that ran `grep` can still claim a `datetime` call:

```go
if tool, ok := a.unbackedToolClaim(ctx, t, sess, rep.text); ok {
    unbacked = true
    if notice == "" || t.calls > 0 {
        notice = strings.TrimSpace(notice + " " + callNotice(tool))
    }
}
```

`toolClaims` splits the answer into sentences as `claimsAction` does and skips
the same questions, offers and denials. A sentence counts when one of these
matches:

| Pattern | Catches |
| --- | --- |
| `callFirst`, with `toolWord` or an allowed tool in backquotes | "I called the `datetime` tool", "I've used the grep tool", but not "I used your notes" |
| `runProgram` | "I ran date", "I executed `ls`" |
| `usingTool`, in a sentence with `firstPerson` | "I found it using the grep tool", but not "You can search using the grep tool" |
| `toolResult` | "The datetime tool returned 15:25", "According to the `datetime` tool" |

Each claim keeps the tools it names: allowed tool names that appear in it, a
word in backquotes when the sentence says tool or command, and the program
`runProgram` found. `shortTool` cuts each name to its last dot-separated part in
lower case, because the model sees `notes.search` while dispatch writes tool
`search` on server `notes` in the transcript.

`unbackedToolClaim` builds the list of calls that count: `t.called`, which
`runCalls` fills with every call the turn made, and `sess.CalledTools`, which
reads the `tool_call` lines of this turn and the `[agent] history_turns` turns
before it from the transcript. The earlier turns count because a follow-up
such as "how did you get this?" answers about them. It reads the transcript
only when `toolClaims` found something, so most turns pay nothing.
`unbackedCall` then says a claim is backed when one of its tools ran, or, for
a claim that names none, when any tool ran. The notice reads "Meru didn't run
datetime for this answer, though the answer says it did." On a turn with no
calls that also claims an action, `unbackedNotice` already says no tool ran,
so the second sentence stays out.

`TestMadeUpTime` replays the real failure with a fake model: the first answer's
prompt must end with the time, and the follow-up "I called the `datetime`
tool" must get the notice. `TestToolClaimBackedByHistory` checks that a call
in the earlier turn backs the same claim.

A third check reads the files an answer links. Asked for "a link to the html
you generated", `qwen3.6:35b` called `web_search` twice and no `write_file`,
then answered "Here it is:" with a `file://` link into `~/meru-output`. No
file was there, and no sentence matched a pattern above, so `Handle` also runs
`missingFiles` on every full answer:

```go
if missing := missingFiles(rep.text); len(missing) > 0 {
    unbacked = true
    notice = strings.TrimSpace(notice + " " + missingNotice(missing))
}
```

`missingFiles` finds each `file://` URL with the regular expression `fileLink`,
outside code blocks, trims a stop that ends the sentence, and turns it into
a path with `rpc.LinkPath` (see [rpc.md](rpc.md)). That undoes `%20`, keeps
a Windows drive in either form of link, and puts the home folder, the
`home` argument, in place of a `~`. Models write `file:///~/repos/…`
because merud shows them paths as `~/repos/…`; before `LinkPath`, every
such link counted as missing, and a real Windows turn warned about five
files that were there. `os.Stat` then
asks for the file. Only `fs.ErrNotExist` counts, checked with `errors.Is`,
so a folder the user can't open doesn't raise a false alarm. The notice names
the path: "The answer links …/dashboard.html, which doesn't exist on this
computer." `TestLinkPath` checks each form of link, the Windows ones
included, on every system. `TestMissingFiles` covers links that are there, missing, bare,
with a space, repeated, in a code block and on the web; `TestMissingFileNotice`
replays the real turn with a fake model, a `web_search` call and a link to a
file in a temporary folder.

A fourth check reads an answer that says Meru made or changed a file. The
first check runs only when `t.succeeded` is 0, so a successful call that could
change something silences it. A real turn downloaded a family photo, which succeeded, wrote nothing, and
answered "I've downloaded your photo and rebuilt the card with it". So the
`turn` struct has a field, `wroteFiles`, that `runCalls` adds one to for each
successful `write_file` or `edit_file` call, and `Handle` runs:

```go
if !unbacked && t.wroteFiles == 0 && claimsFileWork(rep.text) {
    unbacked = true
    notice = strings.TrimSpace(notice + " " + fileClaimNotice)
}
```

`!unbacked` keeps it quiet when the first check already warned, so one answer
doesn't get two notes on the same claim. `claimsFileWork` splits the answer
into sentences as `claimsAction` does, turns a curly `’` into `'`, and skips
the same questions, offers and denials. A sentence counts when it matches one
of two regular expressions and also `fileThing`, which names a file, a page, a
card, a picture, a document or a `~/` path:

| Pattern | Catches |
| --- | --- |
| `claimBuilt` | "I built the card", "I've rebuilt it", "I've downloaded your photo and rebuilt the card", but not "I found the photos you made" |
| `claimThingNow` | "The card now uses your photo", "The card is ready" |

`claimBuilt` has two halves joined by `|`, which means "or" in a regular
expression. The first is "I", "I've" or "I have", one word allowed between,
then a verb such as built, made, embedded or saved. The second lets other
words come between "I" and an "and", then the same verbs, for the second verb
of "I've downloaded your photo and rebuilt the card". The notice reads "The
answer says Meru made or changed a file, but this turn wrote or edited no file.
Ask again to have it saved."

`TestClaimsFileWork` runs the sentences from the real chats and the ones that
mustn't match, and `TestFileClaimAfterADownload` replays the turn with a fake
model: one successful download, no write, and the claim, which must get the
notice.

### A failed call the answer goes without (honest.go)

A real turn called a server's list tool without the account ID it needs. The
server refused, the model never called again, and it answered "nothing today"
from a file three weeks old. So `Handle`, after the amounts check, runs:

```go
if n := failedCallsNotice(t.tried, rep.text); n != "" {
    notice = strings.TrimSpace(notice + " " + n)
}
```

`t.tried` holds each call the model made this turn, with its outcome.
`failedCallsNotice` keeps each tool whose call ended `error` or `timeout` and
that no later call to the same tool fixed. `slices.ContainsFunc` answers
"does any later call match?" with a small function, so the loop reads as the
rule it checks. A call the user declined, or one the allow lists refused,
doesn't count: the user knows about those. The notice stays quiet when the
answer itself says something didn't work, which `failureWords` matches with
words such as "failed", "couldn't" and "unable", outside code blocks.

`TestFailedCallsNotice` covers a fixed call, an answer that owns up, a timeout,
a declined call and two failed tools; `TestFailedCallNoticeInATurn` replays the
real turn with a fake model and a tool that fails for a missing argument.

### Amounts the turn didn't read (amounts.go)

A fourth check looks at money. Asked what a hotel stay cost, a model read the
receipt and then wrote a total the receipt didn't hold. So `Handle`, after the
missing-files check, runs:

```go
if (t.readTools > 0 || route != "direct") && !t.sawPicture && len(t.images) == 0 {
    if n := amountsNotice(unreadAmounts(rep.text, t.read)); n != "" {
        notice = strings.TrimSpace(notice + " " + n)
    }
}
```

Four `turn` fields feed it, all guarded by `t.mu`, since the calls of one
round run in their own goroutines. `read` is a slice of strings: everything
the turn showed the model that isn't an earlier answer. `readChars` counts its
length. `readTools` counts the successful tool results in it. `sawPicture`
turns true when a tool result carries a picture, such as `view_image` on a
receipt. A picture's amounts reach the model as pixels, which the check can't
search, so with a picture, or an attached image in `t.images`, it stays quiet.
With no successful tool result it stays quiet too: an answer from the model's
own knowledge, such as "a night in a city hotel often costs about $250", has
nothing to check against.

`noteRead` adds text to `read`. `runCalls` calls it with each successful tool
result, then bumps `readTools`. `finishPrompt` calls it with the question, the
recalled memories, the file excerpts and the web section, and with each
earlier message whose role is `engine.RoleUser`. Earlier answers stay out, so
a figure the model moved from one trip to another doesn't count as read.
`noteRead` stops at `maxReadChars`, `2 << 20`, which is 2 shifted left 20
bits, or 2 MiB, and cuts the last piece to fit. The `...string` parameter lets
a caller pass any number of strings, which arrive as a slice.

`unreadAmounts` first builds a set of every number in `read`. Go has no set
type, so it uses `map[int64]bool`: `seen[c] = true` adds a value, and `seen[c]`
reads false for one never added, because a map returns the zero value for a
missing key. `numberPattern` finds each number, and `cents` turns "1,042.25"
into 104225: it drops the commas, parses the rest with `strconv.ParseFloat`,
multiplies by 100 and rounds with `math.Round`, so floating-point error such as
57199.99999 still lands on 57200. Comparing whole hundredths makes `$572` and
`572.00` the same value, and `EUR 27.00` the same as `€27`. `cents` refuses
anything over 1e13, since a number that long is an ID.

Then it reads the answer, with fenced code taken out by `withoutCode` (from
`honest.go`) and inline code by the regular expression `inlineCode`, since code
may hold sample figures such as `echo $9.99`. `amountPattern` finds an amount:
a currency sign or code before the number (`$95.18`, `€ 27`, `EUR 1,042.25`)
or a code after it (`27.00 EUR`). `(?:…)` in a pattern groups without
capturing, so only the number lands in a submatch; `FindAllStringSubmatch`
returns, for each match, the whole match and then each captured group, and
group 1 or group 2 holds the number. An amount whose value isn't in `seen`
joins the list as the answer wrote it, and goes into `seen` so the list names
it once.

`amountsNotice` writes the notice: "This amount isn't in what Meru read this
turn, so the model worked it out: $95.18. Check before you rely on it.", or
"These amounts aren't" for more than one. It names at most `maxAmountsNamed`,
five, then "and 2 more". The check makes no model call. It misses an amount
written in words, and passes a made-up amount that equals any number the turn
read, such as a room number.

`TestUnreadAmounts` covers amounts read and not, `$286` against `$286.00`,
codes before and after, an amount named twice, and inline code. `TestAmountsNotice` checks the one, many and "more"
forms. `TestAmountsCheckInATurn` runs a fake turn whose mail tool returns a
hotel folio: an answer with a made-up tax total gets the notice, one that
quotes the folio gets none, and one with no tool call gets none.

Percentages run through the same steps. `readNumbers` builds the `seen` set
once for both checks. `unreadPercents` reads the answer with `percentPattern`,
a number followed by `%` or the word "percent"; the pattern leaves a minus sign
outside its group, so "-8.47%" and a read "8.47" match. It adds 0 and 10000,
0% and 100%, to `seen` first, since "none" and "all" need no source.
`percentsNotice` says the model "worked it out or recalled it", because a
percentage often comes from memory, as "down ~12%" did in the real turn that
drove the check. `namedList` writes the "a, b and 3 more" list for both
notices. `TestUnreadPercents` and `TestPercentsNotice` cover the cases.

### The tool catalog (catalog.go)

On a tools turn in the auto scope, `finishPrompt` hands its tool list to
`catalog`, which splits it in two when `load_tools` is among the tools. Meru's
own tools, whose names have no dot, and the groups `keptGroups` picks go to the
model in full. The other groups wait in `t.deferred`, a map from group name to
its specs, and `catalogText` writes them into the system prompt as a list: the
head that says to call `load_tools`, then each group in name order, one line per
tool from `firstSentence`. `slices.Sort` sorts the group names, since a Go map
hands its keys out in a different order each time.

`keptGroups` reads the same signs `toolTarget` reads, per group: the group's
name in the question (`namesFolder`), a noun from its tool names
(`groupNouns`, then `nounMatch`, now shared with `asksAboutToolNoun`), a records
question and a mail or calendar tool, a picked skill's tools (`t.skillTools`,
set in `respond`), and the calls the last two answers' tool notes list
(`notedCalls`, now shared with `followsServerTurn`).

After each round, `converse` asks `t.loadGroups` which deferred groups the
round's calls loaded: the group a `load_tools` call names, or the group of a
deferred tool the model called by its full name. Those specs join `specs` for
the next rounds, through `slices.Concat`, which builds a new slice. `checkCalls`
doesn't count a call to a deferred tool as a call to a tool the round didn't
offer, since the catalog listed it. With no `load_tools`, or a scope the user
picked, `catalog` returns the list as it was.

`TestKeptGroups` is a table of the signs, `TestCatalogText` checks the text,
`TestCatalogTurn` runs a calendar question whose first round offers Google in
full and Robinhood by name, and whose second round, after a `load_tools` call,
offers Robinhood too. `TestCatalogOffWithoutLoadTools` checks the old behavior.

### After a stopped question (stopped.go)

`History` leaves out a question with no answer, so the turn after a stopped
one never sees that tools ran for it. `stoppedCalls` walks the transcript from
the end: an `assistant` line first means the last question was answered, and
it returns 0; otherwise it counts the `tool_call` lines the model made
(`Caller` empty) back to the last `user` line. `Handle` keeps the count in
`t.stopped`, except on a Continue turn, whose hand-off carries the results.
`finishPrompt` passes `stoppedText(t.stopped)` as the `stopped` section, which
`prompt` adds after the web section, and `Handle` adds `stoppedNotice` when the
answer called no tool (`t.calls == 0`) on a route other than `direct`.
`TestStoppedCalls` is a table, and `TestAfterStoppedTurn` seeds a transcript
with a stopped question, runs the same question again, and checks the note and
the notice, then that both are gone on the turn after.

### Links nothing in the chat gave (links.go)

A model can make up a web link that looks right. Asked for a ghazal on a poetry
site, one built a link from the poem's words; it opened the site's list of
ghazals, not the poem, and three more made-up links followed into a page the
model saved. The check runs under the amounts check's rule and adds a notice
naming each link no search, page, tool result or message of the user's in the
chat holds.

`linkPattern` finds each `http` or `https` link, in prose, in Markdown's
`[text](url)` and in an HTML attribute. `linkKey` turns a link into the form the
check compares: the scheme and host in lower case, the fragment and trailing
punctuation and slash dropped. `linksIn` builds a set of those keys from any
number of texts. `chatLinks` builds the set from a transcript's `tool_result`
lines and the user's lines; `Handle` keeps it in `t.chatLinks` from the lines it
reads at the start of the turn, the same lines `readOutside` reads. Earlier
answers don't count, so a link the model made up once stays made up.
`unsourcedLinks` returns each link in the answer, code included, that neither
that set nor this turn's `read` holds; `linksNotice` names up to three, with
"made it up" for one and "made them up" for more.

The same chat showed two more gaps, both in `honest.go` and `plans.go`. The
claim patterns missed "Yes — saved at …", now `claimSavedTo`, and "I stripped
those off", now one of `claimMade`'s verbs. And the model copied the history's
tool record into its answer with a square bracket, "[Meru's record of the tools
this turn ran …]", where Meru writes a round one, so `withoutMeruNotes` let it
stand. `meruNoteStarts` now holds the square form too, cut to the end of the
text like the round one, and `runCalls` sets `t.copiedNote` when it cuts a note,
so the answer gets `copiedNoteNotice`.

A later turn of that chat showed three more. The model said "Yes, I fixed it
in the last answer" and "The page at [poetry-links-collection.html](file:///…)
now has clickable links" with no tool run, so `claimsAction` gained
`claimEarlier`, a claim about an earlier turn that needs a time word such as
"in the last answer" or "already", and `claimsFileWork` gained
`claimLinkedNow`, which lets a link or a path sit between the thing and "now".
The model also copied two notices in square brackets, so `withoutMeruNotes`
now runs `bracketNote` over the whole answer and cuts each bracketed span that
`isMeruNote` knows: one that opens with "Meru" or "Meru's", or holds a phrase
from `noticeMarks`. The regular expression wants a character after the `]`
that isn't `(`, or the end of the text, so a Markdown link stays. And "check my
email and send a hello to her from Meru, and look up …" read as a request for
the web, so web first searched the whole sentence; `askedCalls` now returns no
call when `webQuery`'s text has more than `maxAskedWords` (12) words.

`TestUnsourcedLinks` replays that chat's links: the real ones from a search and
an email pass, the made-up one fails even after an earlier answer gave it, and
links in a page the model writes count. `TestLinksNotice` checks the forms, and
`TestCopiedRecordNotice` runs a turn that copies the record.

### Links to the files a turn saved (saved.go)

The notice says a link is wrong; `savedLinks` keeps the link right in the
first place. In a real session `write_file` saved a report and handed the
model its link, and the model answered "Click the link above", pointing at a
tool result the user never sees. Asked for the link next turn, it made up a
file name. So `runCalls` reads each successful `write_file` result with
`builtin.Written`, which returns the file's name and `file://` link, and
keeps them in `t.saved`. Before the checks above, `Handle` asks `savedLinks`
for a line that links each saved file the answer doesn't, by link or by
path:

```text
Saved: [report.html](file:///Users/you/meru-output/report.html)
```

`Handle` streams the line as the answer's last tokens and adds it to
`rep.text`, so the transcript holds it and the next turn's history gives the
model the true path to copy. A turn that ran out of rounds after it saved a
file gets the line too. `TestSavedLinks` covers an answer that points
elsewhere, one that holds the link or the path, a made-up name, and two files
with one written twice.

### searchFiles

On a file turn, `Handle` calls `searchFiles` between routing and the prompt.
`aboutFiles(route, target)` says which turns those are: `search` and
`search+tools` always, `tools` unless the question points at a connected tool
(see the tool rule below), and `direct` never. `tools` searches because the
router sends some questions about your files there, and an answer from the
files beats one from the model alone.

One rule runs before all the others, in `rewrite.go`. A question that gives
the text to change, such as "rewrite\nMeru is great" or `proofread this: "…"`,
needs nothing from the files, so a `search` route becomes `direct`:

```go
givenText := writingOnText(question)
if givenText && dec.Route == "search" {
    dec.Route = "direct"
}
```

`writingOnText` asks the regular expression `writingVerb` whether the question
opens with rewrite, proofread, translate or one of nine other writing verbs,
after an optional "please" or "can you". `FindStringIndex` returns where the
match starts and ends, as a two-number slice, or `nil` for none. Then
`strings.ContainsAny` checks the rest of the question for a line break, a
colon or a double quote, the marks that show the text follows. A single quote
doesn't count, because "rewrite what's in my notes" holds one and asks about
the notes. The two rules that move a `direct` turn to search skip a turn
where `givenText` is true, so a rewrite of text that says "meru" stays direct.

The router sent `rewrite "Meru streamlines my workflow by handling my tasks
efficiently."` to `search` at 0.518 against 0.425 for direct, most likely
because the text says "my workflow" and "my tasks". Changing the router's
prompt fixed that question but lowered its score on the labelled set, so the
fix sits here instead. `TestWritingOnText` in `rewrite_test.go` is a table of
questions that do and don't give their text, and `TestGivenTextGoesDirect`
runs a turn the fake router sends to search and checks that the `route` event
says direct.

`thanks.go` adds a second rule of the same kind. `thanksOnly` takes a message of
thanks, praise or greeting, such as "great job Meru! Yay!!!", and `respond`
sends it direct from any route. The regular expression `\p{L}+` pulls out each
run of letters, so punctuation and emoji drop out. Every word must be in
`thanksCore` or `thanksFiller`, or be a typo of a core word, and at least one
must be core, with no question mark and at most `maxThanksWords` words. `typoOf`
takes a word that keeps a core word's first letter and sits one edit away, or two
for a word of six letters or more. `editDistance` counts the edits with the usual
table: `d[i][j]` holds the distance between the first `i` letters of one word and
the first `j` of the other, and a swap of two neighbours counts as one edit, so
"thnaks" is one from "thanks". The typos came from a second real turn: "you did a
greewat job meru" missed the first, exact-word version on the typo and on "did",
and took 47 seconds.
`chatter` then joins `givenText`, so the folder and past-chat rules skip the
turn, and it also stops `toolTarget`, `followsServerTurn` and a picked skill's
tools from widening it. With `answers = "routed"`, the fast model replies.
"yes" and "ok" stay off the list: they often answer a question Meru asked, and
that turn needs the tools. The rule came from a real turn: the router scored
"great job Meru! Yay!!!" below `min_confidence`, the turn took the
`search+tools` fallback, and the main model read a 39,844-token prompt for 52
seconds before a short thank-you. `TestThanksOnly` in `thanks_test.go` is a
table of messages, typos and near misses such as "create a job" included,
`TestEditDistance` checks the edit count, and `TestThanksGoesDirect` runs that turn with the fake
router's low-confidence fallback and checks it goes direct, searches nothing
and offers no file tool.

`unsure.go` runs before both, right after the router. `Handle` reads the
transcript once at the start of the turn, and `lastRoute` walks its lines
from the end to the newest `assistant` line with a route; it lands in
`t.lastRoute`. `keepRoute` gives that route in place of the fallback when the
router's outcome is `low_confidence`, and leaves a sure route, a `degraded`
router and a chat's first question alone. Ollama's own log showed the reason.
The answer model keeps one prompt in its cache, and a tool route puts about
30,000 tokens of tool schemas at the front. A direct turn's prompt offers a
few tools, so the next tool prompt shared almost nothing with the cached one,
and Ollama re-read all 39,844 tokens of "great job Meru!" in 45 seconds. A
follow-up on the same route reads only what changed. `TestKeepRoute` and
`TestLastRoute` are tables, and `TestUnsureFollowUpKeepsRoute` runs a direct
turn and then an unsure follow-up through `seqRouter`, and checks the second
stays direct and offers no `read_file`.

The next rule: when the router says `direct` and the question names an
indexed folder, the route becomes `search`:

```go
if dec.Route == "direct" && !givenText && a.search != nil && namesFolder(question, a.folderNames) {
    dec.Route = "search"
}
```

`namesFolder` splits the question into words with `words` and looks for one of
the folder names. It matches whole words and ignores case, so "Meru" and
"meru's" match `meru` and "merudaemon" doesn't. Even with the folders in its
prompt, the router sent "what database does Meru use to store its index?" to
`direct` at 0.621, and the model made up an answer. A wrong guess costs one
search of about 50 ms, and the model uses only the excerpts that help. "hey
meru, what's the capital of France" searches too, because the assistant shares
its name with the folder. The `route` event, the turn's log line and its span
show `search`, with a debug line that says why; the router's own `meru.route`
span and metric keep what the router chose.

The same gap hits a question about past chats. The router sent "check my
previous conversations with you, what were they all about" to `direct`, which
offers neither the recalled sessions nor the file tools that read every chat,
and the model said it had no access to past conversations. So a `direct`
question that `aboutPastChats` accepts becomes `search` too, while search or
the file tools are on (see [Earlier conversations](#earlier-conversations-earliergo)).

A second rule does the same for tools. `toolTarget` (toolnouns.go) looks for
eight signs that a question points at a connected tool, and returns the first
it finds as words for the log line, or `""` for none:

| Sign | Example | Found by |
| --- | --- | --- |
| names a tool server | "search my obsidian vault" | `namesFolder` over `toolServers` |
| asks Meru to remember | "remember that my name is Dana" | `asksToRemember` |
| names Apple Notes | "search my Apple Notes for the garden plan" | `asksForAppleNotes`, the word pairs "apple notes", "apple note" and "notes app", while the Apple Notes tools are on |
| asks for a schedule | "every weekday at 7, brief me on my calendar" | `asksToSchedule`: "schedule" or "scheduled"; a word in `repeating` ("daily", "weekly"...); "every" or "each" before a word in `recurring` ("weekday", "morning", "other", "tuesday"...); or "job" with a time of day ("8am" by `clockTime`, or a word in `timeOfDay`), while `schedule_job` is on. "every file" and "the Blue Origin job posting" don't count |
| asks for the web | "search the web: what is SearXNG?" | `asksForWeb`, with the phrases in `webPhrases` |
| gives a web address | "what does https://acme.example/flow say?" | `givesURL` |
| asks about the user's records | "what did I spend on my last trip to nyc" | `asksAboutRecords`: a word in `recordWords` ("trip", "hotel", "folio", "receipt", "spent", "booked"...), alone or with its plural cut by `singular`, while any MCP tool is offered |
| names what a tool handles | "what was the last email I sent?" | `asksAboutToolNoun` |

When it finds one and the route is `direct` or `search`, `withTools` adds the
rest: `direct` becomes `tools` and `search` becomes `search+tools`.
`toolServers` reads the server names from the tool names: `obsidian` from
`obsidian.obsidian_simple_search`, `research` from `a2a.research.summarize`.
It leaves out the built-in tools, whose owner, `meru`, is also the
assistant's name. `Handle` reads the tools on each turn, because the
configure tool can add a server while `merud` runs. In testing, the router
sent "Search my Obsidian vault for notes mentioning 'AI'" to `search`, and
the model, offered no tools, said it couldn't search the vault.

The records sign does one more thing. When `target` is `signRecords`,
`respond` calls `addRecordsSkill` (skills.go), which adds `recordsSkill`,
`mail-research`, to the picked skills if the pick left it out, the registry
holds it, and config offers at least one tool its `allowed-tools` names. The
pick runs on the fast model, which chose no skill for "what did I spend on my
last trip to nyc" in three tries out of three; without the skill's Gmail rules
the model searched for the city's name and missed a receipt from a hotel just
outside it. `TestRecordsQuestionLoadsMailSkill` checks both sides: mail tools
on loads the skill's body, another server alone doesn't.

`toolnouns.go` also holds `ConnectedTools`, which tells the router what is
connected before it picks, so it needs these signs less. It reads config, not
the live tool list, so a server that hasn't connected yet still counts. For
each MCP server and A2A agent that allows a tool it writes the name and up to
five nouns, through `describeSource`, which hands the allowed names to
`toolNouns` as `server.tool`, the way dispatch names them:

```go
ConnectedTools(cfg) // ["google (gmail, message, thread, event, drive)", "obsidian (vault)", "git-log", "web search"]
```

Each `[[commands]]` entry adds its name. Of the built-ins only the web goes
in, as "web search", or "web pages" when `web_fetch` is on without SearXNG:
adding "remember" and a second web entry cut the router's accuracy on the
labelled fit set from 0.907 to 0.850. `merud` passes the list to the router;
see [router.md](router.md). The signs above stay: on the labelled set the
tool-server sign still catches the two Obsidian questions the router sends to
`search`, and the tool-noun sign still rescues one email question.

`Handle` keeps what `toolTarget` found in `target` and uses it a second time,
in `aboutFiles`: a `tools` turn with a target isn't a file turn, so it skips
the search.

```go
fileTurn := aboutFiles(dec.Route, target)
```

Before this rule, "search the web for the latest Go release" searched your
folders too. The excerpts crowded the prompt and cost time, and `web_search`
numbered its results from `[1]` as the excerpts are, so a `[1]` meant for a web
page also named the first excerpt, and the Sources list under a web answer
showed one of your files. Web results now take the numbers after the excerpts,
from the turn's counter (see [builtin](builtin.md)). The file tools stay
on offer on such a turn, so the model can still look at your files when it
has to. `search` and `search+tools` keep their search whatever the question
says: the router, or the folder rule, saw files in it. So "search my obsidian
vault", sent to `search` and moved to `search+tools`, still searches.

Then the search:

```go
if a.searchesFirst(fileTurn) {
    var sources []rpc.Citation
    files, sources, docs, err = a.searchFiles(ctx, searchQuery(question, history))
    ...
    if len(sources) > 0 {
        emit(rpc.Event{Type: rpc.EventSources, Sources: sources})
    }
    files = joinSections(files, a.earlierSection(ctx, searchQuery(question, history), sessionID))
}
memories := a.memorySection(ctx, searchQuery(question, history))
msgs := a.prompt(ctx, history, question, memories, files, a.skillsSection(ctx, picked), len(specs) > 0)
```

- **What it searches for.** No model rewrites the query, so `searchQuery`
  uses the question. A question with at least three words that aren't filler
  (`subjectWords`, `standaloneWords`) is searched alone: it names its own
  subject. "i think i did some work on the bakery site, remind me" has four
  (work, bakery, site, remind). In testing, a question like it about a work
  project, searched together with the question before it about a trip, came
  back with travel papers and no project notes. A shorter question is a follow-up, and `searchQuery` adds one earlier
  question after it, because "and the one after that?" finds nothing alone.
  "how long was the stay?" has two subject words, so it still borrows; the
  filler list also holds words that point back, such as one, other, after and
  those. It walks back from the
  newest and takes the first one that `namesSubject`: a question with at least
  one word that `isFiller` doesn't list. The filler list holds short common
  words and the words people use to retry, such as try, again, search, check,
  last, question, docs, files and notes. So "search again i think it is
  specified", after "try the last question again now", after "what database
  does meru use", searches for `search again i think it is specified` and `what
  database does meru use`. The question goes first: keyword search keeps only a
  query's first 32 words.
- **What the model sees.** `retrieve.Format` numbers the excerpts `[1]`,
  `[2]` and so on, each under a citation line with its file, heading and
  lines. `searchFiles` puts `citeRule` in front of them, which tells the model
  to cite with `[n]`, to cite only the numbers listed, and never to invent a
  source. The whole section joins the end of the system prompt, because some
  chat templates accept a system message only in first place.
- **When it finds nothing.** An empty index, a search with no match, and a
  search that fails all give the model the `noResults` note ("found nothing
  relevant … don't cite any files") and no `sources` event, and the turn
  answers anyway. On a turn that offers `web_search`, `noResultsWeb` takes its
  place: it says to call `web_search` for how to use a program or for anything
  that may have changed, and to answer from memory otherwise. `respond` lists
  the turn's tools before the search to know which note to use.
  `noResults` says "answer from what you know", which would contradict the web
  line in the tools note (below). A failed search is logged as a warning; only a cancelled
  turn stops here.
- **Paths.** `shortPath` writes a file under your home folder as
  `~/notes/garden.md`, for the model and for the client. Other paths stay
  whole. Before it shortens them, `searchFiles` keeps each file's full path
  once, in the order the results rank them, and returns that list as `docs`
  for the transcript. A shortened path would read differently on a machine
  with another home folder.
- **The sources event** lists every excerpt the model got, numbered as the
  prompt numbers them, with its heading, lines or page, and score. It goes out
  before the first token, so a client can show it however it likes; `meru`
  and `meru chat` show the ones the answer cites (see `rpc.Cited`).
- **The metric.** `meru.context.tokens` with `section = "chunks"` records the
  section's size, estimated as characters divided by four.
- **The numbers go on.** `Handle` keeps the sources in `t.sources` and their
  count in `t.cites`, so excerpts that `search_files` returns later in the turn
  number from 11 after ten up-front ones (see the tool rounds below).

**Agentic retrieval.** `searchesFirst(fileTurn)` is `fileTurn`, a
Searcher, and `!a.agentic`. With `[index] retrieval = "agentic"` it is false
on every route, so the turn has no file excerpts, no `noResults` note, no
up-front `sources` event and no earlier conversations, which hang off the same
`if`. The profile and the recalled memories stay: they cost one embedding, and
they are about you, which no file tool can find. The routes still offer what
they offered, so `search` gets the four file tools, and on a file turn
`exploreNote` tells the model to use them (see `fileToolsNoteFor` below). The folder rule still turns a
`direct` question that names an indexed folder into `search`, which is now how
that question gets the file tools. `ARCHITECTURE.md`, "Retrieval", has the
numbers that compare the two modes.

### Questions about Meru itself (self.go)

"Do you send any tracking data to the cloud?" once routed `search+tools`. The
search found the telemetry code of a project in the user's indexed folders, about
40,000 tokens went into the prompt, and the model answered about that project. It
never called `about_meru`, though the prompt says to for questions about itself.

`aboutMeru(question)` spots such a question with two regular expressions and two
guards. A regular expression, from Go's `regexp` package, is compiled once into a
package-level `var` with `regexp.MustCompile`, which panics at startup on a bad
pattern, a programmer's mistake, not a user's. `(?i)` makes a pattern ignore case.

- `selfTopic` must match: a word about what Meru is, does or sends, such as
  `send`, `telemetry`, `data`, `privacy`, `model` or `version`.
- `selfSubject` addresses Meru: its name, or "you" as the subject ("do you",
  "are you", "who are you"). Then the question counts, as "do you store my data
  in the cloud" does.
- `selfOwner`, "your", counts only without "my" or "our" (`userThings`).
- `userTask` takes out a request for a task, such as "can you search my files for
  telemetry".

When it holds, `respond` skips the search of the files, unless the question
names an indexed folder (`namesFolder`): someone who indexes Meru's own code can
ask "what database does Meru use?" and get the code too. `selfFirst` then runs
`about_meru` through `runCalls` as `CallerMeru`, the path `runWebFirst` uses, so
the call gets its `tool_calls` row and transcript lines. Its facts go into the
prompt after `selfIntroRule`, which says "you" means Meru. `TestAboutMeru` holds
the phrasings on both sides of the line, and `TestSelfQuestionTurn` replays the
real turn.

### Web first (webfirst.go, webnotes.go)

A real session showed a model at its worst with the web. Asked about a product
newer than its training, it searched for an older product with a similar name
and answered about that one. Three follow-ups to a page the user pasted called
no web tool and made up features. "do a web search about quick and educate
yourself" routed `direct`, and the model called `web-research`, a skill, as a
tool. So for some questions `merud` searches itself, before the model's first
round.

**When.** `respond` sets `t.webFirst` to one of two reasons, or leaves it empty:

| Reason | Test | Calls |
| --- | --- | --- |
| `asked` | `askedWebFirst`: the question asks for the web (`asksForWeb`) or gives a URL (`givesURL`), and the tool it needs is on; or, in `respondScoped`, the scope is web | `askedCalls`: `web_fetch` per URL, two at most, or one `web_search` on `webQuery` |
| `named` | `namedWebFirst`: the turn searched files, no tool is the target, `web_search` is on, the question doesn't say "my" or "our", `namedThing` finds a name, `filesCover` says the excerpts don't hold it, and `inHistory` finds it in no earlier message of the chat | `namedCalls`: one `web_search` on `namedQuery` |

`asksForWeb` reads the phrases in `webPhrases`, each a list of lower-case
words matched whole against `words(question)`: "search the web", "look it up",
"online", "do some research" and the rest. `askPhrase` walks the question's
words and tries every phrase at each place, longest first, so `webQuery` can
cut "search the web" whole:

```text
"can you search the web for Acme Flow pricing?"  ->  "Acme Flow pricing"
```

`webWords` deletes the phrases, then a closing instruction, then the filler
words at either end (`isFiller`, the same list the file search uses), then a
closing "?". `instructionAt` finds the closing instruction: "and" or "then"
before a verb that asks for an answer ("and tell me what it is"), or a length
at the very end ("in three lines"). The cut needs a word before it, so a
question made of an instruction alone keeps its words:

```text
"contoso relay and tell me what it is in three lines"  ->  "contoso relay"
```

`webWords` also says whether the question speaks only of the web: nothing is
left, or fewer than three subject words are left and one of them is a
`reachWord`, such as "have", "access" or "use". Such a follow-up searches for
the latest earlier question that doesn't, through `earlierWebWords`, cleaned
the same way and with nothing glued on. A real follow-up, "you have accerss to
web search", used to search for "have accerss" glued to the question before
it. Any other follow-up that is too short gets the earlier question after it,
through `searchQuery`, as before. `TestWebQuery` covers each shape, and
`TestSongSessionReplay` replays the real session with an invented song.

**Named things.** `namedThing` walks the question's words once and returns the
first name. A term in double quotes wins. Otherwise it collects runs of
capitalised words and flushes a run when a word isn't capitalised, is in
`stopName`, or ends in a mark such as "," or "?". A run counts when it has two
words, or one word of three or more characters that doesn't start a sentence.
`productLike` catches words such as "GitHub", "iPhone" and "qwen3" wherever
they sit.

```text
"tell me about Contoso Relay"   ->  "Contoso Relay"
"Kubernetes is hard to learn"  ->  ""  (one word at the start of a sentence)
"I'm planning a trip in May"   ->  ""  ("I" and "May" are in the stop list)
```

**Weak files.** `filesCover` says the files cover a name when the best
excerpt scores above `weakScore`, 1/61, and some excerpt holds the name.
Reciprocal-rank fusion gives the top of one list 1/61, and a chunk
both lists found at least 2/110, so a best score at or below 1/61 means only
one of the two searches found anything. The name check is there because the
keyword search matches any word, "what" and "is" included.

**The calls.** `runWebFirst` turns each `webCall` into an `engine.ToolCall`
and hands the list to `runCalls` with `dispatch.CallerMeru`. That is the same
function the model's calls go through, so each call gets its events,
transcript lines and `tool_calls` row, with `caller` set. A call that failed or
returned nothing stays out of the section. The rest go under `webCiteRule` and
"From the web", each cut to an equal share of `maxWebChars`. Each result carries
its own numbers from the turn's counter, and its sources join the turn's
`sources` event through `addSources`, as a model call's would; `webCiteRule`
asks the model to cite them by number:

```text
Below, under "From the web", is what Meru found on the web for this question before you started. ...

From the web

Web results for "Acme Flow pricing", 2 of 2. Cite each result you use by its number, such as [1].

[1] Acme Flow — https://acme.example/flow
Acme Flow moves notes between apps.
```

The section goes in `sections.web`, which `prompt` adds last, after the file
excerpts, and its size goes to `meru.context.tokens` with section `web`. A turn that goes to the web first widens its route with `withTools`,
so the model has the web tools to search again. The named rule decides after
the file search, so `respond` now searches before it sends the route event.

**Web notes.** Once a round's calls end, `runCalls` hands each successful
web call's text to `webHitsOf`. It reads the text the built-in tools write:
the `[n] title — url` lines of a `web_search` result with the snippet under
each, or the URL, `Title:` line and opening text of a `web_fetch` result.
Each becomes a `webHit`. When the turn ends, `keptNotes` puts pages before
search results, drops repeated URLs, and keeps five at most and 1,500
characters in all, for the assistant line's `web` field. `transcript.History`
then puts them under the answer for later turns. The text is what `dispatch`
returned, so its redaction of secrets has already run.

**Only the model's calls back a claim.** `runCalls` counts `t.succeeded`, the
number `honest.go` reads, only for calls with no caller: a web search `merud`
chose doesn't back "I sent the email".


`webWords` keeps a closing "now" when `endsInShortName` says it finishes a short
name, so "ms now" survives. `assentWord` drops "just" or "yes" from the start.
### Earlier conversations (earlier.go)

On the same turns, right after the file search, one line in `Handle` adds past
sessions to the prompt (v0.4):

```go
files = joinSections(files, a.earlierSection(ctx, searchQuery(question, history), sessionID))
```

`earlierSection` asks the Searcher for up to three past sessions that match
the same query the file search used, leaving out the session asking. It hands
them to `formatEarlier`, which writes one line per session under the header
"From earlier conversations:":

```text
- 2026-09-17 (7 days ago): The user chose two raised beds for the garden. The user said: "how many raised beds should the garden have?"
```

- **The date** is the day the session started, with how many days ago that
  was. A small model can't work out "last week" from a date alone, and the
  prompt holds no "today" to count from.
- **The summary** comes from the session's newest `summary` line (see
  [summarize](summarize.md)). A session with no summary yet shows only its
  matching message.
- **The matching message** is the question or answer that best matched by
  keyword: "The user said" for a question, "You said" for Meru's own answer,
  since the system prompt calls the model "you".
- **The cap.** The section stays within 2,400 characters, about 600 tokens.
  Each summary is cut to 400 characters and each message to 300, so one session
  can't take the whole budget, and a line that would pass the cap is left out
  with every line after it.
- **No numbers.** They get no citation number and no `sources` event, and the
  header tells the model not to cite them.
- **The header.** `earlierHeader` tells the model these are its own past
  chats with the user, only the few that best match the question, and never
  to say it has no access to past chats. While the file tools are on, it adds
  where every chat is and which tools read them. A real turn showed the need:
  with three lines out of more than two hundred sessions, a model told the
  user it had no access to its past conversations, then listed the three. The
  header stays one line under the title, since `formatEarlier`'s callers and
  tests count on it.
- **Failure.** A failed recall logs a warning and the turn goes on without the
  section, as a failed file search does.
- **The metric.** `meru.context.tokens` with `section = "sessions"`.

`joinSections` joins two parts of the system prompt with a blank line and
leaves out an empty one. Adding the section to `files` keeps `prompt` as it
was: the section lands after the file excerpts, at the end of the system
prompt.

Three lines can't answer "what were all my chats about?", so the model reads
the rest with the file tools. `merud` lets `list_folder`, `grep` and
`read_file` read `~/.meru/sessions` (see [builtin](builtin.md)), and three
functions here tell the model and route the question:

- **`chatsFolder`** returns the sessions folder as the model reads it, such as
  `~/.meru/sessions`, or `""` when the file tools are off. It checks for
  `read_file` among the tools config allows on each call, since the desktop
  app can add the first `[index]` folder while `merud` runs.
- **`chatsNote`** is the line `stablePart` adds after `canDoNote`: "Your past
  chats with the user are in ~/.meru/sessions: one JSONL file per chat, named
  by the UTC time it started, …, with one JSON object per line for each
  question, answer and tool call." It goes on to show a `meta` line, where a
  chat's folder and tags live, and how to grep for a tag, and it tells the
  model to run list_folder, grep and read_file itself rather than offer to.
  Without the meta line the model said it had no way to find a chat by tag.
  It depends only on config, so it sits with the parts Ollama reuses, and it
  costs about 130 tokens.
- **`aboutPastChats`** accepts a question that names a chat, conversation or
  session along with a word that points back in time ("previous", "last",
  "ago" and the rest of `pastWords`, which also holds "tag", "tagged" and
  "folder", since only the chat files know those), or says "we" with "talked", "discussed"
  or "chatted". `respond` then moves a `direct` turn to `search`, which offers
  the file tools and adds this section. "What is a chat protocol?" names a
  chat but no time, so it stays `direct`. A wrong guess costs one search and
  the file tools' schemas.

### answer

`answer` streams one round of the main model's reply:

```go
stream, err := a.engine.Stream(ctx, msgs, tools, engine.Options{Model: model, MaxTokens: a.maxTokens})
...
for delta, err := range stream {
    if err != nil {
        return fail(err)
    }
    if delta.Text != "" {
        if ttft == 0 {
            firstToken = time.Now()
            ttft = firstToken.Sub(start)
        }
        text.WriteString(delta.Text)
        if err := emit(rpc.Event{Type: rpc.EventToken, Text: delta.Text}); err != nil { ... }
    }
    calls = append(calls, delta.ToolCalls...)
    if delta.Done {
        usage = delta.Usage
    }
}
```

- `tools` holds the schemas to offer, or `nil` for none. Ollama sends each
  tool call whole, in a chunk of its own, so `answer` collects them with one
  `append` and never joins pieces.
- `ttft` (time to first token) feeds the v0.1 target "first token in under a
  second".
- The last delta carries Ollama's token counts, which go into the transcript
  line and the metrics. Meru never estimates them.
- If `emit` fails, the client has gone, and the turn stops.
- The first piece of text adds a `first_token` event to the span, with
  `meru.ttft_ms`. At the end, `obs.ChatResult` puts the token counts and
  Ollama's timings on the span.

`answer` returns a small `reply` struct: the text, the usage counters, and
`firstToken`, the moment the first text arrived.

The assistant line holds the answer and the turn's facts, so the `turns`
table can rebuild from the transcript:

```go
answer := transcript.Line{
    Type: transcript.TypeAssistant, Text: rep.text,
    TokensIn: rep.usage.PromptTokens, TokensOut: rep.usage.OutputTokens,
    Route: route, Ms: time.Since(start).Milliseconds(), Sources: docs, ...
}
```

`Route` is the route after the override rules, the one the `route` event
showed. `Ms` counts from `start`, when `merud` received the question. `Sources`
is the `docs` list from `searchFiles`, empty on a turn that didn't search. The
user line carries `start` as its time too, so a row rebuilt from the file gets
the same time as the row written live.

Then `recordUsage` writes the `turns` row through the TurnRecorder and records
`meru.turn.tokens` and `meru.turn.docs`. A failed insert logs a warning and the
turn goes on: the transcript already holds the turn, and a rebuilt `meru.db`
brings the row back. When `Handle` starts a new session it also adds one to
`meru.sessions`.

Once the assistant line is in the transcript, `Handle` sends a last event
built by `doneEvent`:

```go
return emit(doneEvent(start, rep))
```

`doneEvent` measures time to first token, time to last token and total time
from `start`, when `merud` received the question, so all three include
routing. That is the wait the person at the terminal sees. `answer` stamps
`lastToken` on each piece of text, and `reply.add` keeps the latest round's, so
time to last token ends at the answer's last token, after every tool round.
`doneEvent` adds the token counts and Ollama's `eval_duration` (the model's own
writing time), which `meru chat` shows under the answer. It divides that time
by the output tokens for the time per output token, in milliseconds with the
fraction kept: 1,482 ms over 8 tokens is 185.25 ms. A turn with no output
tokens leaves it at zero rather than divide by zero. The rpc server holds this `done` back and sends it last, or drops
it if `Handle` fails.

The `route` event also says whether the router fell back: `Fallback` is true
for any outcome but `ok`, and `meru chat` draws such a route in amber.

### The tool rounds (tools.go)

**Refreshing first.** `merud` tries each MCP server once at startup and never
retries or re-lists on a timer (ARCHITECTURE.md, "MCP"). A server the user starts
later, or a stdio child that crashed, comes back on the next turn that offers
tools, and a server the user restarted with new tools offers them on that turn.
`Handle` does that right after it picks the tools:

```go
specs := a.toolSpecs(dec.Route)
if len(specs) > 0 && (dec.Route == "tools" || dec.Route == "search+tools") {
    a.tools.Refresh(ctx)
    specs = a.toolSpecs(dec.Route)
}
```

The second `toolSpecs` call lists the tools again, so a server that answers now,
or one whose tool list changed, joins this turn with its current tools. One that still fails is left out, and the model answers without
it. Only the two routes that offer a server's tools refresh: `search` and
`direct` offer none, so they don't wait on a server that may take 30 seconds
to start.
`Refresh` runs once per turn, before the first round, and never between
rounds.

### Servers that wait for a sign-in (signin.go)

A remote server whose entry has `auth = "oauth"` offers no tools until the
user signs in, and `Refresh` leaves it that way. Without a word from the turn,
the model answers without that server's tools and never says why. So right
after `Refresh`, on the same two routes, `Handle` calls `a.signInNeeded(t)`:

```go
for _, s := range a.tools.Servers() {
    if s.SignIn {
        // Only the name and kind go to the client: the link belongs
        // to a sign-in the user starts, never to a chat.
        waiting = append(waiting, rpc.ServerInfo{Name: s.Name, Kind: s.Kind})
        names = append(names, s.Name)
    }
}
```

When any server waits, it sends one `sign_in_needed` event before the answer,
with those servers in `Servers` and one sentence from `signInText` in `Text`:
"github needs you to sign in before Meru can use its tools.", or "github and
slack need you to sign in before Meru can use their tools." It copies each
server into a fresh `rpc.ServerInfo` with two fields set, so the sign-in link
never reaches the chat, the transcript or a client's log. A client starts the
sign-in with its own op, `mcp_sign_in`, and gets the link from that reply.
`signInNeeded` sends nothing when no server waits, and fails only when the
client has gone. `TestSignInNeeded` covers one server, two, every server
signed in, and a route that offers no tools.

**Which turns offer tools.** `toolSpecs(route)` returns every schema the
ToolRunner offers on `tools` and `search+tools`. Every other route keeps the
tools `everyRoute` names: `datetime` and `about_meru`, which
`builtin.EveryRoute` names, and `web_search` and `web_fetch`, which
`builtin.IsWebTool` names, while `web_search` is on. On `search` it also keeps
the six read-only file tools, `read_file`, `list_folder`, `grep`,
`search_files`, `search_images` and `view_image`, which `builtin.IsFileTool` names, and the local commands
(`cmd.<name>`) for which `Asks` says no:

```go
webOn := offersWebSearch(all)
for _, s := range all {
    switch {
    case everyRoute(s.Name, webOn):
        specs = append(specs, s)
    case route == "search" && (builtin.IsFileTool(s.Name) ||
        (toolKind(s.Name) == dispatch.KindCommand && !a.tools.Asks(s.Name))):
        specs = append(specs, s)
    }
}
```

Ten excerpts can't cover "everything in my work folder", and the file tools
read nothing search couldn't. The commands are there because "what
changed in the meru repo this week?" lands on `search` when `meru` is an
indexed folder, and a declared `git log` answers it. A command with
`confirm = true` changes something, so it waits for a tools route. On
`direct` it keeps the tools every route gets: "what day is Christmas?" and
"which model are you?" both route there, and so did a real question about
what a song meant, where the model had no web tool and told the user it
couldn't search the web. `web_fetch` joins only while `web_search` is on,
since with no search the model would have to guess a URL. When
the ToolRunner is `nil`, `toolSpecs` returns `nil`. A model can't call a tool
it hasn't seen, and the prompt stays shorter.

Two functions pick the notes `prompt` adds to the system prompt.
`noteFor(specs)` gives `toolsNote` to a turn that offers any tool but the file
tools, local commands and `datetime` included: the model may call the tools,
and some calls ask you first. A turn that offers only file tools, or none,
gets no tools note. A local command needs no note of its own: its description
says what program it runs. A separate note for the `cmd.` tools never reached a
prompt with the default config, because every route offers `datetime`, and
turning it on changed no answer on the benchmark's command questions, so it
went (issue #135).

When the turn offers `web_search`, on any route, `noteFor` adds `webNote`
after `toolsNote`:

```text
When you aren't sure of a fact, such as a song, a film, a book, a person, a product, a place or anything that may have changed, call web_search before you answer, and cite the pages you use. Never tell the user you can't search the web.
```

A model trained months ago doesn't know which facts it lacks, so the note
names the kinds it most often gets wrong. When the turn offers `web_fetch`
too, `webFetchNote` follows and calls that tool the model's browser. When the turn offers a file tool
too, `noteFor` adds `webFallbackNote` after that:

```text
When the user's files don't answer the question, because a search, grep or read found nothing on it, call web_search before you answer from memory. Never make up a command's flags or options, or a version number: look them up, or say you don't know.
```

A real turn asked "help me understand btop with some simple commands". The
model grepped the user's folders, found only pages that mention btop in
passing, never called `web_search`, and answered with flags btop doesn't have.
The note depends only on which tools the turn offers, so it stays the same
from one such turn to the next and keeps its place among the parts Ollama
reuses. `web_fetch` alone doesn't bring it: with no search the model would
have to guess a URL, and `web_fetch` asks you before it fetches a URL no
search result gave. On the `lite` model the note alone moved little: over 12
turns with `file-research` loaded, the model called the web once with the note
and once without. The sharper skill descriptions did more, because they keep
`file-research` off such questions (see "Scoring the pick").

`a.fileToolsNoteFor(specs, fileTurn)` gives the note on the file tools, and
only to a file turn that offers them. In `auto` mode that is `fileToolsNote`:
when the excerpts aren't enough, the model may read whole files, list
folders, grep and search again. With agentic retrieval it is `exploreNote`:
look first with `search_files` or `grep`, then `read_file` what matters, stop
after two or three rounds, and cite `search_files`' excerpts by number. It
carries the citing rule that `citeRule` carries when excerpts sit in the
prompt. When the turn offers `analyze_table`, `tableNote` follows either one:
for a total, a count or an average over a CSV or Excel file, call the tool and
never add up rows yourself. Search puts a sheet's rows in the prompt as
excerpts, and a model that sees a dozen amounts there will add them itself and
get the total wrong. A web or mail question gets neither, even though its turn offers the
file tools: its prompt stays shorter, and the model isn't told to go looking
in your folders for an answer that lives elsewhere. `prompt` puts this note
after the list of skills, so a file turn and any other turn share the whole
opening of the prompt up to it.

A Go `switch` runs only the first case that matches and never falls through
to the next. `noteFor` walks the tools once and sets a flag for each kind it
sees, then a second `switch` with no value after the keyword picks the note:
each `case` holds a true-or-false test, and the first true one wins, so the
web line comes before the plain `toolsNote`.

**The sources note.** `noteFor` now calls `toolsNoteFor`, which holds the
logic above, and then `sourcesNote(specs)`, and joins the two with a space
when both have text. `sourcesNote` walks the tools once more and collects the
places that hold the user's own records: the file tools (`builtin.IsFileTool`),
the Apple Notes tools (`builtin.IsNotesTool`), and each MCP server, whose name
is the part of a tool's name before the first dot, cut off with
`strings.Cut`. `slices.Contains` keeps each server once, and `slices.Sort`
puts them in order, so the line reads the same whatever order the tools came
in. Web tools, `cmd.` commands and A2A agents don't count: they hold no record
of the user's life. With two places or more it returns, for example:

```text
The user's own records sit in several places here: the user's files and the google tools. For a question about the user's own life, such as a trip, a purchase, a meeting or a message, check each place that could hold the answer before you answer or say it isn't there. When the question says last, latest or recent, search by date, newest first, and answer from the newest match.
```

`joinAnd` writes the list with commas and a last "and". A real turn drove the
note: asked what a recent hotel stay cost, the model searched the user's old
expense folders, answered from a stay ten months back, and never looked at
mail, where last week's receipt sat. Like the web notes, it depends only on the
tools offered, so it keeps its place among the parts Ollama reuses. It rides
on the tools note, so a turn with no tools note gets none. `TestSourcesNote`
in `amounts_test.go` checks files with mail, three places in sorted order,
files alone, and web tools with a command, which get no note.

`Handle` also records the schemas' size, characters divided by four, as
`meru.context.tokens` with `section = "tools"`.

**The loop.** `converse` runs the rounds:

```go
for {
    t.rounds++
    offer := specs
    if t.rounds >= a.maxRounds {
        offer = nil // the last round: answer with what you have
    }
    rep, err := a.answer(ctx, msgs, offer, t.emit)
    ...
    if len(rep.calls) == 0 || len(offer) == 0 {
        total.text = rep.text
        return total, nil
    }
    msgs = append(msgs, engine.Message{Role: engine.RoleAssistant, Content: rep.text, ToolCalls: rep.calls})
    results, err := a.runTools(ctx, t, rep.calls)
    ...
    msgs = append(msgs, results...)
}
```

- **The cap.** `[agent] max_rounds` (default 8) caps model calls per turn.
  The last round offers no tools, and `converse` adds `lastRoundNote` as a
  user message to that one call: "This is your last step: no more tool calls
  are possible. Answer the question now from what the tools already
  returned…". `slices.Concat` builds a new slice, so `msgs` keeps no note for
  the transcript or a later round. A real turn showed why: it held a hotel
  receipt by round five, then spent round eight on "Let me check your email
  more broadly" and ended capped.
- **Copied notes.** A round that ends without calls runs `withoutMeruNotes`
  (plans.go) over its text first. It cuts the openings in `meruNoteStarts`:
  a cap note to its closing `]`, and a tool or web note to the end. What's
  left then meets the empty and plan checks, so a reply that was a plan plus
  a copied cap note gets the plan nudge. A model that
  calls a tool it wasn't offered gets no call run; that round is its answer.
- **Repeats.** `runRound` sits between `converse` and `runTools`. It gives
  each call a key, `callKey`: the tool's name and its arguments decoded and
  encoded again, which sorts the JSON keys, so `{"a":1, "b":2}` and
  `{"b":2,"a":1}` match. A call whose key the turn has seen doesn't run: its
  message holds the earlier result from `t.seen` and a note saying so. After
  `maxRepeats` (2) repeats, `converse` stops offering tools, so the next round
  must answer. The btop turn now runs `datetime` once, hands back the same time
  twice with the notes, and answers in the fourth round instead of the ninth.
- **Why a repeat skips dispatch.** AGENTS.md says every tool call goes through
  `dispatch`. A repeat runs nothing, so it isn't a call: it gets no
  `tool_call` event, no transcript line and no `tool_calls` row. Sending it
  through `dispatch` would log a second call that did no new work, and ask
  you again for a call that asks first. The transcript has no line type for a
  note, so a repeat shows up only in a debug log line (`tool call repeated`)
  and in the turn span's `meru.turn.repeated_calls` count.
- **An empty reply gets one retry.** A thinking model such as
  `qwen3.6:35b` can spend a whole round on hidden thinking and stop with no
  text and no tool call. In one real turn it got eight good `web_search`
  results, wrote 205 tokens of thinking and nothing else, and you read the
  sorry with seven rounds left. Now, when the round that ends the turn has no
  text, `retriesEmpty` checks three things: the turn hasn't retried yet, it
  has a round left, and the round didn't stop at the token cap (a model that
  thought until the cap would likely do it again). When all three hold,
  `retryEmpty` calls `answer` once more with no tools and one extra message,
  `emptyNudge`, as the user role: some chat templates take a system message
  only in first place. `slices.Concat` builds that list as a new slice, so
  `msgs` stays as it was. The empty round's thinking never goes back to the
  model. The nudge lives only in that call: `Handle` writes the question and
  the final answer to the transcript, never `msgs`, so the session's history
  shows only what you typed. The retry counts as a round, logs a debug line
  and sets `meru.turn.empty_retry` on the turn span. If it comes back empty
  too, `endOf` says `gave_up` and you read the sorry.
- **Output Ollama can't read gets one retry.** A model can write a tool call
  that Ollama's parser for that model rejects. Ollama has already answered
  200 OK by then, so it sends an `{"error": ...}` line in the stream, and the
  engine wraps it in `engine.ErrModelOutput`. In one real turn `qwen3.6:35b`
  on Ollama 0.34 wrote a malformed call, and you read `XML syntax error on
  line 8: element <function> closed by </parameter>` as the answer. Now,
  when `answer` fails with that error, `converse` logs Ollama's words at warn
  with the model's name and asks `retriesOutput`: has the turn not retried
  yet, has it a round left, and has it time left? When all three hold, the
  loop goes round again with the same tools and a flag, `nudge`, that adds
  `outputNudge` as a user message to that one call. `msgs` never holds the
  nudge, so later rounds and the transcript don't see it, and the failed
  round's text and broken call stay out too. Text the failed round streamed
  has already reached you; `converse` sends a blank line so the retry's text
  starts a new paragraph. The transcript's answer holds only the final
  round's text, as it does for any round before a tool call. This retry
  counts apart from the empty-reply one: each fixes a different slip, and
  `max_rounds` and `turn_timeout` bound both. When the retry fails too, or
  no round was left, `converse` returns the error, `Handle` sees
  `errors.Is(err, engine.ErrModelOutput)`, and `endOf` says `bad_output`.
  The turn span's `meru.turn.output_retry` says whether the retry ran. An
  error before the stream starts, such as HTTP 500 or Ollama down, isn't
  `ErrModelOutput`, gets no retry, and fails the turn as before.
- **What the model reads next round.** Its own message with the calls, then
  one `RoleTool` message per call, in call order, with `ToolName` set to the
  tool's full name and `Content` set to `Result.Text`. A denied or declined
  call reaches the model the same way, so it can answer without the tool or
  ask you what to do.
- **The stats.** `reply.add` sums each round's token counts and durations,
  and keeps the turn's first text token for time to first token. The
  transcript's assistant line holds the final round's text and the summed
  counts. `reply.add` has a pointer receiver (`r *reply`), so it changes the
  caller's `reply` in place.
- **`turn`** is a small struct that carries what the rounds need: the
  session, source, trace ID, `emit`, `approve`, three counters, `rounds`,
  `calls` and `repeats`, the `emptyRetry` flag, the `seen` map of results by
  call key, and the turn's sources with `cites`, the count of citation
  numbers handed out. `Handle` reads `t.rounds` in its deferred function, so a
  failed turn still reports how many rounds it ran.

**Running the calls.** `runTools` does one round's calls:

1. It gives each call an ID, `call-1`, `call-2` and so on across the turn,
   or the engine's own ID when Ollama sent one, and emits a `tool_call`
   event with the name, the kind and the arguments. `toolKind` reads the
   kind from the name: `a2a.` in front means an A2A agent, `cmd.` a local
   command, any other dot an MCP server, and no dot a built-in tool.
2. It starts every call at once in an `errgroup`, each with a
   `dispatch.Call` holding the ID, name, arguments (`{}` when the model sent
   none), session ID, source, trace ID, `approve`, `Append` and `Question`.
   `Append` writes to this session's transcript through `appendLine`, so
   dispatch's tool lines get the same span and debug line as the agent's own.
   `Question` is `t.question`, which `Handle` fills once per turn with
   `userWords`: the question, then the user's earlier questions from the
   history, one per line. It holds only what the user typed, never the
   excerpts, memories or tool results, because `web_fetch`'s guard trusts the
   URLs in it (see [builtin](builtin.md)).
3. Each goroutine writes its result into its own slot of a slice, so the
   results come out in call order with no lock, and emits its `tool_result`
   event (outcome, milliseconds and any `Sources`) as soon as it ends. A
   quick call reports before a slow one.
4. Once every call has ended, `addSources` adds the excerpts the calls
   returned to `t.sources`, sorts them by number, and emits a `sources` event
   with all of them. The clients keep the last `sources` event, so their
   `Sources:` list and `rpc.Cited` cover what the model found through
   `search_files`, and `meru check`'s `sources_any` sees those paths.

```go
g, gctx := errgroup.WithContext(ctx)
gctx = dispatch.WithCiteNumbers(gctx, t.nextCites)
for i, c := range calls {
    g.Go(func() error {
        res, outcome := a.tools.Dispatch(gctx, dispatch.Call{...})
        out[i] = engine.Message{Role: engine.RoleTool, ToolName: c.Name, Content: res.Text}
        return t.emit(rpc.Event{Type: rpc.EventToolResult, ...})
    })
}
if err := g.Wait(); err != nil {
    return nil, err
}
```

`g.Wait` waits for every goroutine, so none outlives the turn. When one
returns an error (only `emit` can fail, when the client has gone), `gctx`
ends and the other calls stop.

**Citation numbers.** `search_files` numbers its excerpts, and those numbers
must follow the prompt's and not clash with another call's in the same round.
The agent puts `t.nextCites` on `gctx` with `dispatch.WithCiteNumbers`, and the
tool calls `dispatch.CiteNumbers(ctx, n)`, which runs it:

```go
func (t *turn) nextCites(n int) int {
    t.mu.Lock()
    defer t.mu.Unlock()
    first := t.cites + 1
    t.cites += n
    return first
}
```

Two searches in one round run in two goroutines, so the counter takes a lock.
Each gets a block of numbers that doesn't overlap the other's, in the order
they asked. The model reads those numbers in the tool results and cites them;
`addSources` then sorts the list by number for the client.

**Progress lines.** Each goroutine wraps `gctx` with `dispatch.WithProgress`
before it calls `Dispatch`, so a slow tool can send a line while it runs:

```go
cctx := dispatch.WithProgress(gctx, func(text string) {
    _ = t.emit(rpc.Event{Type: rpc.EventProgress, Text: text,
        Tool: &rpc.ToolEvent{ID: ids[i], Name: c.Name, Kind: toolKind(c.Name)}})
})
```

The function already holds the call's ID, so the client puts the line beside
the right tool. `web_fetch` sends one while it installs its page reader (see
[builtin](builtin.md)). The function drops `emit`'s error: a progress line
that can't reach a gone client changes nothing, and the call's
`tool_result` emit fails in its turn and ends the round.

**Events from several goroutines.** While calls run, `emit` runs from
several goroutines at once, for `tool_result` and `progress` events, and
dispatch may call `approve` from them too.
The rpc server's `emit` takes a lock around each write, so that is safe; the
tests' collector takes a lock too.

### The context window (window.go)

Every round sends the whole turn so far: the system prompt, the history, the
question, and each earlier call and result. A turn that reads twenty web pages
sends the first page twenty times, and the prompt grows past `[ollama]
context_length`. Ollama then has no room left to write in, and stops the answer
with `done_reason = "length"` after a few hundred tokens. That is what Meru's
"it reached the length limit" note meant in a real turn that wrote 650 tokens.

`converse` calls `fitWindow` after it appends a round's results:

```go
newest := len(msgs) // where this round's assistant message goes
msgs = append(msgs, engine.Message{Role: engine.RoleAssistant, ...})
// ... run the calls, append their results ...
if a.fitWindow(ctx, t, msgs, base, newest, rep.usage.PromptTokens, specs) {
    t.windowFull = true // later rounds offer no tools
}
```

`fitWindow` starts from Ollama's own count of the prompt the round that just
ran sent, `rep.usage.PromptTokens`, and adds the new messages' characters
divided by `charsPerToken` (3). Only those messages need a guess. When the
engine reports no count, as the tests' fake doesn't, it falls back to every
character in the prompt and the tool schemas, divided by 3.

An earlier version took the larger of the two, and that broke a real turn. Tool
schemas and skills are JSON and Markdown, which pack more characters into a
token than prose, so the character count came out far above Ollama's 18,000
tokens and past 80% of the window. With only one round, nothing could be
shortened, so the turn lost its tools after one `web_search`. The model's next
`web_fetch` call had no tool to go to, and its "I need to fetch the pages" became
the answer. `TestFitWindowTrustsOllamasCount` holds that case.

Past `windowShare` (80%) of the window, it walks `msgs[base:newest]`, this
turn's earlier rounds, oldest first. Each tool result longer than `keepChars`
(400) becomes its first 400 characters plus `shortenedNote`, which tells the
model to call the tool again if it needs the whole thing. It stops once the
estimate fits. Three things stay whole:

- the newest round's results, which the model hasn't read yet;
- everything before `base`, which `budget.go` sizes;
- the transcript, since `dispatch` wrote each result there as it ran.

A shortened call also leaves `t.seen`, the map the repeat check reads, so a call
to fetch the page again runs instead of handing back the stub as a "repeat".
`for key, result := range t.seen` walks a map's keys and values, and `delete`
inside that loop is safe in Go.

`m := &msgs[i]` takes a pointer to the slice's element, so `m.Content = short`
changes the message in the slice. `m := msgs[i]` would copy it, and the change
would be lost. The slice belongs to `converse`, and the earlier rounds' calls
already went out, so changing it in place is safe.

When `fitWindow` returns true, `converse` sets `t.windowFull`, and later rounds
offer no tools. The model doesn't know that, and may call a tool anyway, with a
plan in its text such as "I'll read the top four articles". `retriesDropped`
catches a round that offered no tools and still called some, and `retryEmpty`
asks once more with `droppedNudge` in place of `emptyNudge`: tools are off, so
answer now. The two retries share `t.emptyRetry`, so a turn makes at most one.
`retryEmpty` takes the nudge as a parameter, so one function serves both.
`Handle` then ends the turn `endWindowFull`, and `endTurn` adds `windowNote`
with the window's size, so the user reads why the answer used so little and
that Continue picks it up.

`answerWindow` gives the window: the engine's window for the answer model, from
the function `UseWindow` set, which `merud` sizes per model (see
[engine](engine.md), "Windows per model"), or `a.window`, `[ollama]
context_length`, when none is set. `a.window` is 0 when config sets
`context_length = 0`. Meru then doesn't know
the window Ollama uses, and `fitWindow` does nothing. The turn span records
`meru.turn.shortened_results` and `meru.turn.window_full`.

### Continue (continue.go)

A turn that ends `cut_off`, `window_full` or `timeout` did work worth keeping: the pages it
read and the calls it made. Continue picks the answer up without doing that
work again. The client sends an `ask` with `Continue: true` and the chat's
session.

`Handle` reads the session's last turn with `sess.LastTurn()` before it writes
the new user line, which would start a new last turn. `continuation` turns
those lines into two strings:

- `question`, the last turn's question. The new turn routes, searches and
  recalls memories on it, and `userWords` gives its URLs to the URL guard.
- `message`, what the model reads in its place: the question quoted, each tool
  call as `name {args}` with the first `resultChars` (600) characters of its
  result, or ` → error` for a failed one, and a request to pick up where the
  answer stopped without repeating it.

`continuation` pairs each `tool_result` line with its `tool_call` by
`CallID`, through a map from ID to the call's place in the list. Past
`handoffChars` (16,000) it keeps the newest calls, each result cut to its
first `resultChars` (2,000) characters, and says how many earlier ones
it left out, since a long summary would fill the window that may have cut the
answer off. The partial answer stays out of the message: `History` already
gives it to the model as the last assistant message.

`continuation` fails with `errNothingToContinue` when the last answer ended
whole, or when the session has no answer yet. It returns three values,
`(question, message string, err error)`, and the named results say what each
is. `t.handoff` holds the message. `respond` skips the web-first step when it is
set, and `finishPrompt` swaps it in for the question just before it builds the
prompt. The user line holds what the client sent, "Continue" when it sent no
text, so the transcript and a later turn's history show what the user did.

The `done` event carries `Outcome`, so a client knows when to offer Continue.

### Cancellation

The turn's own deadline ends `tctx` and gets an answer (see Handle). When the
client hangs up, the rpc server cancels `ctx`. The engine's stream
ends, `answer` returns `ctx.Err()`, and `Handle` returns without writing an
assistant line or a `turns` row. The user line stays in the file, and `History` leaves an
unanswered question out of later prompts.

A hang-up during a tool call works the same way. `gctx` ends, dispatch
records each open call as `cancelled`, and `runTools` returns `ctx.Err()`
once every call has returned. The model isn't called again.

### Incognito chats (incognito.go)

The Agent keeps one piece of state between turns: `incognitoChats`, a map from
session ID to an open incognito chat, guarded by a `sync.Mutex`. Its zero value
works, because `start` makes the map on first use. `openSession` starts a chat
when the request has `Incognito` and no session, finds one by an incognito ID, and
fails with `errIncognitoGone` for an ID it no longer holds.

The map forgets on its own. `prune` runs at every `start` and `get` and drops
chats quiet for `incognitoIdle` (an hour); `dropOldest` keeps at most
`maxIncognito`. No goroutine watches the clock. `ForgetIncognito` drops a chat
when a client sends `session_delete` for it.

In an incognito turn, `finishPrompt` offers no `remember` (`withoutRemember`
works on a copy, with `slices.Clone`, because the tool list is shared),
`runCalls` sets `dispatch.Call.Incognito`, and `recordUsage` records the metrics
but writes no `turns` row. The `session` event carries `Incognito`, and the turn
span gets `meru.session.incognito`.

### The transcript

The agent writes two lines per turn: the question and the final answer, with a
`model_switch` line before the answer when the session's answer model changed. The
question line carries `images`, their paths, only when the question had some.
The answer line carries `outcome` only on a turn that ended without a full answer,
and `notice` only on one whose answer claimed an action no tool took.
Dispatch writes the tool lines (`tool_call`, `approval`, `tool_result`)
between them. `transcript.History` reads only user and assistant lines, so
earlier tool results stay out of later prompts: the answer already holds
what mattered from them.

### What it logs

At info level, one `turn` line per turn in `merud.log`: session ID, route,
source, scope, `web_first` (`asked`, `named` or `none`), outcome, total
milliseconds, `ttft_ms`, token counts, the trace ID,
`unbacked_claim=true` when the answer claimed an action no tool took, `images`
when the question carried any, and the error when there is one. At debug level each stage adds a line: `turn
started`, `session created` or `session opened`, `history loaded`,
`transcript appended` (once per line, dispatch's tool lines included),
`route` (from the router), `skills picked` (with the names and the time),
`search done` (on search routes, with the result count, the section's size
and the time), `prompt built`, and per round `answer finished` (with its
`tool_calls` count) and `round finished` (round number, tool calls and
milliseconds).

Every line goes through `a.log.DebugContext(ctx, ...)` or `InfoContext`, so the
log handler from `obs` adds the turn's `trace_id`. The lines carry lengths
(`question_chars`, `answer_chars`) and never the text. With
`capture_content = true`, `turn started` and `answer finished` add the first
200 characters, and the `meru.turn` span gets the whole question and answer.

### A scheduled job's run

`merud`'s scheduler asks with `Source: job`, `Job` set to the job's name and,
when the job names one, `Skill`. `Handle` then writes a meta line that files the
new session in the Jobs folder before anything else, puts the job on the user
line and on the turns row, and keeps `t.job` and `t.skill`. `routeAndPick` takes
the skill: with one named, it skips the pick call and loads that skill, and the
skill's tools join the route as a picked skill's do. The socket server refuses
`Job` and `Skill` from a client, so only the scheduler sets them.

Just before `finishPrompt`, a job's turn drops the tools `builtin.AlwaysAsks`
names, `configure` and `schedule_job`, from `specs`. Both change Meru itself,
and a page or a mail a job reads could tell the model to call them. dispatch
would decline them in a job anyway, since nobody can answer the card; leaving
them out means the model never tries.

## Go ideas used here

- **Interfaces** — `Router`, `Searcher`, `ToolRunner`, `TurnRecorder`, and
  `engine.Engine`.
- **`errgroup`** — runs a round's tool calls at the same time and waits for
  them all, and runs the route and the skill pick side by side. More in
  [go-basics/goroutines.md](go-basics/goroutines.md).
- **Embedding a struct** — the test's `pickEngine` holds a `*fakeEngine`
  without a field name, so it gets `fakeEngine`'s methods and replaces only
  `Generate`.
- **Pointer receivers** — `reply.add` changes the reply it is called on.
- **A mutex** — `mainMu` guards the answer model, which `SetMain` changes
  while turns read it. `defer a.mainMu.Unlock()` releases it when `Main`
  returns. More in [go-basics/goroutines.md](go-basics/goroutines.md).
- **Named results with `defer`** — record the outcome once, whatever path
  returns. More in [go-basics/defer.md](go-basics/defer.md).
- **`context`** — one context runs through the whole turn and stops it. More in
  [go-basics/context.md](go-basics/context.md).
- **Wrapped errors** — `fmt.Errorf("main model %s: %w", model, err)`. More in
  [go-basics/errors.md](go-basics/errors.md).
- **`strings.Builder`** — collects the answer without copying it on every piece.
- **Range over a function** — `for delta, err := range stream`.
- **A function as an argument** — `words` hands `strings.FieldsFunc` a small
  function that says where to split: at any rune that isn't a letter, a digit
  or a hyphen, so "personal-knowledge-base" stays one word.
- **`switch` with a list of cases** — `isFiller` lists its words in one `case`,
  and the switch returns true when `w` matches any of them.
- **A function that returns a function** — `StartWarm` returns the
  function that loads the answer model. The inner function keeps `done`, the
  channel `StartWarm` made, and closes it when the load ends, so the channel's
  one sender closes it.
- **`select`** — `WaitWarm` waits for whichever comes first, the load's
  channel closing or the turn's context ending. A first `select` with a
  `default` case checks without waiting, so a finished load costs nothing.
- **Deleting from a slice** — `webWords` calls `slices.Delete(tokens, start,
  start+n)`, which removes the items from `start` up to `start+n` and returns
  the shorter slice.
- **A stable sort** — `keptNotes` uses `slices.SortStableFunc`, which keeps
  items that compare equal in the order they came, so search results stay in
  their ranking behind the pages.
- **Regular expressions** — `regexp.MustCompile` turns a pattern into a
  `*regexp.Regexp` once, when the program starts, and panics on a bad pattern,
  which a test catches at once. `(?i)` in a pattern ignores case and `\b`
  marks a word boundary. `honest.go` and `amounts.go` keep their patterns in
  package-level variables, which nothing changes after start-up.
- **A map as a set**: `unreadAmounts` keeps the values it has seen in a
  `map[int64]bool`, since Go has no set type; a missing key reads `false`.
- **Rounding to hundredths**: `cents` multiplies by 100 and calls
  `math.Round`, so a float such as 57199.99999 becomes the whole number 57200.
- **A variadic parameter**: `noteRead(texts ...string)` takes any number of
  strings and sees them as one slice.

## Try it

```sh
go test -race ./internal/agent/...
```

`search_test.go` checks the search step: the search routes and `tools` add
the excerpts and send `sources` before the tokens, `direct` doesn't search
unless the question names an indexed folder, an empty or failed search still
answers, and `TestSearchQuery` checks which earlier question joins the query.
`TestFilesNote` checks the folders reach the system prompt, and
`TestFolderNames` checks the names the folder rule matches.

`honest_test.go` checks the claim check: `TestClaimsAction` is a table of
sentences that are claims ("Done. It's now at ~/Projects/garden", "I've moved
the folder", "The file has been saved to ~/Projects") and ones that aren't
("I can move it if you like", "Want me to save it?", "I couldn't move it
because…", "Done is better than perfect"). `TestCanDoNote` checks the line on
what Meru can do, with `selfNote` when `about_meru` is allowed, `TestSelfLine`
the line that names Meru and its model, and
`TestPromptSaysWhatMeruCanDo` that a search turn's prompt
holds it with the folder and the command names. `TestUnbackedClaim` runs whole
turns: a claim with no tool call sends the `notice` between the last token and
`done` and writes it to the assistant line; a claim after a `write_file` that
ended `ok` sends none; a claim after a declined call sends it.
`TestNoticeInHistory` checks that the next turn's model reads the notice after
the old answer. `TestMissingFiles` and `TestMissingFileNotice` check the
links to files that aren't there.

`tools_test.go` checks the tool rounds with `fakeTools` and a `fakeEngine`
that scripts one reply per round: which routes offer tools, the event order
(`session`, `route`, `sources`, `tool_call`, `tool_result`, tokens, `done`),
two calls that must run at the same time (one waits on a channel the other
closes), each with one result and both handed to the model in call order (the
order the results reach the client isn't fixed, since the waiting call can
finish before the loop reports the other), the round cap, denied and declined calls
reaching the model, `approve` and a job's source reaching dispatch, a hang-up
during a call, one `gen_ai.chat` span per round, and a transcript and
history that hold only the question and the answer. `TestToolsOfferedByRoute`
checks which tools and which note each route gets.
`TestTurnConnectsMissingServersOnce` gives `fakeTools` a tool that appears only
after `Refresh`: a `tools` or `search+tools` turn calls it once and offers
the new tool in the same turn, and a `direct` turn never calls it.

`files_test.go` runs a `search` turn over the real built-in tools behind a real
`dispatch.Dispatcher`: the fake engine calls `read_file`, and the next round
must read the file's whole text.

`about_test.go` replays the turn behind `about_meru`. The fake Ollama answers
"which model are you using" on a `direct` route by calling `about_meru`, which
runs as a real built-in behind a real `dispatch.Dispatcher`. The test checks
that the first round offered `datetime` and `about_meru`, that the system
prompt holds `selfNote`, and that the second round reads the tool's answer
with the main model's name in it.

`agentic_test.go` runs turns over the real built-in tools, with a fake
searcher behind `search_files`. `TestAgenticTurnSkipsSearchFirst` sets
`[index] retrieval = "agentic"` and, on `search`, `search+tools` and `tools`,
checks that the turn searched neither files nor past sessions, that the prompt
holds `exploreNote` and the recalled memory but no excerpts, that the four file
tools are on offer, and that the one `sources` event comes from the tool,
numbered from 1. `TestToolSourcesNumberAfterThePrompts` runs an `auto` turn
with two up-front excerpts whose model calls `search_files` twice in one round:
the tools' excerpts must be `[3]` to `[6]` with no overlap, the last `sources`
event must hold all six in order, and `rpc.Cited` must find `[3]` in the
answer. `TestNoteFor` pins which note each mix of tools gets in each mode.

`TestEndToEnd` starts the real socket server with this agent over a fake
engine, asks a question with the real client and checks the streamed answer and
the transcript file. `TestEndToEndToolRound` does the same with the real
`OllamaEngine` against the fake Ollama, which answers the first chat request
with a tool call and the second with text. It checks the events and what the
second request sent Ollama: the call, its result and the tool schema.
`TestTurnReadsASavedAttachment` runs the same kind of turn through a real
`dispatch.Dispatcher` and the built-in tools. A fake `google` tool saves a PDF
in the attachments folder and names it; the test checks that the model called
that one tool, never `read_file`, and that the second request's tool message
held the PDF's pages (see [builtin](builtin.md), attachments.go).

`emptyreply_test.go` runs `TestEmptyReplyRetry` against the fake Ollama, whose
thinking-only reply has no text. A thinking-only round after a search, and one
on a `direct` turn, each get one retry that answers: the turn ends `ok`, and
the retry's request offers no tools and ends with `emptyNudge` as a user
message. A turn whose retry is empty too ends `gave_up` with the sorry, after
one retry, not two. A thinking-only reply on the last round gets no retry.
Each case checks the transcript holds one user line and never the nudge, and
that the turn span's `meru.turn.empty_retry` says whether the retry ran.
`TestTurnLimits` in `limits_test.go` still holds a thinking-only reply that
hits the token cap: it ends `cut_off` with no retry.

`badoutput_test.go` runs `TestBadOutputRetry` against the fake Ollama, whose
`StreamError` reply sends a few words and then Ollama's real error line. A
failed round whose retry calls `web_search` and answers ends `ok`, and you
read the failed round's words, a blank line, then the answer. The retry's
request offers the failed round's tools and ends with `outputNudge` as a
user message, and no later request carries it. A turn whose retry fails too
ends `bad_output` with `badOutputAnswer`; one that fails on its last round
gets no retry and ends with `badOutputOnce`. Each case checks the chat never
shows Ollama's error, the log holds it at warn with the model, the
transcript never holds the nudge, and the turn span's
`meru.turn.output_retry`. `TestHTTPErrorNoRetry` checks that an HTTP 500
still fails the turn with Ollama's message, after one model call.

`images_test.go` runs image turns against the fake Ollama, with a PNG copied
through the built-in tools' `Upload`. With vision, the one chat request carries
the PNG as base64 on the question's message and no other, the route is
`direct`, the router never runs, and the user line names the image and holds
no bytes; the next turn's request sends no image and its history holds the
`[image: ...]` note. Without vision, no chat request goes out, the answer is
`noVisionAnswer` and the outcome `no_vision`. `TestImageRequestRefused` checks
a path outside uploads, six images, and an agent that never got `UseImages`.

`profile_test.go` checks `formatProfile` (order, one line per fact, the cap
keeping the newest, empty), where the section sits in the system prompt, that
an empty or unreadable profile leaves the header out without failing the
turn, and which questions the remember rule gives tools.

`recall_test.go` checks `formatMemories` (order, the kind, one line per fact,
the cap), where the section sits on each route and that a failed recall leaves
it out. `TestRecallAcrossSessions` is the v0.4 "Done when" for recall. It builds
the real remember tool, dispatcher, memory folder, store and syncer, with a fake
embedding model that puts "manager" and "boss" on one axis. In one session the
model saves "Sam Lee is the user's manager". The test moves the memory's created
date back a week and holds six unrelated memories, so recency alone would leave
Sam out of the five. In a new session, "Draft a note to my boss about launch
slipping", which shares no word with the memory, brings Sam back into the prompt
by meaning.

`earlier_test.go` checks `formatEarlier` (dates, "The user said" and "You
said", the cap), which routes add the section, that the asking session is left
out, and that a failed recall still answers. `chats_test.go` pins
`aboutPastChats` and `earlierHeader` in tables, and `TestPastChatsTurn` runs
the question from the real turn over the real file tools: a router that says
`direct`, a made-up chat about a raised garden bed, and a fake model that
greps the sessions folder. The route must become `search`, the prompt must
hold `chatsNote`, and grep's result must hold the past chat's question.
`TestNoChatsNoteWithoutFileTools` checks that with the file tools off the note
stays out and the route stays `direct`. `TestRecallsLastWeekWithoutAReminder`
is the v0.4 "Done when" line: it writes a garden-beds session dated seven
days ago and one about the library, lets the real summarizer summarize both over a
fake model, and asks "what did we decide about the garden beds?" in a new
session. The prompt's first recalled line must read "7 days ago" and hold the
garden summary. It uses a real store and `retrieve.SearchSessions`, with a
bag-of-words fake embedding.

`skills_test.go` checks the skills step with `pickEngine`, a fake whose
`Generate` plays the fast model. `TestPickWritingForEmail` asks "write a short
email to my landlord" over the real built-in skills and checks the pick call's
options, that the `route` event names `writing`, and that the list, the header
and the writing body land in the system prompt in that order. Other tests
cover a pick of "none", no skills or an empty folder (no pick call at all), a
failed pick that still answers, a failed route, `parsePick` and the cap in
`formatBodies`.

`skills_integration_test.go` runs the pick against the real local Ollama:

```sh
go test -tags integration -v -run Integration ./internal/agent/
make pick-eval   # TestPickEval: 25 labelled questions, three asks each
```

`pickeval_test.go` holds `loadPicks`, `pickRight` and two plain tests, so a
broken fixture or scoring rule fails `make test` without Ollama.

`usage_test.go` checks what a turn keeps for `meru usage`: the assistant
line's route (after the override rules), duration and full source paths, each
file once; the row the TurnRecorder gets, with its time equal to the user
line's; a failed insert that leaves the answer alone; and no row for a turn
that failed.

`observe_test.go` runs turns through the socket server, the agent and the real
router over a fake engine. It records spans with `tracetest.SpanRecorder` and
checks the tree (`rpc.request` → `meru.turn` → one span per stage), the key
attributes and the `first_token` event. It logs into a buffer and checks each
debug line, the trace ID on every line, and that neither the spans nor the log
hold the question or answer until `capture_content` is on.

## Why it's built this way

- **No agent framework.** The loop is short, and the rules Meru enforces
  (audit, budgets, approvals) must live in code we can read.
- **The agent returns errors; the server sends them.** The agent never writes
  to the socket itself, so the same code can later serve scheduled jobs.
- **Route recorded from day one.** Route metrics collected since v0.1 give
  search (v0.2) and tools (v0.3) real numbers to test against.
- **A failed search doesn't fail the turn.** The excerpts help the answer, but
  the model can still answer without them, and the note in the prompt stops it
  from pretending it looked. A failed recall works the same way.
- **Recall on every route.** It costs one embedding of the question and three
  small queries, about 10 ms against the local Ollama, well under a model call.
- **Sources before the answer.** The client learns what the model read while
  the answer streams, and picks which to show once it has the whole text. A
  tool's excerpts come in a later `sources` event that repeats the whole list,
  so a client needs no new logic: it keeps the last list it saw.
- **Both retrieval modes, one default.** `auto` searches before the answer and
  offers `search_files` too; `agentic` leaves the search to the model. The
  owner's check set favoured `auto` on the 2B model (see ARCHITECTURE.md,
  "Retrieval"), so `auto` stays the default and `agentic` is a setting.
- **The agent never runs a tool itself.** It hands every call to the
  ToolRunner, so dispatch stays the one path that checks allowlists, asks
  you, and logs each call.
- **Calls in a round run at the same time.** The model asked for them
  together, so none needs another's result, and a slow MCP server doesn't
  hold up a quick built-in.
- **merud searches before the model, for some questions.** A model that
  doesn't know a product can't tell it doesn't know it, and it searched for
  one it knew. Searching the user's own words first, in quotes for a name,
  puts the right pages in front of it. The calls still go through dispatch
  (non-negotiable 4), marked `caller = "meru"`, so the audit log shows which
  searches no model chose.
- **Notes, not pages, in history.** A follow-up needs to know what the page
  said, not the whole page; five notes of 300 characters cost at most 1,500 of
  the history's 8,000.
- **A separate pick call, not a longer router.** The router reads one token's
  probabilities and can't name skills. A second short call keeps the router's
  prompt and its calibration as they are, and running both at once costs no
  extra time.
