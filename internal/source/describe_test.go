package source

import (
	"context"
	"errors"
	"testing"
)

type plain struct {
	sch Schema
	err error
}

func (p plain) Schema(context.Context) (Schema, error)   { return p.sch, p.err }
func (plain) Fetch(context.Context, Query) (Page, error) { return Page{}, nil }
func (plain) Caps() Caps                                 { return Caps{} }

type rich struct{ plain }

func (rich) Describe(context.Context) (Structure, error) {
	return Structure{Sections: []Section{{Name: "Columns", Columns: []string{"X"}}}}, nil
}

func TestDescribeUsesTheSourcesOwnWordsOrDerivesColumnsFromItsSchema(t *testing.T) {
	st, err := Describe(context.Background(), rich{})
	if err != nil || st.Sections[0].Columns[0] != "X" {
		t.Errorf("a Describer speaks for itself: %+v %v", st, err)
	}
	src := plain{sch: Schema{Columns: []Column{
		{Name: "id", Label: "int64", Kind: KindNumber, Flags: PrimaryKey},
		{Name: "note", Kind: KindText, Flags: Nullable},
		{Name: "blob"},
	}}}
	st, err = Describe(context.Background(), src)
	if err != nil || len(st.Sections) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	rows := st.Sections[0].Rows
	if rows[0][1].Text != "int64" || rows[0][3].Text != "✓" || rows[0][2].Text != "" {
		t.Errorf("a label wins; a primary key is marked: %+v", rows[0])
	}
	if rows[1][1].Text != "text" || rows[1][2].Text != "✓" || rows[2][1].Text != "" {
		t.Errorf("no label: the kind's name; no kind: nothing: %+v %+v", rows[1], rows[2])
	}
	if _, err := Describe(context.Background(), plain{err: errors.New("boom")}); err == nil {
		t.Error("an error from the schema is returned")
	}
}
