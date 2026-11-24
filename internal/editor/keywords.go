package editor

// sqlKeywords are the words offered by completion (lower case; the case of what was
// typed decides how they are inserted).
var sqlKeywords = []string{
	"add", "all", "alter", "analyze", "and", "any", "as", "asc", "between", "bigint", "boolean",
	"by", "case", "cast", "check", "column", "commit", "constraint", "copy", "count", "create",
	"cross", "current_date", "current_timestamp", "database", "date", "default", "delete", "desc",
	"distinct", "drop", "else", "end", "except", "exists", "explain", "false", "fetch", "filter",
	"first", "foreign", "from", "full", "group", "having", "ilike", "in", "index", "inner",
	"insert", "int", "integer", "intersect", "interval", "into", "is", "join", "json", "jsonb",
	"key", "last", "lateral", "left", "like", "limit", "materialized", "natural", "not", "null",
	"nulls", "numeric", "offset", "on", "or", "order", "outer", "over", "partition", "primary",
	"references", "returning", "right", "rollback", "row", "rows", "schema", "select", "serial",
	"set", "table", "text", "then", "timestamp", "timestamptz", "to", "true", "truncate", "union",
	"unique", "update", "uuid", "values", "varchar", "vacuum", "view", "when", "where", "window",
	"with",
}
