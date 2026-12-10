# meru: agent guide

**Meru** is a personal AI assistant that runs on a machine you control: a
resident daemon (`merud`) that keeps open-weight models warm in Ollama, plus a thin CLI
(`meru`) that talks to it over a Unix socket. It is written in **Go**, so it ships as
native binaries you can redistribute. macOS on Apple silicon is the primary platform;
Linux is supported; Windows runs since v0.8.0, tested on Windows Server 2025 (#85).

Write every piece of code so that a developer new to Go can follow it, and explain
it in `docs/coding-notes/` (see [Explaining the code](#explaining-the-code)). Many
readers and contributors will come from Python, and code that reads plainly is also
easier to review.

## Read first

- [ARCHITECTURE.md](ARCHITECTURE.md): the design contract (level 300), written ahead
  of the code. [docs/architecture/100.md](docs/architecture/100.md) and
  [200.md](docs/architecture/200.md) explain the same design at gentler levels.
  **Change ARCHITECTURE.md first**: its text is the contract. Its figures are
  drawn in `docs/architecture/300.html` and rendered to PNG, so a figure change
  starts in that page's SVG. Then carry the change into 200, 100 and their HTML
  pages in the same PR: `300.html` mirrors ARCHITECTURE.md, `200.html` mirrors
  200.md, and `100.html` mirrors 100.md.
  The figures in ARCHITECTURE.md, 100.md and 200.md are PNG files in
  `docs/architecture/img/`, drawn from the SVG in 300.html, 100.html and
  200.html. After you change a figure's SVG in any of the three pages, run
  `make figures` to redraw them.
  If code and this doc disagree, one of them has a bug. Say which one; don't pick
  without saying so.
- [ROADMAP.md](ROADMAP.md): milestones v0.1 → v0.7, shipped in order. Each has a
  "Done when" line that serves as its acceptance test.
- [docs/lld.md](docs/lld.md): the low-level design: packages, the interfaces between
  them, and one question traced function by function. Start here before reading code.
- [docs/coding-notes/](docs/coding-notes/): plain-English explainers of the code.

## Status

Pre-alpha, with releases up to **v0.8.2**. ROADMAP.md ticks every item from v0.1
to v0.6:

- **v0.1:** `merud` and `meru` answer with local models, stream the answer, keep
  JSONL session transcripts and route each question with the one-token router.
- **v0.2:** the SQLite store, the folder indexer with its watcher, hybrid
  retrieval, and answers that cite their sources.
- **v0.3:** tools, each call through `dispatch`: MCP servers, A2A agents,
  `[[commands]]` entries, `web_search` and `web_fetch` through a SearXNG the user
  runs, approvals in both clients, the `tool_calls` log, the server catalog and
  secrets in `~/.meru/secrets.toml`.
- **v0.4:** memories, with your profile in every prompt and recall on each turn,
  session summaries, skills with progressive disclosure, `write_file` into
  `~/meru-output/`, and a context budget for the prompt.
- **v0.5:** scheduled jobs: a prompt, a skill or a declared command on a cron
  schedule, with every N weeks and catch-up after sleep, each run a chat in the
  Jobs folder; managed in both clients and by asking through `schedule_job`
  (#167). Web answers list their pages as sources (#174).

The desktop app, `meru-desktop` (Wails v3, macOS first), came ahead of v0.5 at the
owner's request. It has the chat screen, Settings and the Setup screen, takes
files by the attach button or drag and drop, and asks `merud` to make every
change. `meru chat` does the same things in a terminal. The headless mode,
`meru run --json`, also came ahead of v0.5 (#52): it lets a script drive `merud`
as an agent harness, one JSON event per line. Since v0.4.9 both clients can file,
tag, delete and start incognito chats, and the file tools read past chats. Since
v0.4.10 `merud` runs connectors: it installs, starts and restarts the Obsidian
server and SearXNG from pinned manifests, and waits for Ollama when it's down.
Since v0.4.11 it runs Google too, the clients and the installer set up, fix and
adopt connectors through `merud`, and `web_fetch` reads pages that need
JavaScript through a headless Chrome (#101). Since v0.4.12 both clients chart
use on a Usage screen from `meru.db`, `merud` serves `/metrics` for a Prometheus
the user runs, and the Grafana stack is gone (#107). Since v0.4.13 Meru indexes
the images in its folders and finds them by words or like an attached picture,
with `embeddinggemma-2:440m` as the search model on both profiles (#118, #119).
Since v0.4.14 an answer model with vision reads those pictures through
`view_image` (#124). Since v0.4.17 Meru reads Apple Notes, live and
read-only, through three built-in tools (#140). Since v0.4.18 Meru.app has a
microphone: the whisper connector runs whisper.cpp's server on loopback, and
the transcribe op turns a recording into text the user checks (#143 to #148).
Since v0.4.19 `merud` sizes the answer model's context window from what
Ollama reports, a turn keeps its tool rounds inside it, an answer that stopped
short can Continue, and `web_fetch` can trust a website (#155 to #160).
Since v0.6.0 Meru runs on Linux: `internal/platform` holds what differs by
system, `meru setup` picks the answer model by GPU memory, `install-linux.sh`
installs Meru with one command, and whisper has a Linux build (#179 to #185).
Since v0.6.3 Meru reads Word, Excel and CSV files, and `analyze_table` answers
questions about a sheet exactly (#184, #202); follow-ups see the last turns'
tool calls (#200), a turn that runs out of rounds ends `capped` (#201), and a
built-in missing from a hand-written list shows as New (#123). Since v0.6.4
`merud` refuses Ollama's cloud models, in config and before each request (#211).
Since v0.7.0 the router can give an easy question to the fast model, a large
model answers on request, and an answer model may run on an `[[endpoints]]`
server on this machine or the user's own network, after the user's yes (#78). Since v0.7.1 a question of fact
never goes to the fast model (#220). Since v0.7.2 web search runs with Podman
when there is no Docker (#228). Since v0.7.3 `merud` hides every stored
secret in `merud.log`, in spans and in server errors (#238). Since v0.7.4 Meru
signs in to remote MCP servers with OAuth from either client (#237), and a
question about the user's own life checks every connected source (#241).
Since v0.8.0 Meru runs on Windows: `platform` reads the GPU there, the
desktop app builds without cgo, and `scripts/install.ps1` installs it (#271).
Outside the milestones,
Meru switches between named model sets at run time, searches the web first when a
question needs it, warms the answer model in the background, and ships
through `make release`, a one-line installer, and a Mac installer on a disk image
(`cmd/meru-installer`), which sets up Ollama, web search, folders and `merud` in
a window. Work goes milestone by milestone
([ROADMAP.md](ROADMAP.md)). Don't build a later milestone's features (digests,
notifications, `meru brief`) ahead of the milestone that owns them.
[docs/running.md](docs/running.md) shows how to build and run Meru.

Decided (details in ARCHITECTURE.md):

- **Agent loop:** hand-written. No agent framework.
- **Models:** Ollama 0.40.5 or later, on loopback. `lite` profile by default
  (MiniCPM5-2B + `embeddinggemma-2:440m`); `full` profile uses
  `qwen3.6:35b-a3b-mxfp8` + `embeddinggemma-2:440m`.
- **Storage:** JSONL session transcripts are the source of truth; SQLite via
  `ncruces/go-sqlite3` (no cgo) is the rebuildable index. Vectors sit in a plain
  table and vec1, bundled with the driver, supplies the distance function.
- **Indexing:** only the folders in `[index] folders`, nothing by default. The
  indexer skips secrets, hidden files, build folders and ignored files, and never
  follows a symlink.
- **Memory:** one Markdown file per memory under `~/.meru/memory/<kind>/`, indexed
  into SQLite; session summaries in the transcripts serve as episodic memory.
- **Protocols:** MCP client for tools, A2A client for other agents.
- **No sandbox.** Meru runs as an ordinary user process. Control sits at the tool
  and agent allowlists.
- **Observability:** OpenTelemetry metrics and traces, exported to loopback only.

## Design philosophy: simple wins every time

When two designs both work, pick the one with fewer moving parts, even if it is slower
or less general. Add complexity only when a measurement or a real second use case
demands it, and say which one in the PR. In practice:

- A function beats a type. A struct beats an interface. An interface appears when a
  second implementation exists, not before (`Engine` is the planned exception).
- One way to do each thing. One `dispatch` path, one store, one config file.
- No speculative flags, options, plugin points or "for later" code.
- Boring, well-known libraries over clever ones; the standard library over both.
- If a design needs a long explanation, look for a simpler design first.

## Writing

**Every piece of prose follows the `writing` skill** (`.claude/skills/writing/`):
README.md, ARCHITECTURE.md and the other docs, coding notes, code comments, commit
messages, GitHub issues, PR descriptions, PR and review comments, the feedback a
review gives, release notes, HTML pages and posters. Load the skill before drafting
and run its revision pass before you commit, post or publish. In short: short words,
active voice with a named actor, no `-ly` padding, no em-dashes, no stale phrases,
acronyms spelled out on first use, and none of the sentence-shape tells it lists.

Its scanner checks a file for the phrase-level tells and prints `path:line` for each
hit; run it on every file you write prose in, and on a scratch file holding an issue
or a comment before you post it:

```sh
python3 .claude/skills/writing/prose-scan.py README.md docs/faq/install.md
```

Each hit is a candidate to read: a ban list or a quotation may use the word on
purpose. The shape tells, such as parallel sentences and summary beats, still need a
read by eye.

Examples come from the catalog servers (`google` for mail and calendar, `obsidian`
for notes) and the built-in `web_search`, and the repository carries no trading or
personal-finance examples. One exception: a page in `docs/faq/` may give the setup
steps for a finance MCP server, such as Robinhood's or Yahoo Finance's, and it
allows only tools that read, never one that places, changes or cancels an order.

The skills `writing`, `explainer` and `poster-making` come from the owner's
`my-ai-assets` repo; don't rewrite them here. Meru also ships copies of `writing` and
`explainer` as built-in skills under `internal/skills/builtin/`; `poster-making` is a
repo tool only and doesn't ship. The built-in `writing` carries `SKILL.md` alone:
Meru's model can't run `prose-scan.py`, so the script stays in `.claude/skills/writing/`. Update those two built-ins by copying from
`my-ai-assets`, never by editing them in place. The other three built-ins,
`web-research`, `file-research` and `mail-research`, are Meru's own; their only
copies live in `internal/skills/builtin/`.

## Non-negotiables

1. **No prompt goes to the internet, and none leaves the machine without the
   user's yes.** The fast model and the embedding model, and everything they do
   (routing, skill picks, summaries, indexing, search), run on Ollama on
   loopback. Only an answer model may run on another server: an `[[endpoints]]`
   entry the user names, which speaks the OpenAI chat completions API, at the
   reach it says: `local` for loopback, or `near-edge` for an address on the
   user's own network or private cloud network. Meru has no reach for the
   internet; don't add one, and raise it instead if a change seems to need one.
   A turn goes near-edge only after the user answers "this time" or "this chat"
   to the question it asks; never "always". An incognito chat and a scheduled job never
   leave, and a client that can't ask keeps the turn here. The code holds no
   provider's address and no provider's SDK: the user types every URL. Model
   traffic never goes to one of Ollama's cloud models, which Ollama runs on
   ollama.com: config refuses one by name, and the engine refuses one Ollama
   describes as remote. The owner chose this on 1 November 2026, in place of
   "no cloud-model code path", and narrowed it to near-edge on 2 November 2026
   (#78, [the design](docs/design/model-router.md)).
2. **No telemetry leaves the machine except the anonymous daily usage report, and
   no update checks or crash reports, ever.** The report is one fixed set of thirteen
   coarse fields, listed in ARCHITECTURE.md, "Anonymous usage report", with no ID,
   no text and no time of day; each is a bucket, a version or a yes-or-no that
   `merud` works out on the machine. `merud` sends it at most once a day, and only
   after `meru chat` or Meru.app has shown the notice, on an earlier day unless the
   user asks for today's with Send today's now. It is off for anyone who says
   no, sets `DO_NOT_TRACK`, or upgraded from a release without it and hasn't said
   yes; the model can never turn it on. A new field needs a new report version,
   and a new version shows the notice again. Only `internal/usagereport` sends it.
   The owner chose this on 11 November 2026 (#251), in place of "no telemetry
   leaves the machine, ever". Meru measures itself with OpenTelemetry, but exports
   only to a loopback endpoint the user runs. `merud` must refuse a non-loopback OTLP endpoint, and prompt and
   response text stay out of spans unless `capture_content = true`.
3. **Deny-by-default for tools and agents.** New MCP servers and A2A agents contribute
   nothing until config allowlists them. `merud` itself connects only to loopback,
   except to A2A agents and Streamable HTTP MCP servers marked `remote = true`, to
   the answer endpoints in `[[endpoints]]` on the user's own network, to the
   usage-report collector (non-negotiable 2), and
   to public web pages through `web_fetch`, which is on by default and fetches only
   when the model asks; taking it out of `[builtin] tools` turns it off. That tool refuses
   loopback and private addresses at connect time, and asks the user before it
   fetches a URL that no search result or question of the user's gave in the same
   session, and before any download. A page that needs JavaScript loads in a
   headless Chrome whose every request goes through a proxy in `merud` with the
   same check; the proxy refuses everything while no page loads.
4. **Every tool call goes through `dispatch`**, which logs it to `tool_calls` and the
   session transcript. That covers MCP tools, A2A agents, local commands and
   built-in tools such as `configure` and `remember`. Never add a second path.
   An incognito chat has no transcript: its calls still go through `dispatch`,
   and each still gets a `tool_calls` row with the tool, server, kind, time,
   duration, outcome and approval, but no arguments and no result. Deleting a
   chat keeps its `tool_calls` rows and strips them the same way.
5. **Nothing for sale, anywhere.** Meru comes under the Apache License 2.0 and
   offers nothing for sale: no offer of a paid licence, no pricing, no invitation
   to buy, no sponsor link. That holds for the README, `CONTRIBUTING.md`, the
   desktop app's About panel, the landing page, the posters and issue templates.

## Shape

- `merud` is the resident daemon: keeps models warm, owns the store, the MCP and A2A
  clients, the scheduler and the agent loop.
- `meru` is a thin client over `~/.meru/merud.sock`. No model or store logic in the
  CLI, and no imports from engine or store packages.
- The `Engine` interface has four methods: `Generate`, `Stream`, `Embed`, `Info`.
  Resist growing it.
- Model names live in `config.toml`, never in code.
- Files are the source of truth. Anything in `~/.meru/meru.db` must be rebuildable from
  files and config. The one exception is the `tool_calls` rows of an incognito or
  deleted chat, which have no file behind them on purpose; a rebuild drops them.
- Instrument new stages with OTel. Use GenAI/MCP semantic-convention names where they
  exist, `meru.*` otherwise. Metric attributes must be bounded sets (model, tier,
  server, tool, outcome); never IDs, paths or text.

## Layout

The repo as it stands. Each `internal/` package has a `doc.go`; each command puts
its package comment at the top of `main.go` instead. Each package has a note in
`docs/coding-notes/`, with a few sharing one: `merud.md` covers `cmd/merud`,
`testing.md` covers `policy`, `testutil` and `cmd/fakeollama`, `e2e.md` covers
`test/e2e` and `cmd/fakemcp`, and `engine.md` covers `loopback`. Add a package
only when its milestone needs it.

```text
AGENTS.md            this guide; CLAUDE.md only points here
ARCHITECTURE.md      the design contract, level 300
ROADMAP.md           milestones and their "Done when" lines
README.md            what Meru is, how to try it, the status line
CONTRIBUTING.md      how to contribute, and the contributor agreement
LICENSE              Apache License 2.0
NOTICE               copyright line and the personal-project disclaimer
config.example.toml  every config key with its default; a copy of internal/config/template.toml
Makefile             `make check` runs everything CI runs
go.mod, go.sum       one module, github.com/aarora79/meru

cmd/
  merud/             the daemon: main.go wires config, engine, router, store, indexer, tools,
                     socket and agent loop; one file per group of socket ops (history, chats,
                     memory, skills, tools, connectors, connections, folders, models, save,
                     index); connectors.go also joins the connector supervisors to the pool; sessions.go
                     replays transcripts and runs the summarizer;
                     backends.go joins the MCP pool to dispatch; ollama.go watches Ollama and
                     gates requests until merud is ready; runtime.go warms the models;
                     machine.go describes the computer for the system prompt; jobs.go runs [[jobs]]
                     through the agent and answers the job ops; window.go sizes the
                     answer model's context window; endpoints.go builds the
                     engines for [[endpoints]]; metrics.go serves
                     /metrics; speech.go answers the transcribe op; usagereport.go answers
                     the usage_report op
  meru/              the thin client, one file per subcommand: one question and `chat`
                     (main.go), `ping`, `index [-status]`, `tools`, `log`, `usage`, `setup`,
                     `setup user` (user.go), `config template`, `memory list|add|forget`,
                     `skills list|show|reset`, `mcp list|status|add|remove|login` (mcp.go, probe.go),
                     `mcp adopt|unadopt` (adopt.go),
                     `check` and `check report` (check.go, checkfile.go, checkreport.go), `run --json`
                     (run.go), `transcribe` (transcribe.go), `report` (report.go), the approval prompt (approve.go) and
                     the terminal styles (look.go)
  meru-desktop/      the desktop app's window (Wails v3, build tag `desktop`, needs cgo), with
                     Info.plist and Meru.icns for Meru.app
  meru-installer/    the Mac installer's window, "Install Meru.app" (Wails v3, build tag
                     `desktop`), with its Info.plist
  fakeollama/        a fake Ollama server for end-to-end tests
  fakemcp/           a small MCP server over stdio for end-to-end tests
internal/
  config/            config.toml: defaults, profiles, validation; template.toml is the source of
                     config.example.toml and `meru config template`
  engine/            the Engine interface and OllamaEngine (chat, stream, embed, info); OpenAIEngine
                     for the answer models in [[endpoints]] (openai.go, endpoint.go), and
                     Engines, which sends each call to its engine
  router/            the one-token route classifier (docs/fast-router.md); labelled questions in testdata/
  store/             meru.db: documents, chunks, vectors, the keyword index, memories, messages
                     and session turns, tool_calls
  retrieve/          hybrid search over files, memories and past sessions: vector + keyword,
                     merged by reciprocal-rank fusion
  index/             reads [index] folders and the memory folder into the store: skip rules,
                     .gitignore, Markdown, HTML, PDF and code, chunking, watching; Word,
                     Excel and CSV files through capped ZIP parts (ooxml.go), docx.go,
                     xlsx.go, csv.go, and table.go, which chunks a sheet by rows
  dispatch/          the one path for every tool call: allowlist, approval, audit, metrics
  mcp/               the MCP client pool: stdio and Streamable HTTP, allowlists, the probe
                     `meru mcp add` runs before it saves a server, and the OAuth sign-in to a
                     remote server, with its loopback callback and saved tokens (oauth.go)
  a2a/               the A2A client: agent cards, skills as tools, streaming calls
  builtin/           the twenty tools inside merud: `configure`, `datetime`, `about_meru`,
                     `remember`, `write_file`, `edit_file` (editfile.go), the read-only `read_file`, `list_folder`,
                     `grep`, `search_files`, `search_images` (searchimages.go),
                     `view_image` (viewimage.go) and `analyze_table` (table.go, with its
                     arithmetic in tablequery.go), `web_search` and `web_fetch`
                     (web.go, webguard.go, webdownload.go), and the Apple Notes tools
                     `search_notes`, `list_notes` and `read_note` (notes.go), and
                     `schedule_job` (schedulejob.go), and `load_tools` (loadtools.go), which loads one server's
                     tools for the catalog; chats.go lets the first three read the past chats in ~/.meru/sessions
  applenotes/        reads the Notes app's NoteStore.sqlite, live and read-only, for the
                     Apple Notes tools: schema found at run time, note text decoded from
                     its gzipped protobuf
  speech/            speech to text for the transcribe op: checks a WAV recording, posts it to
                     the whisper connector's whisper-server, and cleans Whisper's markers
  jobs/              scheduled jobs (v0.5): five-field cron schedules with every_weeks, the
                     next run and the words for it, catch-up after sleep, and the loop that
                     runs each job one at a time and stops one on request
  usagereport/       the anonymous daily usage report: its thirteen fields, the rule for when it
                     goes, the record in ~/.meru/usage-report.jsonl, and the one HTTP client
                     that sends it
  render/            web_fetch's page reader: a fresh headless Chrome per page that needs
                     JavaScript, driven over two pipes (cdp.go), behind a proxy that applies
                     web_fetch's address check (proxy.go)
  commands/          the [[commands]] entries: local programs run with no shell, typed parameters
  catalog/           the starter MCP servers and SearXNG, the safe append to config.toml, and
                     one-list edits and removals in it; Adopt's edit and its undo (adopt.go);
                     adding, replacing and removing one [[jobs]] entry (jobs.go)
  secrets/           ~/.meru/secrets.toml: secret:<name> references and redaction
  skills/            loads SKILL.md folders; builtin/ ships writing, explainer, web-research,
                     file-research and mail-research
  memory/            one Markdown file per memory under memory/<kind>/; the profile kinds go in every prompt
  summarize/         session summaries: the fast model summarizes quiet sessions, for recall by episode
  agent/             one turn: ask before an answer endpoint off the machine (consent.go), route,
                     build the prompt within the budget (budget.go), pick a
                     skill, recall memories and earlier chats, find images like an attached
                     one (similar.go), run tool rounds, stream the answer
  transcript/        append-only JSONL session files, and listing them; meta lines for a
                     chat's folder and tags, folders.json, deleting a chat, and incognito
                     sessions held in memory
  rpc/               newline-delimited JSON over the Unix socket: client, server, and the types
                     of every op and event
  obs/               OpenTelemetry metrics and traces, loopback only, the /metrics page
                     for Prometheus (prometheus.go), and the slog handler
  loopback/          the one rule for "this address is on this machine", and NearEdge, the rule
                     for a near-edge endpoint's address (nearedge.go)
  platform/          what differs between macOS, Linux and Windows, one row per system, and
                     reading this machine, GPU included; its one exec site is run.go
  tui/               the Bubble Tea UI behind `meru chat`, with the desktop app's features as
                     slash commands and boxes
  about/             the tagline, the version and the project's links, for both clients
  desktop/           the desktop app minus the window: the Bridge, its views, and the page in
                     web/ (index.html, app.css, js/, vendored marked and DOMPurify in vendor/,
                     fonts/)
  opener/            opens a clicked http, https or file link with the system opener, no shell
  installer/         the Mac installer minus the window: its eleven steps, the Bridge, the
                     allowlist of programs it runs (run.go), and the page in web/
  connectors/        the connector manifests (manifests/*.toml, compiled in) with pinned
                     versions, and the checks on them; the pinned Node, uv and
                     chrome-headless-shell (runtimes.go), installs into ~/.meru/runtime
                     (install.go, launch.go), and run.go, its one exec site, which also starts
                     Chrome for render (StartPiped); the supervisor merud runs per MCP connector, Obsidian over
                     stdio and Google over HTTP with its sign-in (supervisor.go), its states
                     and settings check (status.go) and health check (health.go); the SearXNG
                     container's supervisor (container.go); Adopt, which moves a hand-added
                     entry over to its connector and back (adopt.go)
  policy/            tests that enforce the non-negotiables and the thin client; deny-lists in
                     testdata/, allowed URLs in allowed_urls.txt
  testutil/fakeollama/  the fake Ollama used by unit and e2e tests
collector/           the usage-report collector: a Cloudflare Worker (worker.js), its D1 table,
                     its deploy settings and check.sh; JavaScript, outside the Go module
test/e2e/            end-to-end tests: real binaries against the fake Ollama and fake MCP
testdata/vault/      a made-up Obsidian vault for trying and testing Meru without personal files
deploy/              launchd/ and systemd/ service files, and linux/meru.desktop for the app menu
scripts/             release.sh, which `make release` runs; install.sh, the one-line
                     installer, install-linux.sh, Linux's, and install.ps1, Windows';
                     dmg-readme.txt, the read-me
                     on the installer's disk image;
                     bench.sh, which `make bench` runs
dist/                git-ignored; `make release` packs a release here
bench/               git-ignored; the private benchmark: tasks.jsonl, results/ and home/
docs/
  architecture/      100.md, 200.md and the HTML pages 100.html, 200.html and 300.html;
                     harness.md, one turn through the agent harness at level 300;
                     index.html sends old links to 100.html; img/ holds the figures
                     as PNG files and render.sh, which draws them
  coding-notes/      one note per package, and go-basics/ for Go concepts
  design/            one high-level design per large feature, Markdown with SVG figures in
                     img/: how the feature works from end to end, linking back to
                     ARCHITECTURE.md, which stays the contract
  lld.md             the low-level design
  running.md         how to build and run Meru
  windows.md         Windows (#85): install.ps1, and its steps by hand: the NVIDIA driver,
                     building from source, web search without containers
  faq/               one page per "how do I…" question, listed in index.md
  benchmarks/        the benchmark: README.md (how it works, how to build your own dataset) and
                     results.md, which `make bench-report` writes; the dataset stays in bench/
  observability.md   reading the metrics: the Usage page, /metrics for Prometheus, traces
  ci.md              what each check in CI does
  fast-router.md     how the one-token router works
  google-setup.md    setting up Gmail, Calendar and Drive for the `google` server
  releasing.md       how the owner builds and publishes a release
  release-notes/     one file of release notes per version, from v0.4.7; the release-notes
                     skill writes them and `make release` publishes each as the release's text
  examples/          a starter check file for `meru check`, and vault-digest.sh, a second
                     agent that drives `meru run --json`
  img/               the logo and the social preview image
  posters/           the one-page poster: HTML, PNGs and PDF
  slides/            two decks, each HTML and PDF: an overview for anyone, with a part for
                     organizations, and one for developers
  index.html         the landing page GitHub Pages serves at aarora79.github.io/meru
.claude/skills/      writing, explainer, poster-making, new-feature-design, pr-review,
                     meru-install, release-notes
.github/             CI and security workflows, Dependabot, the pull-request template
.scratchpad/         git-ignored; the design and review skills write here
```

**Dependency rule.** `cmd/meru` stays thin: it may import `rpc`, `config`, `tui`,
`about`, `loopback` and `platform`, plus `catalog` and `secrets`, which `meru setup` and `meru mcp add`
use to write `config.toml` and `secrets.toml`. It never imports `engine`,
`transcript`, `agent`, `store`, `retrieve`, `index`, `memory`, `summarize`, `mcp`,
`dispatch`, `a2a`, `builtin`, `commands`, `connectors`, `render`, `applenotes`, `speech`, `usagereport` or anything else that talks to a model, stores data
or runs a program.
The desktop app (`cmd/meru-desktop` and `internal/desktop`) is thinner still: it
may import `rpc`, `config`, `loopback`, `opener`, `about` and `platform`, plus Wails in the command,
and neither `catalog`, `secrets` nor `tui`; it never touches Wails' updater.
The Mac installer (`cmd/meru-installer` and `internal/installer`) runs before
`merud` exists, so it may write config through `catalog`, the profile through
`memory` and ask `merud` over `rpc`; it never imports `engine`, `agent`, `store`,
`index`, `dispatch`, `mcp`, `a2a`, `builtin`, `commands`, `connectors`, `render`, `applenotes`, `speech` or `usagereport`. It starts programs
only in `internal/installer/run.go`, from a fixed allowlist of absolute paths,
with no shell.
`internal/policy` fails the build if any of this changes, directly or through
another package. `loopback`, `about` and `platform` import only the standard library, so
any package can use them. Code asks `platform` what differs by system instead of
testing `runtime.GOOS`.

Everything lives under `internal/`, because Meru is an app and no other module should
import it.

## Go practices

**Tooling.** One module at the repo root, with the Go version pinned in `go.mod`.
`gofmt` and `go vet` must be clean. Run `staticcheck` and `govulncheck` before a PR
when installed. Keep `go.mod` tidy (`go mod tidy`) and commit `go.sum`.

**Packages and names.**

- Name a package for what it provides: `engine`, `store`. Never `util`, `common`,
  `helpers`.
- Avoid stutter: prefer `engine.New` to `engine.NewEngine` when the short name stays
  clear.
- `MixedCaps`, no underscores. Acronyms keep their case: `ID`, `URL`, `HTTP`.
- Short names for short scopes (`i`, `err`, `ctx`); descriptive names for exported
  identifiers and long-lived variables.

**Errors.**

- Return `error` as the last result and check it on the next line.
- Add context when passing an error up: `fmt.Errorf("open store %s: %w", path, err)`.
- Compare with `errors.Is` / `errors.As`, never by string.
- Handle an error once: either log it or return it, not both.
- No `panic` for expected failures. Panic only for programmer mistakes during startup.

**Context and concurrency.**

- `ctx context.Context` is the first parameter of anything that does I/O, calls a
  model or calls a tool. Never store it in a struct.
- Every goroutine has an owner who can stop it and wait for it. Prefer
  `errgroup.Group` over a hand-rolled `sync.WaitGroup` plus error channels.
- The sender closes a channel, never the receiver. Protect shared state with a
  `sync.Mutex` declared next to the fields it guards.
- Don't start goroutines "for speed" without a measurement.

**Types and interfaces.**

- Accept interfaces, return concrete types. Define an interface in the package that
  uses it, with only the methods it calls.
- Make the zero value useful where you can; use `New…` constructors when setup is
  needed.
- No generics unless they remove real duplication. No reflection. No `init()` side
  effects. No package-level mutable state.

**Resources.** Put `defer x.Close()` right after the successful open. For files you
write, check the error from `Close`.

**Portability.** Build paths with `filepath`, find the home directory with
`os.UserHomeDir`, and never hard-code `/` separators or `~`. Put what differs by system in `internal/platform`'s table, which
tests check for every system on any machine. Keep build tags (`_darwin.go`,
`_linux.go`, `_windows.go`) for code that calls one system's own API, in as few
files as possible. `GOOS=linux go build ./...` and `GOOS=windows go build ./...` must succeed.

**Config.** Parse `config.toml` once at startup into typed structs, validate
everything (including "is this address loopback?"), and fail fast with a clear message.

**Logging.** `log/slog` with key-value pairs, to a local file. Never log prompt text
or tool results at info level.

**Tests.**

- Standard `testing` package only; no assertion libraries.
- Table-driven tests with `t.Run` subtests. `t.TempDir()` for files.
- Fake Ollama and MCP servers with `httptest` or in-process stubs; unit tests never
  need a real model.
- Fixtures and golden files go in `testdata/`.
- `go test -race ./...` must pass.

**Dependencies.** Standard library first. Each new module needs a reason in the PR
description. Expected ones: `modelcontextprotocol/go-sdk`, the A2A Go SDK
(`a2aproject/a2a-go/v2`),
`ncruces/go-sqlite3` (with its bundled vec1 and FTS5), OpenTelemetry Go, a TOML
parser, `golang.org/x/sync` (for `errgroup`, which runs `merud`'s server, startup
scan and watcher side by side), Bubble Tea with Bubbles for the `meru chat`
terminal UI, with Glamour to render an answer's Markdown, goldmark to find its
links and code blocks, and Lip Gloss, termenv and `charmbracelet/x/ansi` for
styles and widths, `golang.org/x/term` so `meru setup` reads an API key without echo,
`golang.org/x/sys` so `merud` can read a socket peer's user ID,
and for the indexer `fsnotify`, `golang.org/x/net/html` and `ledongthuc/pdf`.
The desktop app adds Wails v3 (`wailsapp/wails/v3`, pinned to a beta), and its
page vendors marked, DOMPurify and its fonts as files, with no Node or npm.

## Writing comments

Comments are for a reader who knows programming but not Go. They should be able to
read a file top to bottom and understand what it does and why.

- **Every package** has a package comment: what the package is for, where it sits
  in ARCHITECTURE.md, and what it chooses not to do. An `internal/` package keeps
  it in `doc.go`; a command keeps it at the top of `main.go`.
- **Every file** opens with a short comment on what lives in it.
- **Every function and type**, exported or not, gets a doc comment starting with its
  name: what it does, what it returns, and when it fails.
- **Explain Go features the first time they appear in a file**, in one line: `:=`,
  multiple return values, `if err != nil`, pointer vs value receivers, `defer`,
  goroutines, channels, `select`, struct tags, embedding, `iota`, generics.
  Example: `// defer runs f.Close() when this function returns, even on an error.`
- **Explain why**, not only what: why this approach, why this limit, why this order.
  Link the ARCHITECTURE.md section when a design rule drives the code.
- Plain English, short sentences. Follow the `writing` skill. Don't narrate trivial
  lines like `i++`.

## Explaining the code

`docs/coding-notes/` holds plain-English explainers for someone new to Go. Rules:

- **Any PR that adds or changes code updates the matching note in the same PR.** A PR
  without its note doesn't merge.
- One note per package (`engine.md`, `agent.md`, …), plus short notes in
  `docs/coding-notes/go-basics/` for Go concepts, written the first time the code uses
  them (`errors.md`, `context.md`, `goroutines.md`, …).
- Follow the template in [docs/coding-notes/README.md](docs/coding-notes/README.md),
  and add each new note to its index.

## Skills in this repo

In `.claude/skills/`:

- **`writing`**: for every piece of prose: docs, coding notes, comments, issues, PR
  descriptions and review comments; `prose-scan.py` beside it scans a file for the tells.
- **`new-feature-design`**: design a feature before coding it. Writes an issue, a
  low-level design, a review and a test plan to `.scratchpad/`.
- **`pr-review`**: multi-persona review of a PR, including a Go-mentor check that
  the comments and coding notes explain the change. It blocks a config key or socket
  op that misses a surface, and its `personas/security-patterns.md` lists Meru's
  security guards, which both skills check against.

Both skills started as copies of the skills of the same names in
[agentic-community/mcp-gateway-registry](https://github.com/agentic-community/mcp-gateway-registry),
rewritten for Go and for Meru.
- **`explainer`**: build a self-contained HTML explainer. Used for the pages in
  `docs/architecture/`; update them when the Markdown they mirror changes.
- **`poster-making`**: make a one-page poster. Output goes in `docs/posters/`.
- **`meru-install`**: walk a user through installing, updating or removing Meru
  from a GitHub release on a Mac or on Linux: it runs the right installer and
  checks `merud`, `meru`, `meru chat` and the desktop app until each answers,
  asking before each change.
- **`release-notes`**: write `docs/release-notes/vX.Y.Z.md` for a new version
  and open its pull request; `make release` then publishes it. Adapted from the
  skill of the same name in agentic-community/mcp-gateway-registry.

## Commands

```sh
make check            # everything CI runs, in order; run it before every PR
make test             # go test -race over every package
make e2e              # end-to-end tests: real binaries against the fake Ollama
make lint             # staticcheck
make vuln             # govulncheck
make sec              # gosec
make secrets          # scan the working tree for committed secrets
make fmt              # rewrite Go files in gofmt style
make cover            # tests with coverage, and the total
make build            # binaries for five platforms in bin/
make desktop          # the desktop app for this machine (cgo); make desktop-check vets it
make desktop-app      # wrap the desktop app in bin/Meru.app (macOS)
make desktop-linux    # pack the desktop app in dist/meru-desktop-VERSION-linux-ARCH.tar.gz (Linux)
make installer-app    # the Mac installer, with its payload, in "bin/Install Meru.app"
make dmg              # pack the installer in dist/Meru-dev-macos-arm64.dmg (Apple silicon)
make release VERSION=v0.4.1 DRY_RUN=1  # build and pack a release in dist/; drop DRY_RUN to publish
make router-eval      # score the router on labelled questions against local Ollama
make bench            # the private benchmark in bench/, each model set; make bench-report writes the page
make pick-eval        # score the skill pick on labelled questions against local Ollama
make figures          # redraw the figures in ARCHITECTURE.md, 100.md and 200.md from the HTML (needs Chrome)
go run ./cmd/merud    # run the daemon from source
go run ./cmd/meru "..."
```

Tools run through `go run` at pinned versions, so nothing needs installing. The
integration tests that talk to a real local Ollama are opt-in:
`go test -tags integration ./...` and `go test -tags 'e2e integration' ./test/e2e/...`.
[docs/ci.md](docs/ci.md) explains each check.

## Attribution

Do not add AI or assistant attribution to commits, PRs, code comments, or docs.
