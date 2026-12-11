<p align="center"><img src="docs/img/meru-social-preview.png" width="720" alt="Meru मेरु: a personal AI assistant that runs on a machine you control, with local models."></p>

# Meru

**A personal AI assistant that runs on your own machine.**

You have years of notes, a full inbox and a folder of repositories. The
assistants that could help with them want to read all of it in somebody else's
data center.

Meru reads it on your machine. It keeps open-weight models loaded in your
computer's memory, so a question needs no API key and costs only electricity. No
question goes to the internet. One leaves your computer only for a model server
you name on your own network, and only after you say yes, chat by chat. The
installer picks the model that fits your Mac's memory or your Linux machine's
graphics card.

[![Download the Mac installer](https://img.shields.io/badge/Download-Mac%20installer-2F6B4F?logo=apple&style=for-the-badge)](https://github.com/aarora79/meru/releases/latest/download/Meru-macos-arm64.dmg)
[![Install on Linux](https://img.shields.io/badge/Install-on%20Linux-2F6B4F?logo=linux&logoColor=white&style=for-the-badge)](#install-on-linux)
[![Latest release](https://img.shields.io/github/v/release/aarora79/meru?label=latest%20release)](https://github.com/aarora79/meru/releases/latest)

**Website:** [aarora79.github.io/meru](https://aarora79.github.io/meru/) ·
**Slides:** [Meru, an overview](https://aarora79.github.io/meru/slides/meru-overview.html)
([PDF](docs/slides/meru-overview.pdf)) ·
[Meru for developers](https://aarora79.github.io/meru/slides/meru-developers.html)
([PDF](docs/slides/meru-developers.pdf)) ·
[Meru for organizations](https://aarora79.github.io/meru/slides/meru-organizations.html)
([PDF](docs/slides/meru-organizations.pdf)) ·
[Meru for individuals](https://aarora79.github.io/meru/slides/meru-individuals.html)
([PDF](docs/slides/meru-individuals.pdf))

> **Status: pre-alpha, v0.8.3.** A tools turn sends the model in full only
> the servers your question needs and lists the rest by name. Once a chat has
> read mail or the web, Meru asks before each call that sends, shares or
> remembers. Meru runs on macOS, Linux and Windows.
> Answers from local models, your own files and
> tools you allow, with every tool call logged, and a scope you pick limits the
> tools a turn can run. Meru finds the pictures in your
> folders, by words or like one you attach, and a model that can see reads them.
> On a Mac it searches and reads your Apple Notes, and turns what you say into
> text with Whisper, on your Mac. It installs, runs and restarts
> Google, Obsidian and SearXNG for you, set up from Settings, reads pages that
> need JavaScript, and charts your use on its Usage screen. A question can read
> dozens of web pages, and an answer that stops short can Continue. It runs jobs on a
> schedule, such as a morning brief at 7 on weekdays, each run a chat in a Jobs
> folder, and you set them up in Settings, in `meru chat` or by asking. A web answer
> lists the pages it came from. It installs on Linux with one command, picks
> the answer model by the graphics card's memory, and knows its own name and model.
> It reads Word, Excel and CSV files, and adds up a sheet's rows exactly, with
> medians and percentiles worked out by its own code, never by the model.
> It refuses the cloud models Ollama offers, which would send your prompt off the machine.
> With routing on, the fast model answers greetings and rewording, and an answer model can run
> on a computer on your own network, after you say yes. Web search runs in Docker or Podman.
> It signs in to MCP servers on the internet, such as GitHub's or Slack's, through your
> browser, and looks in every source you connected for a question about your own life.
> It can send one anonymous count a day, with no ID or text, only once you say yes,
> and every report it sends sits in `~/.meru/usage-report.jsonl`.
> [ROADMAP.md](ROADMAP.md) · [release notes](docs/release-notes/README.md)

<p align="center"><img src="docs/img/desktop-app.png" width="760" alt="Meru.app: a rail with New chat, Incognito chat, New folder, chat search, folders and the chats of today and yesterday, and a status box saying Meru runs on this Mac with the qwen3.6:35b answer model; the main pane asks what to ask Meru, with three example questions and a switch between Auto, My files, Mail and calendar, Web and Just talk."></p>

Meru.app, the desktop app, is a window onto the same `merud`. The chat titles
are blurred.

## What Meru sends about itself

Since v0.7.6, Meru can send one anonymous count a day, and that is the only
thing it sends about itself. Here is a whole report, about 250 bytes:

```json
{"v":2,"meru":"0.7.7","os":"darwin","arch":"arm64","profile":"lite","age":"month","questions":"1-5",
 "active_days":"3-5","streak":"2-4","previous":"0.7.6","week_first":true,"month_first":false,"first":false}
```

That's the Meru version, the system and the chip's family, the model set, a rough
install age, rough counts of yesterday's questions and of the days you used Meru
last week, how many weeks in a row it has reported, the version it reported last,
and whether this is its first report of the week, the month or ever. It holds no
ID, no question or answer, no file name, no setting and no time of day. Those last
three let the project count installs per week and month, and in total, without an
ID; [the FAQ](docs/faq/usage-report.md#how-the-counts-work) shows how.

- **You choose.** A new install asks during setup. An upgrade from an earlier
  release sends nothing until you say yes, and `meru chat` and Meru.app ask you
  once.
- **Nothing goes before you've seen it.** `merud` sends only after Meru.app or
  `meru chat` has shown you the notice, at most once a day.
- **You can check every report.** `~/.meru/usage-report.jsonl` holds each one as
  sent, and the Usage screen and `meru report` show them.
- **You can turn it off** with the Usage screen's switch, `/report` in
  `meru chat`, `meru report off`, `send = "off"` under `[usage_report]` in
  `config.toml`, or `DO_NOT_TRACK=1` in `merud`'s environment.
- **Anyone can see the totals** at
  [meru-report.meru-workers.workers.dev](https://meru-report.meru-workers.workers.dev/).
  The collector, a Cloudflare Worker whose code is in [collector/](collector/),
  stores the date and the report's fields and no IP address.

Meru sends no crash reports and never checks for updates.
[docs/faq/usage-report.md](docs/faq/usage-report.md) has the details, and
[ARCHITECTURE.md](ARCHITECTURE.md#anonymous-usage-report) the full rule.

## How good are the local models?

We ran six answer models through a benchmark of 50 tasks, each three times:
direct questions, searches of your files, tasks that need one tool or several,
conversations over several turns, and honesty checks. Each installer picks the
answer model by your Mac's memory:

| Mac memory | Answer model | Tasks passed | Time to first token | Time to last token |
|------------|--------------|-------------:|--------------------:|-------------------:|
| under 32 GB | MiniCPM5-2B, the `lite` model | 68% | 11.6 s | 13.1 s |
| 32 to 47 GB | `gemma4:26b-a4b-it-qat` | 80% | 17.6 s | 18.3 s |
| 48 to 63 GB | `qwen3.6:35b` | 89% | 5.6 s | 10.4 s |
| 64 GB or more | `qwen3.6:35b-a3b-mxfp8` | 89% | 4.1 s | 6.5 s |

Times are medians on a Mac Studio (M4 Max, 64 GB) and count from the question
to the answer's first and last token, routing, search and tool calls included.
The tasks use the author's own files and mail, so they stay private; [the
benchmark results](docs/benchmarks/results.md) show every model we tried, pass
rates by kind of task, and charts of accuracy against speed. In November 2026
we tried [Inkling 2 Mini](docs/benchmarks/inkling-2-mini.md): it read files and
pictures well but stopped after the first of several tool calls, and took six
times as long as `qwen3.6:35b`, so you can pick it but no installer does.

## Install on a Mac

**In a window:** [download the Mac installer](https://github.com/aarora79/meru/releases/latest/download/Meru-macos-arm64.dmg), a disk image for Macs with
Apple silicon, open it, and open "Install Meru.app". Apple hasn't checked Meru,
so the first time macOS refuses: click Done, then Open Anyway in System
Settings, Privacy & Security.
It walks you through eleven steps: Meru, Ollama and the models, the folders Meru
reads, web search in Docker, your Obsidian notes, your Apple Notes, skills and commands, Gmail
and Calendar, your name, and starting `merud`, which then installs the servers
behind web search, Obsidian and Google. Each step says what it downloads before it starts, and you
can skip any but your name. [The Mac installer](docs/running.md#the-mac-installer)
lists what each step does.

**In Terminal:**

```sh
curl -fsSL https://github.com/aarora79/meru/releases/latest/download/install.sh | bash
```

The script downloads the latest release and checks it against `SHA256SUMS`. It
puts `meru` and `merud` in `~/.local/bin` and Meru.app in `/Applications`, then
offers Ollama, the models, `meru setup` and starting `merud` at login, asking
before each step. Windows has [its own installer](#install-on-windows), and
[docs/running.md](docs/running.md) covers
[building from source](docs/running.md#build-from-source).

Meru.app talks to `merud`, and `merud` to Ollama, so all three run together.
Either installer sets up all three; copying Meru.app by hand gives you a window
with nothing behind it.

## Install on Linux

Tested on Ubuntu 24.04:

```sh
curl -fsSL https://github.com/aarora79/meru/releases/latest/download/install-linux.sh | bash
```

The script checks the release against `SHA256SUMS` and puts `meru` and `merud`
in `~/.local/bin`. It then offers the desktop app, Ollama, `meru setup` and
`merud` as a systemd user service, asking before each step.
On a machine with an NVIDIA card, `meru setup` reads the card's memory and
offers the largest answer model that fits it;
[docs/running.md](docs/running.md#on-linux-with-an-nvidia-card) has the table.
The desktop app needs GTK 4 and WebKitGTK 6.0, which the script installs with
`apt`.

## Install on Windows

Tested on Windows Server 2025, in PowerShell:

```powershell
irm https://github.com/aarora79/meru/releases/latest/download/install.ps1 | iex
```

The script checks the release against `SHA256SUMS` and puts `meru` and `merud`
in `%LOCALAPPDATA%\Programs\Meru`, on your PATH. It then offers the desktop app,
NVIDIA's driver on Windows Server, Ollama, `meru setup`, and a Task Scheduler
task that starts `merud` at sign-in, asking before each step. Web search needs
Docker or Podman, which on Windows run through WSL2;
[docs/windows.md](docs/windows.md) covers a machine that can't run them.

## Install with a coding agent

If you use Claude Code or Codex, the `meru-install` skill can do the install
with you. It finds your system, runs the installer that fits it, and checks
`merud`, `meru`, `meru chat` and the desktop app until each one answers. It
asks before it changes anything. Copy the skill into your agent's skills
folder, then ask the agent to install Meru. The same skill updates or removes
Meru later.

**Claude Code** reads skills from `~/.claude/skills`. Start `claude` in any
folder afterwards and type `/meru-install`:

```sh
d=~/.claude/skills/meru-install; mkdir -p $d
for f in SKILL.md reference.md; do
  curl -fsSL "https://raw.githubusercontent.com/aarora79/meru/main/.claude/skills/meru-install/$f" -o $d/$f
done
```

**Codex** reads skills from `~/.agents/skills`. Start `codex` afterwards and
type `$meru-install`:

```sh
d=~/.agents/skills/meru-install; mkdir -p $d
for f in SKILL.md reference.md; do
  curl -fsSL "https://raw.githubusercontent.com/aarora79/meru/main/.claude/skills/meru-install/$f" -o $d/$f
done
```

## What it does

| Capability | What it means |
| --- | --- |
| **Local models** | Ollama runs the models on your machine, and `merud` keeps them loaded. |
| **Voice** | Press the microphone in Meru.app, speak, and press it again: Whisper, run by whisper.cpp on your computer, turns your words into text in the question box, and you check them before you press Send. The sound never leaves your computer and Meru keeps no recording. Turn it on in Settings, Connections; `meru transcribe recording.wav` does the same from a terminal. Macs with Apple silicon and Linux on x86-64. |
| **Search over your files** | Meru searches your notes, docs, PDFs and repos by keyword (BM25) and by meaning, and names the file behind each answer. |
| **Web search** | The built-in `web_search` tool searches through SearXNG, which you run in Docker; no account or API key. The built-in `web_fetch` tool reads a whole public page, answers a question from it with the fast model, or downloads a file; it asks you before it opens an address no search or question of yours gave. Taking it out of `[builtin] tools` turns it off. [docs/running.md](docs/running.md#web-search) shows the setup. |
| **MCP tools** | `meru setup` offers two servers: `google` for Gmail, Calendar and Drive, and `obsidian` for notes. It adds each one for you or shows you what to paste, and `meru mcp` shows which ones are connected. |
| **Other agents** | Meru hands tasks to agents you have allowed, over A2A. |
| **Memory** | Meru saves what it learns about you as small Markdown files you can edit or delete. |
| **Skills** | A skill is a Markdown file of instructions that Meru loads when a question needs it. Meru ships with `writing`, `explainer`, `web-research`, `file-research` and `mail-research`; `[skills] disabled` turns one off. |
| **Scheduled jobs** | Meru asks a question, runs a skill or runs a command you declared on a schedule, such as every weekday at 7 or every other Tuesday, so it can tell you things before you ask. Each run is a chat in the Jobs folder. Add jobs in Settings, with `/jobs` in `meru chat`, or by asking ("every weekday at 7, brief me on my calendar"), which shows the schedule in words before you approve it. |
| **Observability** | Meru records the tokens, time and tool calls of every question as OpenTelemetry metrics and traces. The Usage page charts them with nothing to install, and a Prometheus you run can read them from `merud` on your machine. |

## Why your own machine

Four reasons, most important first:

1. **Privacy you can check.** Meru reads your email, notes and calendar.
   On a machine you control, none of it ends up in anyone's training set. Meru
   needs no account and sends one anonymous count a day, which you can turn off.
2. **No cost per question.** Once you own the hardware, indexing ten years of notes
   or running a brief every morning adds nothing to any bill.
3. **It keeps working.** No deprecation notices, rate limits, outages or price
   changes. The model on your disk today still runs a year from now.
4. **You can inspect everything.** Your files are the source of truth, and the
   database is a copy Meru rebuilds from them: delete `meru.db` and Meru re-indexes.
   Memories and skills are Markdown files you can read, edit or delete.

Many assistants offer local models as one option next to cloud ones. Meru runs
local models, and the models that route, search and summarize never leave your
machine. You may add an answer model on a server on your own network, by name;
Meru then asks "this time" or "this chat" before a question goes there. Meru has
no setting that sends a question to the internet.

Two kinds of program can reach beyond your machine, and only once you add them to
config: MCP (Model Context Protocol) servers, such as Gmail and Calendar or your
Obsidian notes, and other agents over A2A (Agent2Agent). Meru allows none of their
tools until you name them, and logs every call. Web search goes through SearXNG, a
search engine you run on your machine, so only the search words leave it. When the
model needs what a page says, `merud` fetches that public page itself, and asks you
first for any address that no search or question of yours gave.

Apart from that, `merud` sends one thing about itself, the anonymous daily count
described in [What Meru sends about itself](#what-meru-sends-about-itself).

## What it is

Meru is two Go programs. `merud` is a daemon: it runs in the background, keeps the
models loaded, owns your index and memory, and talks to MCP servers and other
agents. `meru` is the command-line client; it connects to the daemon over a local
socket and starts in milliseconds, and Meru.app is a window onto the same daemon.
Go builds each program into one file that runs on macOS, Linux and Windows
([why Go](ARCHITECTURE.md#why-go)).

```
$ meru setup                               # Ollama, models, folders, tools
$ meru "what is the capital of France?"    # answered from the model alone
$ meru "when do I sow the tomatoes?"       # answered from your files, with Sources:
$ meru "search my obsidian vault for AI"   # calls a tool you allowed
$ meru chat                                # the terminal UI
$ meru log -n 20 -v                        # every tool call, with results
```

Config lives in `~/.meru/config.toml` and API keys in `~/.meru/secrets.toml`;
`meru setup` writes both. [Every command](docs/running.md#every-command) and
[every setting](docs/running.md#6-change-settings) are in docs/running.md.

## Why an enterprise would care

I built Meru for myself, and its design fits a common company problem: staff want
an assistant, and the data they would use it on can't leave the building.

- **The data stays put.** Meru runs on a laptop, a virtual desktop or a server in
  your own account, and reads email, documents, code and notes without sending any of
  it to a model provider. It can work on material that policy or regulation keeps
  in-house. The anonymous daily usage report carries none of it, and
  `[usage_report] send = "off"` stops it.
- **Every action is logged.** Each server's tools stay off until you allow them,
  risky ones ask before they run, and every call goes into an audit table and the
  session transcript. One function, `dispatch`, does all of this, so a reviewer
  checks one code path.
- **You can measure it.** For every question, Meru sends OpenTelemetry metrics and
  traces (tokens, time, which tool ran and which failed) to a collector you run, so
  usage and failures show up on a dashboard.
- **It installs anywhere.** Meru ships as native binaries, with no interpreter to
  install. It runs on employee laptops, virtual desktops, servers on your own network
  and machines with no internet connection.
- **No per-question bill.** You pay for the hardware you already own, so indexing
  ten years of records or running a daily brief for every employee depends on how
  much hardware you have.

Meru serves one person on one machine by design. A company would also want central
control over who may use which tools, and a summary of what the agents did, without
collecting anyone's data. The design leaves room for that; none of it exists yet.

## Hardware

Meru runs wherever Ollama and Go do:

- **macOS on Apple silicon:** supported and tested. Developed on a Mac Studio, M4 Max,
  64 GB.
- **Linux:** supported, including home servers and cloud virtual machines.
- **Windows:** supported on x86-64, tested on Windows Server 2025 with an NVIDIA
  L40S. Windows 10 and 11 should work but are untested. Web search needs Docker
  or Podman through WSL2, and the connectors Meru runs for you, such as Obsidian
  and Google, don't run on Windows yet ([#85](https://github.com/aarora79/meru/issues/85)).

Two model profiles ship with it (see [ARCHITECTURE.md](ARCHITECTURE.md#model-tiers)):

- **`lite` (default):** MiniCPM5-2B and `embeddinggemma-2:440m`, about 2.3 GB of downloads.
  Needs 16 GB of RAM and runs on a CPU, faster with a GPU or Apple silicon.
- **`full`:** `qwen3.6:35b-a3b-mxfp8`, a 38 GB mixture of experts, and
  `embeddinggemma-2:440m`. Needs Apple silicon with 64 GB or more.

[How good are the local models?](#how-good-are-the-local-models) gives the
answer model each installer picks for your Mac's memory, with its benchmark
results. The desktop app's Settings, Models lists the models we tried with
their `ollama pull` and `ollama run` commands and switches between them without
a restart. [docs/running.md](docs/running.md#which-model-for-which-mac) says
which model suits which Mac.

On a cloud server, Meru still sends no prompt to a model provider, but your data
lives on that server. The promise is "a machine you control"; where it sits is your
call.

## Docs

- [aarora79.github.io/meru](https://aarora79.github.io/meru/) — the web page: what
  Meru does, the install command and links to the three levels below
- Architecture, in three levels ([web pages](https://aarora79.github.io/meru/architecture/100.html)):
  - [100: the big picture](docs/architecture/100.md)
  - [200: how it works](docs/architecture/200.md)
  - [300: the full design](ARCHITECTURE.md), the design contract
  - [Connectors](docs/architecture/connectors.md): how Meru installs, starts and checks its own servers, starting with Obsidian
- [docs/posters/](docs/posters/) — the Meru poster
- [docs/running.md](docs/running.md) — install, run and troubleshoot Meru
- [docs/faq/](docs/faq/index.md) — short answers to "how do I…" questions, one page each
- [docs/faq/usage-report.md](docs/faq/usage-report.md): what the anonymous daily count sends, and how to turn it off
- [docs/observability.md](docs/observability.md) — read Meru's metrics: the Usage page, Prometheus and traces
- [docs/releasing.md](docs/releasing.md) — how a release gets built and published
- [docs/lld.md](docs/lld.md) — how the code fits together, for readers new to Go
- [ROADMAP.md](ROADMAP.md) — milestones, in shipping order
- [AGENTS.md](AGENTS.md) — repo rules for AI coding agents
- [CONTRIBUTING.md](CONTRIBUTING.md) — how to report a problem or send a change, and the contributor agreement

## Development

`make check` runs everything CI runs, and `make e2e` the end-to-end tests against a
fake Ollama. [CONTRIBUTING.md](CONTRIBUTING.md) says how to send a change,
[docs/ci.md](docs/ci.md) explains each check, and
[building from source](docs/running.md#build-from-source) is in docs/running.md.

## License

Apache License 2.0. [LICENSE](LICENSE) holds the full text, and [NOTICE](NOTICE)
the copyright line. You may use, change and ship Meru, in your own products
included, as long as you keep the notices.

Meru is a personal project. It is not affiliated with, endorsed by, or supported by
my employer.

Contributions come under the agreement in [CONTRIBUTING.md](CONTRIBUTING.md).

## The name

In some Eastern traditions, *Meru* (मेरु) is the cosmic mountain that the sun,
moon and stars turn around. This assistant takes the name because it works the
same way: it stays in one place, on your machine, and your notes, tools and daily
routine turn around it.
