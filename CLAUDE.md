# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

Bóveda is a local terminal password manager for Linux, written in Go (1.24+) with tcell. The README, UI text, error messages, and test failure messages are in Spanish; code comments and identifiers are in English.

## Commands

```sh
go build -o pass .          # build (/pass is gitignored)
go test ./...               # all tests; this is all CI runs
go test ./internal/vault -run TestLegacyMigration   # a single test
go vet ./...
```

`./pass` opens the real vault at `~/.local/share/boveda` and may import personal documents from `~/Documentos`. For manual runs, isolate both:

```sh
HOME=$(mktemp -d) XDG_DATA_HOME= ./pass
```

## Architecture

- `main.go` resolves the data directory (`XDG_DATA_HOME` is used only if absolute), opens the vault, and picks the initial page from `NeedsSetup()`.
- `ui.go` is the whole interface: a `terminalUI` state machine over the `page` enum.
- `clipboard.go` copies and clears secrets through `wl-clipboard`, `xclip`, or OSC 52 as a fallback.
- `internal/vault` holds all crypto and persistence, with no UI dependency.

### Vault

- **File format:** `vault.bin` is header (8 bytes) + salt (16) + nonce (12) + AES-256-GCM ciphertext of the JSON `contents`. The header and salt are authenticated as additional data. The key comes from PBKDF2-HMAC-SHA256 with 600,000 rounds.
- **Three versions must remain readable**, and `save()` always writes the newest:
  - `BOVEDA01`: passphrase-protected, but the JSON is a bare entries map. Migrated in `Unlock`.
  - `BOVEDA02`: no passphrase and no salt; the key is in a sibling `vault.key`. Counts as "needs setup" and is migrated in `Setup`, which keeps the entries.
  - `BOVEDA03`: current.
- **Passphrase rules** (`ValidPassphrase`) apply only when setting one. `Unlock` must not enforce them, because older vaults use short numeric PINs.
- **Mutations** (`Put`, `Delete`, `ImportDocument`, `ChangePassphrase`) change memory, call `save()`, and roll memory back if it fails. `save()` re-encrypts everything with a new nonce, then writes a synced temp file and renames it. Files are capped at 16 MiB.
- **Lifecycle:** `Open` takes an exclusive `flock` on `session.lock`, so only one process can use a vault. `Lock` wipes the key and entries but keeps the file lock; `Close` releases both.
- **Document import** runs after each unlock or setup but succeeds only once: the `Imported` flag is saved in the same write as the imported entry. The source file is never modified.

### UI

- `loop` draws, polls an event, and passes it to `key`, which returns `true` to quit. `submit` handles Enter on the text-input pages.
- A new text-input page must be added to `typing()`, `submit()`, `drawPrompt()`, and the prompt case in `draw()`. Input is masked on every page except `entryName`.
- The create and confirm pages serve both first setup and passphrase changes; `changing` tells them apart. Esc quits in the first case and returns home in the second.
- Other goroutines (clipboard timer, signals) must post a `tcell.EventInterrupt` instead of touching UI state. `loop` clears the clipboard on exit.
- Pasted text bypasses `key`: control characters, including newlines, are dropped, so a paste cannot submit a form.
- Draw text through `line()`, which clips by grapheme cluster and display width. Don't measure text with `len`.
- Secrets are cleared when no longer needed: use `resetInput()` for the input buffer and reset `revealed` when leaving the detail page.

### Tests

UI tests drive `terminalUI` directly, either by setting `input` and calling `submit()`/`key()` without a screen, or by drawing to `tcell.NewSimulationScreen`. Vaults go in `t.TempDir()`. Use a fake `clipboard` so tests never touch the real one. Each setup, unlock, or verify runs the full PBKDF2, so tests that do many of them are slow.
