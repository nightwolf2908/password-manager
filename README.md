# TermVault

TermVault is a local password manager for the Linux terminal, written in Go with tcell. Unlock the vault with your master passphrase and use the keyboard to create, view, edit, and delete entries. Each entry can hold a username, password, URL, and notes. Passwords and notes stay hidden until you choose to show them.

https://github.com/user-attachments/assets/f2174249-28d2-4b6e-9b6b-aa133685a64c

## Getting started

With Go 1.26 or later, run these commands from the project root.

```sh
go build -o pass .
./pass
```

The first time you start it, create and confirm a master passphrase of at least 12 characters. Several randomly chosen words work best. Use that passphrase to open the vault from then on. **If you forget it, the entries cannot be recovered.**

To save your first password, press **n** and fill in the fields you need. Use **Tab** to move between them and, in the password field, **Ctrl+G** to generate one. Save with **Ctrl+S**.

## Controls

| Screen | Key | Action |
| --- | --- | --- |
| List | **↑** / **↓** | Select an entry |
| List | **Enter** | Open the selected entry |
| List | **/** | Search by name, username, or URL, ignoring case and accents |
| List | **n** / **q** | Create an entry / quit |
| List | **i** | Import a CSV from Chrome |
| List | **c** | Change the master passphrase |
| List and details | **l** | Lock the vault |
| Details | **c** / **u** | Copy the password / username |
| Details | **s** | Show or hide the password and notes |
| Details | **e** / **d** | Edit / ask to delete the entry |
| Details | **Esc** | Return to the list |
| Editor | **Tab** / **Shift+Tab** | Next / previous field |
| Editor | **Ctrl+S** / **Esc** | Save / cancel |
| Editor, password | **Ctrl+R** | Show or hide the password |
| Editor, password | **Ctrl+G** | Generate a random password |
| Editor, generated password | **↑** / **↓** | Change the length (8 to 64) and generate another |
| Delete confirmation | **y** / **Esc** | Delete / cancel |

## Automatic lock

After 5 minutes without a key press, TermVault locks and asks for the master passphrase again. Unsaved changes are discarded.

## Clipboard

A copied username or password is cleared from the clipboard after 30 seconds or when you quit TermVault, unless you have copied something else since.

TermVault uses `wl-clipboard` on Wayland and `xclip` on X11. If they are not installed, it asks the terminal to do the copying (OSC 52). Not every terminal supports this, and in that case clearing does not check whether you copied something else.

## Storage and backups

TermVault encrypts entries with AES-256-GCM. It derives the encryption key from the master passphrase using Argon2id with a random salt, 256 MiB of memory, 3 iterations, and 4 threads.

By default, the encrypted file is stored at `~/.local/share/termvault/vault.bin`. If `XDG_DATA_HOME` is an absolute path, it is stored at `$XDG_DATA_HOME/termvault/vault.bin`.

**To make a backup**, close the application and copy `vault.bin`. To open the copy you will need the master passphrase in use when you made it: changing it later does not affect earlier backups.

### Vaults from earlier versions

TermVault was previously called Bóveda. On startup, it moves the old `boveda` data directory to `termvault` if the new one does not exist.

Older vaults are converted to the current format when opened. Single-line values become passwords, and multi-line values become notes. Older versions of the application cannot open the new format.

If your vault had a PIN, enter it as the master passphrase and then change it from the list with **c**. If it opened automatically, you will be asked to create a master passphrase and your entries will be kept. For backups in that older format, keep `vault.bin` and `vault.key` together.

## Importing passwords from Chrome

1. In Chrome, open `chrome://password-manager/settings` and export your passwords to a CSV file.
2. In the TermVault list, press **i**, type the path to the file, and press **Enter**.
3. Delete the CSV: it contains all your passwords unencrypted.

Existing entries are not modified, and rows identical to a saved entry are skipped. If a site has several accounts, the username is added to the name. If the file has errors, nothing is imported.

## Importing notes

After unlocking, TermVault looks for the first available document in this order.

1. `~/Documentos/DatosPersonales.txt`
2. `~/Documentos/DatosPersonales/Datos personales.txt`

It saves the content in the notes of an entry called **Personal data**, keeps the line breaks, and adds a suffix if the name is taken. The import happens only once, and the original text file stays where it is.

## Tests

```sh
go test ./...
```

The suite covers the vault and the terminal interface. GitHub Actions runs it on Linux, except when only the README changes.
