# tql

A terminal data browser: CSV and JSON files, Typesense, and Postgres with a
query editor.

```
tql                      # home: your saved connections
tql data.json more.csv   # each file in a workbench of its own
tql -h
```

## Download

Get the archive for your system from the
[latest release](https://github.com/yuuzanameu/tql/releases/latest):

| System | File ends in |
|---|---|
| Windows (most PCs) | `windows_amd64.zip` |
| Windows on ARM | `windows_arm64.zip` |
| Mac with Apple silicon | `darwin_arm64.tar.gz` |
| Mac with an Intel chip | `darwin_amd64.tar.gz` |
| Linux (most PCs) | `linux_amd64.tar.gz` |
| Linux on ARM | `linux_arm64.tar.gz` |

Unpack it and run `tql` (`tql.exe` on Windows) from a terminal. Move it into a
folder on your `PATH` to run it from anywhere.

The programs are not code-signed, so your system may warn you the first time:

- **Windows:** if "Windows protected your PC" appears, choose "More info", then
  "Run anyway".
- **macOS:** remove the download mark in the folder you unpacked it in:
  `xattr -d com.apple.quarantine tql`

### Checking a download

With `checksums.txt` from the same release beside the archive, this says whether
the file arrived intact:

```
sha256sum -c --ignore-missing checksums.txt       # Linux
shasum -a 256 -c --ignore-missing checksums.txt   # macOS
```

On Windows, compare the result of `Get-FileHash .\<file>` with its line in
`checksums.txt`.

To check that a file was built by this repository's release workflow, use the
[GitHub CLI](https://cli.github.com):

```
gh attestation verify <file> --repo yuuzanameu/tql
```

## Build from source

You need [Git](https://git-scm.com) and [Go](https://go.dev/dl/) 1.26 or newer.

```
# Windows (then open a new terminal)
winget install Git.Git GoLang.Go

# macOS, with Homebrew
brew install git go

# Arch Linux
sudo pacman -S git go
```

Other Linux distributions often ship an older Go; take it from
[go.dev](https://go.dev/dl/) instead.

Then, on any of them:

```
git clone https://github.com/yuuzanameu/tql.git
cd tql
go build ./cmd/tql
```

This leaves a single program in the folder, `tql` (`tql.exe` on Windows). Check
it, and open the sample file:

```
./tql -version
./tql testdata/example.json
```

In PowerShell, type `.\tql.exe` in place of `./tql`. To run `tql` from anywhere,
move the program into a folder on your `PATH`. To update, `git pull` and build
again.

Optional: [sqlfluff](https://sqlfluff.com) formats queries (`space f`, `ctrl+s`), and
on Linux `wl-clipboard` or `xclip` lets the query editor paste what you copied
elsewhere.

## Settings

Everything you configure is in plain files you can edit by hand:

```
~/.config/tql/
├── config.toml              # applies everywhere: [keys.*], [format]
└── workspaces/
    ├── default/
    │   └── workspace.toml   # this workspace's connections
    └── production/
        └── workspace.toml
```

On Windows the folder is `%AppData%\tql`. `$XDG_CONFIG_HOME/tql` wins everywhere
if that is set. Where `~/.config/tql` appears below, it means this folder.

On macOS, turn on "Option as Meta" in your terminal for the `alt` keys. Queries
run with `ctrl+enter`, or `f5` in terminals that cannot tell it from `enter`.

## Workspaces

tql starts in the workspace you were last in (kept in `~/.local/state/tql/`).

A workspace is a named set of connections, and it is just a folder. Its name is
the workspace's name. The current one is named at the bottom of the sidebar; click
it (or `ctrl+k`) to switch, make one, or delete one with its `×`. Rename the folder
to rename it. Besides `[[connection]]` tables a
`workspace.toml` can say:

```toml
colour = "red"      # marks the workspace on screen
protected = true    # ask before a query that changes or removes data
```

## Saved queries

In a query editor `ctrl+s` formats and saves. Queries are plain `.sql` files in a
pool, and each workspace uses one pool, chosen on its first save:

```
~/.config/tql/queries/
└── default/
    ├── daily signups.sql
    └── temp.sql
```

`queries = "default"` in a `workspace.toml` names the pool; workspaces that name
the same one share it. Find them under `Queries` at the top of the sidebar, or
with `ctrl+l`; in the list `r` renames and `dd` deletes. Closing a tab drops unsaved changes without asking (the tab shows
`●` while it has some). Saved queries can contain whatever you typed, passwords
included, so look before you publish your config.

Press `?` in the app for the keys and the mouse.

## Licence

[MIT](LICENSE)
