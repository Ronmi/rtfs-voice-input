---
name: secret-exposure-reporting
description: How to inspect config.yaml (holds HA token / Gemini API key) without leaking secrets, and what to do if one leaks
metadata:
  type: feedback
---

`~/.config/rtfs-voice-input/config.yaml` holds `ha-token` and `gemini-api-key`. When inspecting it, filter by whole key lines (`grep -v -E '^(ha-token|gemini-api-key):'`); never `tail -c`/`head -c`, which can cut mid-line and slip part of a secret past the filter (this leaked half of the HA token once, 2026-11-27).

If a secret does get printed, tell the user right away which secret and where it appeared, so they can rotate it.

**Why:** The user accepts occasional accidents but relies on being told; they rotated the token after the report and explicitly praised reporting it.

**How to apply:** Any time a command touches a file or env that holds secrets — prefer line-based filtering, and if output shows anything secret-looking, report it in the same reply.
