# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

TermVault is a local terminal password manager for Linux, written in Go (1.26+) with tcell. Everything in the repository is in English, including UI text and error messages.

## Commands

```sh
go build -o pass .          # build (/pass is gitignored)
go test ./...               # all tests; this is all CI runs
go test ./internal/vault -run TestLegacyMigration   # a single test
go vet ./...
```

`./pass` opens the real vault at `~/.local/share/termvault` and may import personal documents from `~/Documentos`. For manual runs, isolate both:

```sh
HOME=$(mktemp -d) XDG_DATA_HOME= ./pass
```

## Architecture

- `main.go` resolves the data directory (`XDG_DATA_HOME` is used only if absolute), moves data from the old `boveda` directory if needed, opens the vault, and picks the initial page from `NeedsSetup()`.
- `ui.go` is the whole interface: a `terminalUI` state machine over the `page` enum.
- `form.go` is the entry editor, and `field.go` the text buffer and line wrapping shared by all inputs.
- `clipboard.go` copies and clears secrets through `wl-clipboard`, `xclip`, or OSC 52 as a fallback.
- `internal/vault` holds all crypto and persistence, with no UI dependency.

### Vault

- **File format:** `vault.bin` is header (8 bytes) + salt (16) + nonce (12) + AES-256-GCM ciphertext of the JSON `contents`. The header and salt are authenticated as additional data. The key comes from Argon2id. Its parameters are constants tied to the header, so changing them requires a new format version.
- **Four versions must remain readable**, and `save()` always writes the newest. The `BOVEDA` headers come from the original project name and must never be renamed, or existing vaults stop opening:
  - `BOVEDA01`: passphrase-protected, but the JSON is a bare entries map. Migrated in `Unlock`.
  - `BOVEDA02`: no passphrase and no salt; the key is in a sibling `vault.key`. Counts as "needs setup" and is migrated in `Setup`, which keeps the entries.
  - `BOVEDA03`: PBKDF2 with 600,000 rounds, and plain string values. Migrated in `Unlock`.
  - `BOVEDA04`: current, with `Entry` values. When migrating, `oldContents.upgrade` turns multi-line values into notes and the rest into passwords.
- **Passphrase rules** (`ValidPassphrase`) apply only when setting one. `Unlock` must not enforce them, because older vaults use short numeric PINs.
- **Mutations** of entries go through `change`, which edits a copy of the map and keeps it only if `save()` succeeds. `Put(old, name, entry)` creates, edits, and renames, and never overwrites another entry. `save()` re-encrypts everything with a new nonce, then writes a synced temp file and renames it. Files are capped at 16 MiB.
- **CSV import** is one `change`, so it is all or nothing. It skips rows identical to a stored entry and never modifies existing ones.
- **Lifecycle:** `Open` takes an exclusive `flock` on `session.lock`, so only one process can use a vault. `Lock` wipes the key and entries but keeps the file lock; `Close` releases both.
- **Document import** runs after each unlock or setup but succeeds only once: the `Imported` flag is saved in the same write as the imported entry. The source file is never modified.

### UI

- `loop` draws, polls an event, and passes it to `key`, which returns `true` to quit. `submit` handles Enter on the text-input pages.
- A new single-input page must be added to `typing()`, `submit()`, `drawPrompt()`, and the prompt case in `draw()`. Input is masked on every page except `importCSV`. The entry form (`editEntry`) handles its own keys in `formKey`.
- The create and confirm pages serve both first setup and passphrase changes; `changing` tells them apart. Esc quits while the vault is locked and returns home otherwise.
- Auto-lock: `loop` checks `idle()` on every event, before handling it, and a ticker in `main.go` wakes it. New state holding secrets must be wiped in `lock()`.
- Other goroutines (clipboard timer, idle ticker, signals) must post a `tcell.EventInterrupt` instead of touching UI state. `loop` clears the clipboard on exit.
- Pasted text goes to `paste`, not `key`, so it cannot trigger shortcuts or submit. Only the notes field keeps line breaks and tabs.
- Draw text through `line()`, which clips by grapheme cluster and display width. Don't measure text with `len`.
- Secrets are cleared when no longer needed: use `field.reset()` for buffers and reset `revealed` when leaving the detail page.

### Tests

UI tests drive `terminalUI` directly, either by calling `input.set()` and `submit()`/`key()` without a screen, or by drawing to `tcell.NewSimulationScreen`. Vaults go in `t.TempDir()`. Use a fake `clipboard` so tests never touch the real one. Each setup, unlock, or verify runs the full key derivation, so tests that do many of them are slow.
