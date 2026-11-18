package table

// Rows returns the number of rows in the table.
func (m *Data) Rows() int {
	return len(m.rows)
}

// Columns returns the number of columns in the table.
func (m *Data) Columns() int {
	return m.columns
}
