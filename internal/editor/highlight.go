package editor

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Highlighting is Chroma's lexer for the connection's dialect, with a few corrections
// where its SQL lexers are loose (a "." is not a number, a name before "(" is a
// function, true/false/null are constants). Colours come from the app's own palette.

type cat uint8

const (
	catText cat = iota
	catKeyword
	catConstant
	catString
	catQuotedIdent
	catNumber
	catComment
	catOperator
	catPunct
	catFunction
	catType
	catParam
	catCount
)

var palette = [catCount]lipgloss.Style{
	catText:        lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0")),
	catKeyword:     lipgloss.NewStyle().Foreground(lipgloss.Color("#E06C9F")),
	catConstant:    lipgloss.NewStyle().Foreground(lipgloss.Color("#C792EA")),
	catString:      lipgloss.NewStyle().Foreground(lipgloss.Color("#A3BE8C")),
	catQuotedIdent: lipgloss.NewStyle().Foreground(lipgloss.Color("#8FB8C4")),
	catNumber:      lipgloss.NewStyle().Foreground(lipgloss.Color("#E5A15B")),
	catComment:     lipgloss.NewStyle().Foreground(lipgloss.Color("#657B83")).Italic(true),
	catOperator:    lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1")),
	catPunct:       lipgloss.NewStyle().Foreground(lipgloss.Color("#7C9199")),
	catFunction:    lipgloss.NewStyle().Foreground(lipgloss.Color("#5FA8D3")),
	catType:        lipgloss.NewStyle().Foreground(lipgloss.Color("#2AA198")),
	catParam:       lipgloss.NewStyle().Foreground(lipgloss.Color("#C9A66B")),
}

// maxHighlighted is the most text that is coloured; a pasted file of megabytes stays plain
// rather than making every keystroke wait for the lexer.
const maxHighlighted = 100_000

// hlCache holds the categories of the text it was last worked out for. It is shared by
// every copy of the editor (a pointer), so drawing, which works on copies, fills it once.
type hlCache struct {
	text string
	lang string
	cats [][]cat
}

// SetLanguage chooses the lexer by Chroma name or alias ("postgresql", "sql", ...).
// An unknown name falls back to generic SQL.
func (m *Model) SetLanguage(name string) {
	m.lang = name
	m.hl = &hlCache{}
}

// categories is the colour category of every rune, by line.
func (m Model) categories() [][]cat {
	if m.hl == nil {
		return nil
	}
	text := m.Value()
	if m.hl.cats != nil && m.hl.text == text && m.hl.lang == m.lang {
		return m.hl.cats
	}
	m.hl.text, m.hl.lang = text, m.lang
	m.hl.cats = lex(text, m.lang, m.lines)
	return m.hl.cats
}

func lex(text, lang string, lines [][]rune) [][]cat {
	cats := make([][]cat, len(lines))
	for i, l := range lines {
		cats[i] = make([]cat, len(l))
	}
	if len(text) > maxHighlighted {
		return cats
	}
	lx := lexers.Get(lang)
	if lx == nil {
		lx = lexers.Get("sql")
	}
	if lx == nil {
		return cats
	}
	it, err := lx.Tokenise(nil, text)
	if err != nil {
		return cats
	}
	toks := it.Tokens()
	row, col := 0, 0
	for i, tok := range toks {
		c := categoryOf(tok, toks, i)
		for _, r := range tok.Value {
			if r == '\n' {
				row, col = row+1, 0
				continue
			}
			if row < len(cats) && col < len(cats[row]) {
				cats[row][col] = c
			}
			col++
		}
	}
	return cats
}

func categoryOf(tok chroma.Token, toks []chroma.Token, i int) cat {
	t := tok.Type
	v := tok.Value
	switch {
	case t.InCategory(chroma.Comment):
		return catComment
	case t == chroma.LiteralStringName || t == chroma.LiteralStringSymbol || t == chroma.LiteralStringBacktick:
		return catQuotedIdent // "Quoted Name" is an identifier, not a string
	case t.InSubCategory(chroma.LiteralString):
		return catString
	case t == chroma.LiteralNumberFloat && v == ".":
		return catPunct // the lexer reads the dot of u.id as part of a number
	case t.InSubCategory(chroma.LiteralNumber):
		return catNumber
	case t == chroma.Operator || t == chroma.OperatorWord:
		return catOperator
	case t == chroma.Punctuation:
		return catPunct
	case t == chroma.NameVariable || t.InSubCategory(chroma.NameVariable):
		return catParam
	case t == chroma.NameBuiltin || t == chroma.KeywordType:
		return catType
	case t.InCategory(chroma.Keyword):
		switch strings.ToLower(v) {
		case "true", "false", "null", "unknown":
			return catConstant
		case "name", "value", "status":
			// Words Chroma lists as keywords that are, in practice, column names.
			return catText
		}
		return catKeyword
	case t.InCategory(chroma.Name):
		if nextIsParen(toks, i) {
			return catFunction
		}
	}
	return catText
}

// nextIsParen reports whether the next token that is not blank is "(": a call.
func nextIsParen(toks []chroma.Token, i int) bool {
	for j := i + 1; j < len(toks); j++ {
		v := toks[j].Value
		if strings.TrimSpace(v) == "" {
			continue
		}
		return v == "("
	}
	return false
}
