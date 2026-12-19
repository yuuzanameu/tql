# tql

A terminal data browser: CSV and JSON files, Typesense, and Postgres with a
query editor.

```
tql                      # home: your saved connections
tql data.json more.csv   # each file in a workbench of its own
tql -h
```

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

## Credit

The way tql is organised, one open connection per workbench, stacked in a rail
and switched between, is inspired by [TablePlus](https://tableplus.com). tql is
not a copy of it and is not affiliated with it.

## Licence

[MIT](LICENSE)
