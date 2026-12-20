# tql

A terminal data browser: CSV and JSON files, Typesense, and Postgres with a
query editor.

```
tql                      # home: your saved connections
tql data.json more.csv   # each file in a workbench of its own
tql -h or tql -help      # for help
```

https://github.com/user-attachments/assets/b55ab65e-75d3-4d4c-80e9-7f80a534bd78

- **Query editor:** SQL syntax highlighting, formatting and basic Vim motions.
- **JSON viewer:** explore any row as a foldable tree, inspired by the tool fx.
- **Saved queries:** kept as plain `.sql` files.

## Install

### Linux

```
curl -fsSL https://raw.githubusercontent.com/yuuzanameu/tql/main/install.sh | sh
```

### macOS

```
curl -fsSL https://raw.githubusercontent.com/yuuzanameu/tql/main/install.sh | sh
```

### Windows

In PowerShell:

```
irm https://raw.githubusercontent.com/yuuzanameu/tql/main/install.ps1 | iex
```

Run the same command again to update.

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

## Why?

Need tool for quick browsing + querying db, tool exist but some feature pay and also tool heavy (Electron/Tauri both ram-hogging). 
Existing terminal tool exist but look ugly so make lightweight nice-looking terminal tool sitting next to my neovim in a diff tab. Result = tql.

## Licence

[MIT](LICENSE)
