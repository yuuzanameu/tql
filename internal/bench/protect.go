package bench

import "strings"

// SetProtected makes a query editor ask before it runs something destructive.
func (t *Tab) SetProtected(on bool) {
	if t.query != nil {
		t.query.protected = on
	}
}

var destructiveWords = map[string]bool{
	"delete": true, "drop": true, "truncate": true, "update": true, "alter": true, "merge": true,
}

// destructive is the first word in a query that changes or removes what is there,
// in capitals, or "". Comments, strings and quoted names do not count. It reads
// words, not SQL: it cannot see into a function that is called, and it would
// rather ask once too often.
func destructive(sql string) string {
	prev := ""
	for i := 0; i < len(sql); {
		c := sql[i]
		switch {
		case strings.HasPrefix(sql[i:], "--"):
			if j := strings.IndexByte(sql[i:], '\n'); j >= 0 {
				i += j
			} else {
				i = len(sql)
			}
		case strings.HasPrefix(sql[i:], "/*"):
			if j := strings.Index(sql[i+2:], "*/"); j >= 0 {
				i += j + 4
			} else {
				i = len(sql)
			}
		case c == '\'' || c == '"':
			escapes := c == '\'' && prev == "e" // E'it\'s'
			for i++; i < len(sql) && sql[i] != c; i++ {
				if escapes && sql[i] == '\\' {
					i++
				}
			}
			i++ // a doubled quote simply opens the next string
			prev = ""
		case isWordByte(c):
			j := i
			for j < len(sql) && isWordByte(sql[j]) {
				j++
			}
			word := strings.ToLower(sql[i:j])
			i = j
			// SELECT ... FOR UPDATE, and ON DELETE / ON UPDATE in a foreign key.
			if destructiveWords[word] && !(word == "update" && prev == "for") && !((word == "update" || word == "delete") && prev == "on") {
				return strings.ToUpper(word)
			}
			prev = word
		default:
			i++
		}
	}
	return ""
}

func isWordByte(c byte) bool {
	return c == '_' || c >= 0x80 || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
