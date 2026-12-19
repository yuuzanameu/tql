# tql

A terminal data browser: CSV and JSON files, Typesense, and Postgres with a
query editor.

```
tql                      # home: your saved connections
tql data.json more.csv   # each file in a workbench of its own
tql -h
```

Saved connections live in `$XDG_CONFIG_HOME/tql/config.toml`
(`~/.config/tql/config.toml`), a plain file you can edit by hand.

Press `?` in the app for the keys and the mouse.

## Credit

The way tql is organised, one open connection per workbench, stacked in a rail
and switched between, is inspired by [TablePlus](https://tableplus.com). tql is
not a copy of it and is not affiliated with it.
