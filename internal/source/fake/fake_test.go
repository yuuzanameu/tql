package fake

import (
	"context"
	"testing"

	"github.com/yuuzanameu/tql/internal/source"
)

func TestSortByID(t *testing.T) {
	s := New(1000)
	ctx := context.Background()
	asc, _ := s.Fetch(ctx, source.Query{Limit: 3, Sort: []source.SortKey{{Column: "id"}}})
	desc, _ := s.Fetch(ctx, source.Query{Limit: 3, Sort: []source.SortKey{{Column: "id", Desc: true}}})
	if asc.Rows[0][0].Text != "1" || desc.Rows[0][0].Text != "1000" || desc.Rows[2][0].Text != "998" {
		t.Errorf("asc %v desc %v", asc.Rows[0][0], desc.Rows[0][0])
	}
	deep, _ := s.Fetch(ctx, source.Query{Limit: 2, Offset: 998, Sort: []source.SortKey{{Column: "id", Desc: true}}})
	if len(deep.Rows) != 2 || deep.Rows[1][0].Text != "1" {
		t.Errorf("end of the descending order: %v", deep.Rows)
	}
	for _, bad := range [][]source.SortKey{{{Column: "name"}}, {{Column: "id"}, {Column: "name"}}} {
		if _, err := s.Fetch(ctx, source.Query{Limit: 1, Sort: bad}); err == nil {
			t.Errorf("%v should be rejected", bad)
		}
	}
}

func TestMetadataAndNulls(t *testing.T) {
	s := New(100)
	sch, _ := s.Schema(context.Background())
	id := sch.Columns[0]
	if id.Flags&source.PrimaryKey == 0 || id.Flags&source.Sortable == 0 || id.Label != "int64" || id.Kind != source.KindNumber {
		t.Errorf("id column %+v", id)
	}
	if sch.Columns[3].Flags&source.Reference == 0 || sch.Columns[3].Ref == "" {
		t.Errorf("city should be a foreign key: %+v", sch.Columns[3])
	}
	p, _ := s.Fetch(context.Background(), source.Query{Limit: 15})
	nulls := 0
	for i, r := range p.Rows {
		if r[5].Null != (i%7 == 0) {
			t.Errorf("row %d notes null=%v", i, r[5].Null)
		}
		if r[5].Null {
			nulls++
		}
	}
	if nulls != 3 {
		t.Errorf("nulls %d", nulls)
	}
}
