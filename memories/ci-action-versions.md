---
name: ci-action-versions
description: Forgejo workflows: look up the latest major of each action before writing it; the user's runner supports node24 actions
metadata:
  type: feedback
---

Before writing or copying a `uses:` line in `.forgejo/workflows/`, look up the action's latest release (e.g. `curl -sS https://api.github.com/repos/<owner>/<repo>/releases/latest`) and use that major version. Do not take versions from memory or copy them from `../rtfs`.

**Why:** The first release workflow (2026-11-29) shipped `checkout@v4`, `setup-go@v5`, `golangci-lint-action@v8` from memory and from rtfs; the user noticed they were several majors old. The user's Forgejo runner runs node24 actions (their other projects use `setup-go` v6/v7), so the newer majors are fine.

**How to apply:** Check every action when adding or editing a workflow; mention it to the user if a sibling repo's workflow lags behind (fix it in that repo's own session).
