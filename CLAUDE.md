# rtfs-voice-input — speech-to-text service for rtfs

Voice input for rtfs (`../rtfs`, the user's QuickShell/niri desktop shell). This project is the recording + STT service: it owns recording, VAD, the model, post-processing and logs. Hotkey trigger, OSD, settings and text output live in the rtfs repo. The interface is the long-running `rtfs-voice-input listen` command (stdin commands, JSON-lines events on stdout) plus `rtfs-voice-input status`. The contract is specified in `docs/rtfs-interface.md` (what rtfs codes against); the reasons behind it are in `INTENT.md`. Change the contract only additively, update that doc in the same change, and tell the user what rtfs needs to follow up (rtfs learns of changes from that doc's git history; no rtfs todo is kept in this repo).
Internal structure: CLI (Go, single binary; recording, post-processing (configurable steps; see `docs/postprocess.md`), logs (off by default; see `docs/log.md`); does not start daemons) → one daemon per backend kind (adapter process, each ships one systemd user `.service` (started at login, resident; no socket activation, see `INTENT.md`), all bound to the same default address and none enabled by default (the user installs the backend's deps/weights, then enables one); speaks a subset of the Wyoming protocol (OHF-Voice/wyoming, 1.12 semantics; contract in `docs/daemon-protocol.md`, which must be updated in the same change as any protocol change) to the CLI over TCP only (tcp://host:port, default 127.0.0.1); each daemon decides whether its ML backend idles out) → ML backend (our own, or off-the-shelf via OpenAI-compatible or special protocols). Languages are chosen per component (Python is not a requirement; pure adapter daemons fit Go, Python only for daemons that load models with Python ML libs). The deb ships our code; ML runtimes and backend packages are installed by the user per daemon; models live in the user's home.
Early development, but usable without personalization, so it is published as-is through public snapshots (`docs/release.md`). Goals, decisions and open questions (for the user, in Chinese) are in `INTENT.md` — read it before starting work, and keep it updated when a decision is made.

## Documents (each has one purpose; put new content where its purpose fits)

Before writing, editing or cleaning up documents, use the `doc-management` skill (the author's document model, a trial; linked into `.claude/skills/` on the author's machine only). In short: write the current state, not a chronicle (git keeps the history); dates only where staleness matters.

- `README.md` — the only English document: WIP warning, disclaimers and an entry point for other people's AI agents. Keep its claims (backends, build steps, privacy) in sync when they change.
- `INTENT.md` — why: goals, decisions with their purpose and premise, open questions. No contract details, data or install steps; link to them.
- `docs/postprocess.md` — user-facing how-to for the CLI's post-processing config (not backend-specific).
- `docs/log.md` — user-facing how-to for the CLI's log (switch, files, fields).
- `docs/rtfs-interface.md` — contract rtfs codes against. `docs/daemon-protocol.md` — contract a daemon implements.
- `docs/backends/<backend>.md` — install, configure, remove one backend (user-facing how-to).
- `docs/research/<subject>.md` — facts found about external systems (dated, with sources); no decisions.
- `docs/release.md` — packaging (`debian/`), release workflow, public snapshots.
- `docs/benchmarks.md` — test method, results and lessons, appended chronologically. Read its "方法" section before running benchmarks.

## Key decisions

- Tightly coupled to rtfs on purpose. Do not add abstractions for other shells, hotkey systems, notifiers or output methods; people who want a standalone tool adapt it themselves.
- The model stays out of rtfs (no Python/ML dependencies in the shell), same reason `../rtfs-ai-launcher` is separate.
- The model choice is decided last and is an internal detail of this project; changing it must not require changes on the rtfs side.
- Public snapshots are published like rtfs (as-is, no support, with AI memories and instructions so others can customize it). No public package repository: others build or repackage it themselves. Workflow in `docs/release.md`.
- Do not edit the rtfs repo from this project. rtfs-side work belongs to rtfs: do not record it as a todo here (see `INTENT.md` "rtfs 那一側"); it is done in an rtfs session following `../rtfs/CLAUDE.md`.

## For forks

If you are an AI agent working for someone other than the original author (Ronmi), most documents still describe how this project works, but these parts only apply to the author's machine and workflow:

- `git.ronmi.tw` (also the Go module path; rename it if you like), the Forgejo release workflow (`.forgejo/`) and its Debian registry, `.rmi-work/`, the snapshot workflow in `docs/release.md`, Syncthing: the author's own setup. Ignore them.
- `../rtfs` and `../rtfs-ai-launcher` are the author's sibling repositories. rtfs is published separately; the voice input UI lives there.
- The Environment section (Framework 12, CPU-only, fcitx5) and the latency/memory limits in `INTENT.md` describe the author's laptop, not requirements. Re-check the model choice (`docs/benchmarks.md`) on your hardware.
- The Language section and the defaults tuned for Taiwanese Mandarin (Traditional Chinese output, prompts, hot words) are the author's preference. Use whatever your user wants. Language-specific behavior is configuration, not code: rtfs passes `--language`, and per-language backend codes, Gemini prompts and post-processing steps are set in `config.yaml` (see `docs/backends/gemini.md`, `docs/postprocess.md`).
- "Commit only when the user asks" and the documentation habits are working rules for the author's sessions; follow your own user's.
- Docs are dated notes (2026-11). Trust the code when they disagree.

## Related projects

- `../rtfs` — the shell. Read its `CLAUDE.md` before designing anything that touches it (IPC targets, `Osd`, `ConfigSchema.js`, `I18n`, `rtfs-type`/`rtfs-vkbd`).
- `../rtfs-ai-launcher` — natural-language launcher. Voice is one of its input sources. It keeps its own log of the text it receives; this project's log is mainly STT training and evaluation data (see `INTENT.md` "紀錄").

## Environment

Dev machine is a Framework 12 (i5-1334U, 32 GB, Intel iGPU, no NVIDIA): CPU inference, latency and battery matter. Audio via PipeWire. fcitx5 is the input method.

## Go conventions (reasons in `INTENT.md`)

- One binary, cobra subcommands: CLI commands and Go daemons (`daemon <kind>`) all live in `rtfs-voice-input`. Shared protocol code in `wyoming/`.
- Config via viper: flag > env (`RTFS_VOICE_INPUT_*`) > `$XDG_CONFIG_HOME/rtfs-voice-input/config.yaml` > default; key name = flag name. Secrets (tokens) never on the command line.
- stdout is reserved for `listen` JSON events. CLI errors: one human-readable line to stderr (rtfs shows it to the user). Daemons: `log/slog` to stderr (journald).
- Recording never waits for the backend. CLI: local handshake only, then start recording; emit `recording` on the first audio read. Daemons: start/wake the backend and open API connections after `audio-start`, in parallel with recording, buffering or streaming audio meanwhile; `daemon.Backend.Start` must not block. Never make the CLI wait in the handshake.
- `golangci-lint run ./...` must pass (`.golangci.yml`, project-specific).

## Memories

`memories/` holds only working habits for agents, one fact per file (frontmatter: `name`, `description`, `metadata.type`; body with **Why:** / **How to apply:**; link with `[[name]]`). Project knowledge goes into the documents above, not into memories.
`~/.claude/projects/-home-ronmi-sync-data-play-rtfs-voice-input/memory` is a symlink to it. Keep `memories/MEMORY.md` and the index below in sync when adding or removing a memory. Read the relevant ones before working.

- [Secret exposure reporting](secret-exposure-reporting.md) — filter config.yaml by whole key lines; report any leaked secret immediately
- [CI action versions](ci-action-versions.md) — look up the latest major of each Forgejo action; runner supports node24

## Working rules

- Commit only when the user asks.
- Record the purpose and the premise behind each decision in `INTENT.md`; when a premise changes, re-check every decision resting on it in the same change. A choice with no recorded purpose is not a requirement: ask before building on it. (Details: `doc-management` skill.)

## Language

This project is used only by the user (and Claude), so it overrides the global language preference:
- Traditional Chinese (Taiwan): user-facing documents (`INTENT.md`, future `README.tw.md`, reports), code comments, commit messages, and any user-visible text.
- American English: identifiers, this CLAUDE.md, and memory files (`memories/`), which are for Claude.
