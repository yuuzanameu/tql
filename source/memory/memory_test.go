package memory

import (
	"context"
	"strings"
	"testing"

	"tql/source"
)

func load(t *testing.T, csv string) *Source {
	t.Helper()
	s, err := FromCSV(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSchemaAndRows(t *testing.T) {
	s := load(t, "\xef\xbb\xbfid,name\n1,ann\n2,\"b,ob\"\n")
	sch, _ := s.Schema(context.Background())
	if len(sch.Columns) != 2 || sch.Columns[0].Name != "id" || sch.Columns[1].Name != "name" || sch.KeyCol != -1 {
		t.Fatalf("schema %+v", sch)
	}
	p, err := s.Fetch(context.Background(), source.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Rows) != 2 || p.Rows[1][1].Text != "b,ob" || p.Total != (source.Total{N: 2, Exact: true, Known: true}) {
		t.Fatalf("page %+v", p)
	}
}

func TestRaggedRowsAreNormalised(t *testing.T) {
	s := load(t, "a,b,c\n1\n1,2,3,4\n")
	p, _ := s.Fetch(context.Background(), source.Query{})
	for i, r := range p.Rows {
		if len(r) != 3 {
			t.Errorf("row %d has %d values", i, len(r))
		}
		for _, v := range r {
			if v.Null {
				t.Errorf("row %d: CSV values are never NULL", i)
			}
		}
	}
	if p.Rows[0][1].Text != "" || p.Rows[1][2].Text != "3" {
		t.Fatalf("rows %+v", p.Rows)
	}
}

func TestOffsetLimit(t *testing.T) {
	s := load(t, "n\n0\n1\n2\n3\n4\n")
	ctx := context.Background()
	cases := []struct {
		q          source.Query
		first, len int
	}{
		{source.Query{}, 0, 5},
		{source.Query{Offset: 2, Limit: 2}, 2, 2},
		{source.Query{Offset: 4, Limit: 10}, 4, 1},
		{source.Query{Offset: 99}, 5, 0},
	}
	for _, c := range cases {
		p, err := s.Fetch(ctx, c.q)
		if err != nil || p.Offset != c.first || len(p.Rows) != c.len || p.Total.N != 5 {
			t.Errorf("%+v: offset %d rows %d total %d err %v", c.q, p.Offset, len(p.Rows), p.Total.N, err)
		}
	}
}

func TestErrors(t *testing.T) {
	if _, err := FromCSV(strings.NewReader("")); err == nil {
		t.Error("empty input should fail")
	}
	s := load(t, "a\n1\n")
	if _, err := s.Fetch(context.Background(), source.Query{Sort: []source.SortKey{{Column: "a"}}}); err == nil {
		t.Error("sorting should be rejected until supported")
	}
	if _, err := s.Fetch(context.Background(), source.Query{Offset: -1}); err == nil {
		t.Error("negative offset should fail")
	}
}

func TestHeaderOnly(t *testing.T) {
	s := load(t, "a,b\n")
	p, err := s.Fetch(context.Background(), source.Query{})
	if err != nil || len(p.Rows) != 0 || p.Total.N != 0 {
		t.Fatalf("%+v %v", p, err)
	}
}
