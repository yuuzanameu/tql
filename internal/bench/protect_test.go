package bench

import "testing"

func TestDestructive(t *testing.T) {
	for sql, want := range map[string]string{
		"select * from users":     "",
		"DELETE FROM users":       "DELETE",
		"select 1; drop table x":  "DROP",
		"Update users set a = 1":  "UPDATE",
		"truncate x":              "TRUNCATE",
		"alter table x add y int": "ALTER",
		"with d as (delete from x returning *) select * from d": "DELETE",
		"select 'drop table' as s":                              "",
		`select "delete" from t`:                                "",
		"-- drop it\nselect 1":                                  "",
		"/* delete */ select 1":                                 "",
		"select 'it''s', 1 -- update":                           "",
		`select E'a\'; drop' as s`:                              "",
		"select * from t for update":                            "",
		"create table a (b int references c on delete cascade)": "",
		"select deleted_at, updated from t":                     "",
		"do $$ begin delete from x; end $$":                     "DELETE",
		"insert into t values (1)":                              "",
		"select 'unclosed":                                      "",
	} {
		if got := destructive(sql); got != want {
			t.Errorf("%q: %q, want %q", sql, got, want)
		}
	}
}
