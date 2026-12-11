# Release notes

One file per release, newest first. The `release-notes` skill in
`.claude/skills/` writes each one, and `make release` uses it as the GitHub
release's text ([releasing.md](../releasing.md)).

- [v0.8.3](v0.8.3.md): a tools turn sends in full only the servers your question needs, and the model loads another on request
- [v0.8.2](v0.8.2.md): guards against prompt injection, a socket only your user can use, and quicker follow-ups when the router is unsure
- [v0.8.1](v0.8.1.md): Meru reads your files when you attach a picture, and a short thanks gets a quick reply from the fast model
- [v0.8.0](v0.8.0.md): Meru on Windows, with the desktop app, an NVIDIA GPU and a one-line installer for PowerShell
- [v0.7.8](v0.7.8.md): web search keeps its container under Podman, and a test runs it under Docker and Podman
- [v0.7.7](v0.7.7.md): the daily count adds six fields, so installs count per week, per month and in total, still with no ID
- [v0.7.6](v0.7.6.md): one anonymous count a day that you choose, straight answers about Meru itself, and a model that retries a call it got wrong
- [v0.7.4](v0.7.4.md): sign in to MCP servers on the internet with OAuth, every connected source checked, and photos in the pages Meru writes
- [v0.7.3](v0.7.3.md): secrets stay out of merud.log, spans and server errors
- [v0.7.2](v0.7.2.md): web search with Podman, a clear sentence when Ollama stops, and new chats on Auto
- [v0.7.1](v0.7.1.md): questions of fact go to the main model, never the fast one
- [v0.7.0](v0.7.0.md): the router picks which model answers, a large model on request, and answer models on your own network after your yes
- [v0.6.4](v0.6.4.md): Meru refuses Ollama's cloud models, which would send a prompt off the machine
- [v0.6.3](v0.6.3.md): Word, Excel and CSV files, exact answers about a sheet with `analyze_table`, and turns that say why they stopped
- [v0.6.2](v0.6.2.md): the desktop app and the Mac installer build on Wails beta.34
- [v0.6.1](v0.6.1.md): the Linux installer says when merud starts, and the docs, slides and poster catch up with v0.6.0
- [v0.6.0](v0.6.0.md): Meru on Linux with one command, a model sized by the graphics card, and speech to text on Linux
- [v0.5.0](v0.5.0.md): scheduled jobs, made in Settings, in `meru chat` or by asking, and web pages as an answer's sources
- [v0.4.20](v0.4.20.md): Meru says when it's still working, and slides for individuals and for organizations
- [v0.4.19](v0.4.19.md): room to read: a context window sized for the answer model, Continue, and websites you trust
- [v0.4.18](v0.4.18.md): voice in Meru.app, with Whisper run on your Mac, and `meru transcribe`
- [v0.4.17](v0.4.17.md): Meru reads your Apple Notes, live and read-only, and the installer helps with the grant
- [v0.4.16](v0.4.16.md): a scope you pick fences the tools that run, and the architecture documents match the code
- [v0.4.15](v0.4.15.md): picture questions load the right skill, and `meru check` sends pictures
- [v0.4.14](v0.4.14.md): the answer model reads the pictures a search finds, and a text-only model names one that can
- [v0.4.13](v0.4.13.md): image search, by words or like a picture you attach, and one search model for text and images
- [v0.4.12](v0.4.12.md): usage charts in the app, a /metrics page for Prometheus, and no Grafana stack
- [v0.4.11](v0.4.11.md): pages that need JavaScript, Google as a connector, and connectors you set up and fix from Settings, `meru chat` and the installer
- [v0.4.10](v0.4.10.md): connectors: Meru installs, runs and restarts Obsidian and web search for you, and waits for Ollama
- [v0.4.9](v0.4.9.md): past chats you can find, file, tag and delete, and honest answers about time and tools
- [v0.4.8](v0.4.8.md): the Mac installer opens after a download, and the benchmark in the README
- [v0.4.7](v0.4.7.md): benchmark charts of accuracy against time, and each Mac's default model
