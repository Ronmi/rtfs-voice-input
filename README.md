# rtfs-voice-input — voice input for rtfs

> **Work in progress.** Usable day to day, but under active development. The config file and the
> daemon protocol will change without notice, and the details of VAD (detecting the end of speech) are
> not settled yet. Nothing here is stable.

Speech-to-text for rtfs, the author's QuickShell desktop shell for
niri. rtfs owns the hotkey, the on-screen display and where the text goes; this project owns recording,
the recognition backends and post-processing. It is coupled to rtfs on purpose and has no abstractions
for other shells, hotkey systems or output methods.

## Important

- **As-is, no support.** A personal project, largely written with an AI assistant and tuned to the
  author's habits, hardware (CPU-only laptop) and language (Taiwanese Mandarin mixed with English).
  Take it, fork it, change it. Issues and pull requests may or may not get a response.
- **No warranty.** MIT license, see [LICENSE](LICENSE).
- **No package repository.** The author's deb is built for the author's own machine. Build it yourself
  (below), or have an AI agent repackage it in whatever form suits your system.
- **Documentation is in Traditional Chinese.** Only this README is in English.
- **What you say may leave your machine.** The Gemini backends send audio to Google; the Home Assistant
  backend sends it to your Home Assistant, which may pass it on to a cloud engine. wyoming-faster-whisper
  runs locally.
- **Logging is off by default.** When turned on (`log: true` in the config), every recording and its
  transcript is kept on disk (`~/.local/share/rtfs-voice-input/log/`) and never deleted automatically.

## How it works

```
rtfs ──(rtfs-voice-input listen: stdin commands, JSON lines on stdout)──▶ CLI
CLI  ──(Wyoming protocol subset over TCP, 127.0.0.1:10300)──▶ one backend daemon (systemd user unit)
daemon ──▶ the actual speech recognizer (Home Assistant, Gemini, faster-whisper / Qwen3-ASR, …)
```

- One Go binary: the CLI (`listen`, `transcribe`, `status`) and the Go daemons (`daemon ha`,
  `daemon gemini`, `daemon gemini-live`).
- Every backend has a systemd user unit in `dist/systemd/`; all bind the same address, none is enabled
  by default. Install what a backend needs, then enable exactly one.
- Post-processing (e.g. Simplified → Traditional Chinese through the `opencc` command) is a configurable
  list of steps; by default nothing is done.

## Build

Needs Go (the version in `go.mod`) and PipeWire (`pw-record`) at runtime.

```sh
go build -o rtfs-voice-input ./cmd/rtfs-voice-input
# or a Debian package (needs debhelper):
dpkg-buildpackage -us -uc -b
```

## For AI agents

If you are adapting this for someone other than the author, read [AGENTS.md](AGENTS.md) (same file as
`CLAUDE.md`) first, starting with "For forks". Then:

| Path | What |
|---|---|
| `INTENT.md` | Why things are the way they are: goals, decisions and their premises (Chinese). |
| `docs/rtfs-interface.md` | The contract rtfs codes against (`listen`/`status`). |
| `docs/daemon-protocol.md` | The contract a backend daemon implements. |
| `docs/backends/` | Installing and configuring each backend. |
| `docs/postprocess.md` | Post-processing config. |
| `docs/log.md` | Log config and format (recordings and transcripts, off by default). |
| `docs/research/`, `docs/benchmarks.md` | Facts and measurements from November 2026: useful, but dated. |

Trust the code when the documents disagree with it.
