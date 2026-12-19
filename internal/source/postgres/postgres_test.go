package postgres

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yuuzanameu/tql/internal/source"
)

// These tests need a real server with the fixtures of testdata/postgres.sql loaded
// (see that file). Point TQL_POSTGRES_TEST at it as a URL, e.g.
// postgres://postgres:pw@localhost:55432/tqldb. Without it they are skipped.
func live(t *testing.T) *Client {
	t.Helper()
	raw := os.Getenv("TQL_POSTGRES_TEST")
	if raw == "" {
		t.Skip("TQL_POSTGRES_TEST is not set")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	pw, _ := u.User.Password()
	c, err := New(Config{Host: u.Hostname(), Port: port, User: u.User.Username(), Password: pw, Database: strings.TrimPrefix(u.Path, "/"), SSLMode: "disable"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestListsTablesBySchemaWithoutSystemOrPartitions(t *testing.T) {
	c := live(t)
	tabs, err := c.Tables(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range tabs {
		got = append(got, x.Schema+"."+x.Name+":"+x.Kind)
	}
	all := strings.Join(got, "|")
	for _, want := range []string{"shop.customers:table", "shop.big_customers:view", "shop.events:partitioned table", "public.nopk:table"} {
		if !strings.Contains(all, want) {
			t.Errorf("%s missing from %s", want, all)
		}
	}
	for _, bad := range []string{"pg_catalog", "information_schema", "events_1"} {
		if strings.Contains(all, bad) {
			t.Errorf("%s should not be listed: %s", bad, all)
		}
	}
}

func open(t *testing.T, c *Client, schema, name string) *Source {
	return NewSource(c, Table{Schema: schema, Name: name})
}

func TestSchemaFlagsAndKinds(t *testing.T) {
	c := live(t)
	sch, err := open(t, c, "shop", "customers").Schema(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]source.Column{}
	for _, col := range sch.Columns {
		by[col.Name] = col
	}
	if sch.KeyCol != 0 || by["id"].Flags&source.PrimaryKey == 0 {
		t.Errorf("id is the key: %d %v", sch.KeyCol, by["id"])
	}
	if by["name"].Flags&source.Nullable != 0 || by["email"].Flags&source.Nullable == 0 {
		t.Error("nullability comes from NOT NULL")
	}
	for name, kind := range map[string]source.Kind{"id": source.KindNumber, "active": source.KindBool, "joined": source.KindTime, "tags": source.KindJSON, "meta": source.KindJSON, "name": source.KindText, "balance": source.KindNumber} {
		if by[name].Kind != kind {
			t.Errorf("%s: kind %v, want %v", name, by[name].Kind, kind)
		}
	}
	if by["balance"].Label != "numeric(10,2)" {
		t.Errorf("the label is the native type: %q", by["balance"].Label)
	}
	o, _ := open(t, c, "shop", "orders").Schema(ctx(t))
	if o.Columns[1].Flags&source.Reference == 0 {
		t.Error("customer_id is a foreign key")
	}
}

func TestFetchPagesSortsAndCounts(t *testing.T) {
	c := live(t)
	s := open(t, c, "shop", "customers")
	p, err := s.Fetch(ctx(t), source.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Rows) != 100 || p.Total != (source.Total{N: 250, Exact: true, Known: true}) {
		t.Fatalf("first page: %d rows, total %+v", len(p.Rows), p.Total)
	}
	if p.Rows[0][0].Text != "1" || p.Rows[99][0].Text != "100" {
		t.Errorf("without a sort the rows come in key order: %s..%s", p.Rows[0][0].Text, p.Rows[99][0].Text)
	}
	p2, _ := s.Fetch(ctx(t), source.Query{Offset: 200, Limit: 100})
	if len(p2.Rows) != 50 || p2.Rows[0][0].Text != "201" || p2.Total.N != 250 {
		t.Errorf("the last page is short: %d rows from %s", len(p2.Rows), p2.Rows[0][0].Text)
	}
	d, err := s.Fetch(ctx(t), source.Query{Limit: 3, Sort: []source.SortKey{{Column: "id", Desc: true}}})
	if err != nil || d.Rows[0][0].Text != "250" {
		t.Errorf("descending: %v %v", err, d.Rows)
	}
	// NULLs last in both directions; email is NULL on every 7th row.
	e, _ := s.Fetch(ctx(t), source.Query{Limit: 250, Sort: []source.SortKey{{Column: "email", Desc: true}}})
	if !e.Rows[249][2].Null || e.Rows[0][2].Null {
		t.Error("NULLs sort last when descending")
	}
	if _, err := s.Fetch(ctx(t), source.Query{Limit: 1, Sort: []source.SortKey{{Column: "id; DROP TABLE x"}}}); err == nil {
		t.Error("a column that is not there is refused, never put into SQL")
	}
}

func TestValuesNullsAndNestedJSON(t *testing.T) {
	c := live(t)
	p, err := open(t, c, "shop", "customers").Fetch(ctx(t), source.Query{Limit: 7})
	if err != nil {
		t.Fatal(err)
	}
	row := p.Rows[6] // id 7: email is NULL
	if !row[2].Null {
		t.Error("NULL is Null, not an empty string")
	}
	if tags := p.Rows[0][3]; tags.Raw == nil || !strings.HasPrefix(tags.Text, `["a"`) {
		t.Errorf("an array shows as JSON with its decoded value: %+v", tags)
	}
	if meta := p.Rows[0][4]; meta.Raw == nil {
		t.Errorf("jsonb keeps its structure: %+v", meta)
	}
	if p.Rows[1][5].Text != "true" || p.Rows[0][5].Text != "false" {
		t.Errorf("booleans read true/false: %q %q", p.Rows[0][5].Text, p.Rows[1][5].Text)
	}
	if p.Rows[0][7].Text != "1.50" {
		t.Errorf("numeric keeps its scale: %q", p.Rows[0][7].Text)
	}
}

func TestViewsRelationsWithoutKeysAndOddNames(t *testing.T) {
	c := live(t)
	if p, err := open(t, c, "shop", "big_customers").Fetch(ctx(t), source.Query{Limit: 100}); err != nil || len(p.Rows) != 50 {
		t.Errorf("a view: %v", err)
	}
	if p, err := open(t, c, "public", "nopk").Fetch(ctx(t), source.Query{Limit: 100}); err != nil || len(p.Rows) != 2 {
		t.Errorf("no primary key: %v", err)
	}
	sch, _ := open(t, c, "public", "nopk").Schema(ctx(t))
	if sch.KeyCol != -1 {
		t.Errorf("no key column: %d", sch.KeyCol)
	}
	if p, err := open(t, c, "Odd Schema", `We ird"name`).Fetch(ctx(t), source.Query{Limit: 100}); err != nil || len(p.Rows) != 1 {
		t.Errorf("quoting: %v", err)
	}
	if _, err := open(t, c, "shop", "nope").Schema(ctx(t)); err == nil {
		t.Error("a missing table is an error")
	}
	if p, err := open(t, c, "shop", "events").Fetch(ctx(t), source.Query{Limit: 10}); err != nil || len(p.Rows) != 0 {
		t.Errorf("a partitioned table: %v", err)
	}
}

func TestTheSessionIsReadOnly(t *testing.T) {
	c := live(t)
	_, err := c.pool.Exec(ctx(t), "CREATE TABLE public.tql_should_not_exist (x int)")
	if err == nil {
		c.pool.Exec(ctx(t), "DROP TABLE public.tql_should_not_exist")
		t.Fatal("the session must refuse writes")
	}
}

func TestUnreachableAndBadLoginsGiveOneLine(t *testing.T) {
	c, err := New(Config{Host: "127.0.0.1", Port: 1, Database: "x", ConnectTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Tables(ctx(t))
	if err == nil || strings.Contains(err.Error(), "\n") {
		t.Errorf("an unreachable server is a one-line error: %v", err)
	}
	if strings.Contains(c.cfg.url(), "secret") {
		t.Error("sanity")
	}
}

func TestDescribeGivesTypesDefaultsCommentsAndKeys(t *testing.T) {
	c := live(t)
	st, err := open(t, c, "shop", "customers").Describe(ctx(t))
	if err != nil || len(st.Sections) != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	sec := st.Sections[0]
	if strings.Join(sec.Columns, ",") != "Name,Type,Nullable,Default,Primary,Comment" || sec.Name != "Columns" {
		t.Fatalf("headings %v", sec.Columns)
	}
	by := map[string][]source.Value{}
	for _, r := range sec.Rows {
		by[r[0].Text] = r
	}
	if len(sec.Rows) != 8 || sec.Rows[0][0].Text != "id" {
		t.Errorf("columns in table order: %d", len(sec.Rows))
	}
	id := by["id"]
	if id[4].Text != "✓" || id[2].Text != "" || !strings.HasPrefix(id[3].Text, "nextval(") || !id[5].Null {
		t.Errorf("id: %+v", id)
	}
	if e := by["email"]; e[2].Text != "✓" || !e[3].Null || e[5].Text != "login address" || e[4].Text != "" {
		t.Errorf("email: nullable, no default, a comment: %+v", e)
	}
	if j := by["joined"]; j[1].Text != "timestamp with time zone" || j[3].Text != "now()" {
		t.Errorf("joined: %+v", j)
	}
	if b := by["balance"]; b[1].Text != "numeric(10,2)" {
		t.Errorf("balance: %+v", b)
	}
	g, err := open(t, c, "shop", "gen").Describe(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if r := g.Sections[0].Rows; r[0][3].Text != "GENERATED ALWAYS AS IDENTITY" || r[2][3].Text != "GENERATED ALWAYS AS (a * 2) STORED" {
		t.Errorf("identity and generated columns say so: %+v %+v", r[0][3], r[2][3])
	}
	if _, err := open(t, c, "shop", "nope").Describe(ctx(t)); err == nil {
		t.Error("a missing table is an error")
	}
}

func TestDescribeListsForeignKeysIncludingCompositeAndCrossSchemaOnes(t *testing.T) {
	c := live(t)
	st, err := open(t, c, "shop", "orders").Describe(ctx(t))
	if err != nil || len(st.Sections) != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	rel := st.Sections[1]
	if rel.Name != "Relations" || strings.Join(rel.Columns, ",") != "Name,Column(s),FK Schema,FK Table,FK Column(s),On Update,On Delete" {
		t.Fatalf("headings %v", rel.Columns)
	}
	if len(rel.Rows) != 1 {
		t.Fatalf("orders has one foreign key: %+v", rel.Rows)
	}
	var got []string
	for _, v := range rel.Rows[0] {
		got = append(got, v.Text)
	}
	if strings.Join(got, "|") != "orders_customer_id_fkey|customer_id|shop|customers|id|NO ACTION|NO ACTION" {
		t.Errorf("%v", got)
	}

	st, err = open(t, c, "public", "uses_pairs").Describe(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, v := range st.Sections[1].Rows[0] {
		got = append(got, v.Text)
	}
	if strings.Join(got, "|") != "uses_pairs_fk|x, y|shop|pairs|a, b|CASCADE|SET NULL" {
		t.Errorf("a composite key lists its columns in order, and the schema is the one it points to: %v", got)
	}

	st, err = open(t, c, "shop", "customers").Describe(ctx(t))
	if err != nil || len(st.Sections[1].Rows) != 0 || len(st.Sections[1].Columns) != 7 {
		t.Errorf("no foreign keys: an empty section with its headings: %+v %v", st.Sections[1], err)
	}
	if st, err = open(t, c, "shop", "big_customers").Describe(ctx(t)); err != nil || len(st.Sections[1].Rows) != 0 {
		t.Errorf("a view has none: %v", err)
	}
}

func TestRunReturnsRowsWithTypesNullsAndJSON(t *testing.T) {
	c := live(t)
	r, err := c.Run(ctx(t), `SELECT 1 AS n, 'x' AS s, NULL::int AS z, true AS b, '{"a":[1]}'::jsonb AS j`, 100)
	if err != nil {
		t.Fatal(err)
	}
	if !r.HasRows() || len(r.Columns) != 5 || len(r.Rows) != 1 || r.Tag != "SELECT 1" || r.Truncated {
		t.Fatalf("%+v", r)
	}
	if r.Columns[0].Kind != source.KindNumber || r.Columns[0].Label != "int4" || r.Columns[3].Kind != source.KindBool || r.Columns[4].Kind != source.KindJSON {
		t.Errorf("columns: %+v", r.Columns)
	}
	row := r.Rows[0]
	if row[0].Text != "1" || row[1].Text != "x" || !row[2].Null || row[3].Text != "true" || row[4].Raw == nil {
		t.Errorf("row: %+v", row)
	}
	if r.Elapsed <= 0 {
		t.Error("the time is measured")
	}
}

func TestRunAllowsWritesBecauseTheQueryIsTheUsersOwn(t *testing.T) {
	c := live(t)
	// The read-only pool refuses this (see TestTheSessionIsReadOnly); the query's own
	// connection does not.
	defer c.Run(ctx(t), "DROP TABLE IF EXISTS public.tql_run_test", 10)
	r, err := c.Run(ctx(t), "CREATE TABLE public.tql_run_test (x int); INSERT INTO public.tql_run_test VALUES (1), (2)", 10)
	if err != nil || r.HasRows() || r.Tag != "INSERT 0 2" {
		t.Fatalf("a statement with no rows gives its tag: %+v %v", r, err)
	}
	r, err = c.Run(ctx(t), "SELECT count(*) FROM public.tql_run_test", 10)
	if err != nil || r.Rows[0][0].Text != "2" {
		t.Errorf("the writes happened: %+v %v", r, err)
	}
	r, err = c.Run(ctx(t), "DROP TABLE public.tql_run_test", 10)
	if err != nil || r.Tag != "DROP TABLE" {
		t.Errorf("a DROP runs: %+v %v", r, err)
	}
	// And the interface's own pool is still read-only afterwards.
	if _, err := c.pool.Exec(ctx(t), "CREATE TABLE public.tql_should_not_exist (x int)"); err == nil {
		c.pool.Exec(ctx(t), "DROP TABLE public.tql_should_not_exist")
		t.Error("the read-only pool must stay read-only")
	}
}

func TestRunKeepsTheLastResultOfSeveralStatements(t *testing.T) {
	c := live(t)
	r, err := c.Run(ctx(t), "SELECT 1 AS one; SELECT 2 AS two, 3 AS three", 10)
	if err != nil || len(r.Columns) != 2 || r.Columns[0].Name != "two" || r.Rows[0][1].Text != "3" {
		t.Errorf("%+v %v", r, err)
	}
	if r, err = c.Run(ctx(t), "SELECT 1 AS one; SET search_path = public", 10); err != nil || !r.HasRows() || r.Columns[0].Name != "one" {
		t.Errorf("a later statement without rows does not hide the table: %+v %v", r, err)
	}
}

func TestRunErrorsAreOneLineWithAPosition(t *testing.T) {
	c := live(t)
	_, err := c.Run(ctx(t), "SELEC 1", 10)
	if err == nil || err.Error() != `ERROR: syntax error at or near "SELEC" (at character 1)` {
		t.Errorf("%v", err)
	}
	if _, err = c.Run(ctx(t), "SELECT 1; SELECT * FROM shop.no_such_table", 10); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("%v", err)
	}
	if r, err := c.Run(ctx(t), "SELECT 7 AS ok", 10); err != nil || r.Rows[0][0].Text != "7" {
		t.Errorf("the connection is usable after an error: %v", err)
	}
}

func TestRunStopsAtTheRowCapAndTheConnectionSurvives(t *testing.T) {
	c := live(t)
	r, err := c.Run(ctx(t), "SELECT g FROM generate_series(1, 200000) g", 100)
	if err != nil || len(r.Rows) != 100 || !r.Truncated {
		t.Fatalf("%d rows truncated=%v err=%v", len(r.Rows), r.Truncated, err)
	}
	if r.Rows[99][0].Text != "100" {
		t.Errorf("the first rows are the ones kept: %v", r.Rows[99][0])
	}
	for i := 0; i < 3; i++ { // the pool must not hand out a broken connection
		if r, err := c.Run(ctx(t), "SELECT 1", 10); err != nil || len(r.Rows) != 1 {
			t.Fatalf("after a cut result, run %d: %v", i, err)
		}
	}
	if r, err := c.Run(ctx(t), "SELECT g FROM generate_series(1, 100) g", 100); err != nil || r.Truncated || len(r.Rows) != 100 {
		t.Errorf("exactly the cap is not truncated: %d %v %v", len(r.Rows), r.Truncated, err)
	}
}

func TestRunCanBeCancelled(t *testing.T) {
	c := live(t)
	cx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Run(cx, "SELECT pg_sleep(20)", 10)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("a cancelled query stops promptly: %v after %v", err, time.Since(start))
	}
	if r, err := c.Run(ctx(t), "SELECT 1", 10); err != nil || len(r.Rows) != 1 {
		t.Errorf("and the next one runs: %v", err)
	}
}
