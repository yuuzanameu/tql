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

(`$XDG_CONFIG_HOME/tql` if that is set.)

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

Press `?` in the app for the keys and the mouse.

## Credit

The way tql is organised, one open connection per workbench, stacked in a rail
and switched between, is inspired by [TablePlus](https://tableplus.com). tql is
not a copy of it and is not affiliated with it.
