package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yuuzanameu/tql/internal/source"
)

// writerPool is the pool the user's own queries run on.
func (c *Client) writerPool() (*pgxpool.Pool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writer == nil {
		p, err := pgxpool.NewWithConfig(context.Background(), c.wcfg)
		if err != nil {
			return nil, err
		}
		c.writer = p
	}
	return c.writer, nil
}

// Run sends text to the server exactly as typed (the simple protocol, so several
// statements separated by semicolons are allowed) and returns the last result that has
// columns, with at most maxRows of its rows. Nothing is wrapped in a transaction by
// tql; note that the server runs a multi-statement string as one implicit transaction,
// so a failing statement rolls the others of that string back. Writes are allowed: this
// is not the read-only connection the rest of the program uses.
func (c *Client) Run(ctx context.Context, text string, maxRows int) (source.QueryResult, error) {
	pool, err := c.writerPool()
	if err != nil {
		return source.QueryResult{}, tidy(err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return source.QueryResult{}, tidy(err)
	}
	defer conn.Release()

	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	start := time.Now()
	mrr := conn.Conn().PgConn().Exec(rctx, text)

	var out source.QueryResult
	truncated := false
	for mrr.NextResult() {
		rr := mrr.ResultReader()
		fds := rr.FieldDescriptions()
		cols := make([]source.Column, len(fds))
		kinds := make([]uint32, len(fds))
		for i, fd := range fds {
			cols[i] = source.Column{Name: fd.Name, Label: typeLabel(fd.DataTypeOID), Kind: kindOf(fd.DataTypeOID), Flags: source.Nullable | source.Sortable}
			kinds[i] = fd.DataTypeOID
		}
		var rows [][]source.Value
		for len(cols) > 0 && rr.NextRow() {
			if len(rows) >= maxRows {
				truncated = true
				cancel() // stop the server sending the rest
				break
			}
			vals := rr.Values()
			row := make([]source.Value, len(vals))
			for i, v := range vals {
				row[i] = value(kinds[i], v)
			}
			rows = append(rows, row)
		}
		tag, _ := rr.Close()
		out.Tag = tag.String()
		if len(cols) > 0 {
			out.Columns, out.Rows = cols, rows
		}
		if truncated {
			break
		}
	}
	err = mrr.Close()
	if truncated && (err == nil || errors.Is(err, context.Canceled) || errors.Is(rctx.Err(), context.Canceled)) {
		err = nil
	}
	if err != nil {
		return source.QueryResult{}, queryErr(err)
	}
	out.Truncated = truncated
	out.Elapsed = time.Since(start)
	return out, nil
}

// queryErr is a server error as one line, with the position when it has one.
func queryErr(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		msg := pe.Severity + ": " + pe.Message
		if pe.Position > 0 {
			msg += " (at character " + itoa(int(pe.Position)) + ")"
		}
		return errors.New(msg)
	}
	return tidy(err)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// value turns a text-format cell into a value; json is kept decoded for the viewer.
func value(oid uint32, b []byte) source.Value {
	if b == nil {
		return source.Value{Null: true}
	}
	switch {
	case oid == 114 || oid == 3802:
		return jsonCell(string(b))
	case oid == 16: // the wire format of a boolean is t / f; everywhere else it reads true / false
		if string(b) == "t" {
			return source.Value{Text: "true"}
		}
		return source.Value{Text: "false"}
	}
	return source.Value{Text: string(b)}
}

func kindOf(oid uint32) source.Kind {
	switch oid {
	case 16:
		return source.KindBool
	case 20, 21, 23, 26, 700, 701, 790, 1700:
		return source.KindNumber
	case 114, 3802:
		return source.KindJSON
	case 1082, 1083, 1114, 1184, 1186, 1266:
		return source.KindTime
	}
	return source.KindText
}

var typeLabels = map[uint32]string{
	16: "bool", 17: "bytea", 20: "int8", 21: "int2", 23: "int4", 25: "text", 26: "oid", 114: "json", 700: "float4", 701: "float8",
	790: "money", 1042: "char", 1043: "varchar", 1082: "date", 1083: "time", 1114: "timestamp", 1184: "timestamptz", 1186: "interval",
	1266: "timetz", 1700: "numeric", 2950: "uuid", 3802: "jsonb",
}

func typeLabel(oid uint32) string { return typeLabels[oid] }
