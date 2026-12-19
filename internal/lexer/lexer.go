package lexer

import (
	"fmt"
	"strings"
	"unicode"
)

type LexError struct {
	Pos     Position
	Message string
}

func (e *LexError) Error() string {
	return fmt.Sprintf("lex error at %s: %s", e.Pos.String(), e.Message)
}

type Lexer struct {
	src         []rune
	pos         int
	line        int
	col         int
	indentStack []int
	parenDepth  int
	atLineStart bool
	hasTokensOn bool
	tokens      []Token
}

func Tokenize(input string) ([]Token, error) {
	// Normalize CRLF and CR to LF
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	l := &Lexer{
		src:         []rune(normalized),
		line:        1,
		col:         1,
		indentStack: []int{0},
		atLineStart: true,
	}
	if err := l.run(); err != nil {
		return nil, err
	}
	return l.tokens, nil
}

func (l *Lexer) peek() rune {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *Lexer) peekAt(offset int) rune {
	idx := l.pos + offset
	if idx < 0 || idx >= len(l.src) {
		return 0
	}
	return l.src[idx]
}

func (l *Lexer) advance() rune {
	if l.pos >= len(l.src) {
		return 0
	}
	ch := l.src[l.pos]
	l.pos++
	if ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return ch
}

func (l *Lexer) emit(tt TokenType, lit string, pos Position) {
	l.tokens = append(l.tokens, Token{Type: tt, Literal: lit, Pos: pos})
}

func (l *Lexer) run() error {
	for l.pos < len(l.src) {
		if l.atLineStart && l.parenDepth == 0 {
			if err := l.handleIndentation(); err != nil {
				return err
			}
			if l.pos >= len(l.src) {
				break
			}
		}

		ch := l.peek()
		pos := Position{Line: l.line, Column: l.col}

		// Spaces/tabs inside a line
		if ch == ' ' || ch == '\t' {
			l.advance()
			continue
		}

		// Comments are stripped (except # lomorf:bind directives at parenDepth 0)
		if ch == '#' {
			if l.parenDepth == 0 && l.isDirectiveComment() {
				payload := l.readDirective()
				l.emit(TokenDirective, payload, pos)
				l.hasTokensOn = true
				continue
			}
			for l.pos < len(l.src) && l.peek() != '\n' {
				l.advance()
			}
			continue
		}

		// Line continuation backslash
		if ch == '\\' && l.peekAt(1) == '\n' {
			l.advance()
			l.advance()
			continue
		}

		// Newline
		if ch == '\n' {
			l.advance()
			if l.parenDepth == 0 {
				if l.hasTokensOn {
					l.emit(TokenNewline, "\n", pos)
				}
				l.atLineStart = true
				l.hasTokensOn = false
			}
			continue
		}

		// String literals
		if ch == '"' || ch == '\'' {
			lit, err := l.readString()
			if err != nil {
				return err
			}
			l.emit(TokenString, lit, pos)
			l.hasTokensOn = true
			continue
		}

		// Numbers
		if unicode.IsDigit(ch) {
			tt, lit, err := l.readNumber()
			if err != nil {
				return err
			}
			l.emit(tt, lit, pos)
			l.hasTokensOn = true
			continue
		}

		// Identifiers & keywords
		if ch == '_' || unicode.IsLetter(ch) {
			lit := l.readIdent()
			if kw, ok := keywords[lit]; ok {
				l.emit(kw, lit, pos)
			} else {
				l.emit(TokenIdent, lit, pos)
			}
			l.hasTokensOn = true
			continue
		}

		// Operators & delimiters
		if err := l.readOperatorOrDelimiter(pos); err != nil {
			return err
		}
		l.hasTokensOn = true
	}

	eofPos := Position{Line: l.line, Column: l.col}
	if l.parenDepth != 0 {
		return &LexError{Pos: eofPos, Message: "unclosed parenthesis, bracket, or brace"}
	}

	if l.hasTokensOn {
		l.emit(TokenNewline, "\n", eofPos)
	}
	for len(l.indentStack) > 1 {
		l.indentStack = l.indentStack[:len(l.indentStack)-1]
		l.emit(TokenDedent, "", eofPos)
	}
	l.emit(TokenEOF, "", eofPos)
	return nil
}

func (l *Lexer) handleIndentation() error {
	for l.pos < len(l.src) {
		startPos := Position{Line: l.line, Column: l.col}
		spaces := 0
		hasSpaces := false
		hasTabs := false

		for l.pos < len(l.src) {
			ch := l.peek()
			if ch == ' ' {
				hasSpaces = true
				spaces++
				l.advance()
			} else if ch == '\t' {
				hasTabs = true
				spaces += 4
				l.advance()
			} else {
				break
			}
		}

		// Skip empty or comment-only lines
		if l.pos >= len(l.src) {
			l.atLineStart = false
			return nil
		}
		if l.peek() == '#' && !l.isDirectiveComment() {
			for l.pos < len(l.src) && l.peek() != '\n' {
				l.advance()
			}
		}
		if l.peek() == '\n' {
			l.advance()
			continue
		}

		if hasSpaces && hasTabs {
			return &LexError{Pos: startPos, Message: "inconsistent use of tabs and spaces in indentation"}
		}

		l.atLineStart = false
		currentIndent := l.indentStack[len(l.indentStack)-1]
		if spaces > currentIndent {
			l.indentStack = append(l.indentStack, spaces)
			l.emit(TokenIndent, "", startPos)
		} else if spaces < currentIndent {
			for len(l.indentStack) > 1 && l.indentStack[len(l.indentStack)-1] > spaces {
				l.indentStack = l.indentStack[:len(l.indentStack)-1]
				l.emit(TokenDedent, "", startPos)
			}
			if l.indentStack[len(l.indentStack)-1] != spaces {
				return &LexError{Pos: startPos, Message: "unindent does not match any outer indentation level"}
			}
		}
		return nil
	}
	return nil
}

func (l *Lexer) isDirectiveComment() bool {
	if l.peek() != '#' {
		return false
	}
	i := l.pos + 1
	for i < len(l.src) && (l.src[i] == ' ' || l.src[i] == '\t') {
		i++
	}
	const prefix = "lomorf:bind"
	prefixRunes := []rune(prefix)
	if i+len(prefixRunes) > len(l.src) {
		return false
	}
	for j, r := range prefixRunes {
		if l.src[i+j] != r {
			return false
		}
	}
	after := i + len(prefixRunes)
	if after == len(l.src) {
		return true
	}
	next := l.src[after]
	return next == '\n' || next == ' ' || next == '\t'
}

func (l *Lexer) readDirective() string {
	var b strings.Builder
	for l.pos < len(l.src) && l.peek() != '\n' {
		b.WriteRune(l.advance())
	}
	raw := b.String()
	raw = strings.TrimPrefix(raw, "#")
	raw = strings.TrimLeft(raw, " \t")
	raw = strings.TrimPrefix(raw, "lomorf:bind")
	return strings.TrimSpace(raw)
}

func (l *Lexer) readString() (string, error) {
	startPos := Position{Line: l.line, Column: l.col}
	quote := l.advance()

	// Check for triple-quoted string
	triple := false
	if l.peek() == quote && l.peekAt(1) == quote {
		l.advance()
		l.advance()
		triple = true
	}

	var b strings.Builder
	for l.pos < len(l.src) {
		ch := l.advance()
		if ch == '\\' {
			if l.pos >= len(l.src) {
				return "", &LexError{Pos: startPos, Message: "unterminated string escape"}
			}
			esc := l.advance()
			switch esc {
			case 'n':
				b.WriteRune('\n')
			case 't':
				b.WriteRune('\t')
			case 'r':
				b.WriteRune('\r')
			case '\\':
				b.WriteRune('\\')
			case '"':
				b.WriteRune('"')
			case '\'':
				b.WriteRune('\'')
			default:
				b.WriteRune('\\')
				b.WriteRune(esc)
			}
			continue
		}

		if triple {
			if ch == quote && l.peek() == quote && l.peekAt(1) == quote {
				l.advance()
				l.advance()
				return b.String(), nil
			}
		} else {
			if ch == '\n' {
				return "", &LexError{Pos: startPos, Message: "unterminated string literal"}
			}
			if ch == quote {
				return b.String(), nil
			}
		}
		b.WriteRune(ch)
	}
	return "", &LexError{Pos: startPos, Message: "unterminated string literal"}
}

func (l *Lexer) readNumber() (TokenType, string, error) {
	var b strings.Builder
	isFloat := false
	for l.pos < len(l.src) {
		ch := l.peek()
		if unicode.IsDigit(ch) {
			b.WriteRune(l.advance())
		} else if ch == '_' && unicode.IsDigit(l.peekAt(1)) {
			l.advance()
		} else if ch == '.' && !isFloat && unicode.IsDigit(l.peekAt(1)) {
			isFloat = true
			b.WriteRune(l.advance())
		} else {
			break
		}
	}
	if l.peek() == 'j' || l.peek() == 'J' {
		l.advance()
		return TokenImag, b.String(), nil
	}
	if isFloat {
		return TokenFloat, b.String(), nil
	}
	return TokenInt, b.String(), nil
}

func (l *Lexer) readIdent() string {
	var b strings.Builder
	for l.pos < len(l.src) {
		ch := l.peek()
		if ch == '_' || unicode.IsLetter(ch) || unicode.IsDigit(ch) {
			b.WriteRune(l.advance())
		} else {
			break
		}
	}
	return b.String()
}

func (l *Lexer) readOperatorOrDelimiter(pos Position) error {
	ch := l.advance()
	next := l.peek()

	switch ch {
	case '+':
		if next == '=' {
			l.advance()
			l.emit(TokenPlusEq, "+=", pos)
		} else {
			l.emit(TokenPlus, "+", pos)
		}
	case '-':
		if next == '>' {
			l.advance()
			l.emit(TokenArrow, "->", pos)
		} else if next == '=' {
			l.advance()
			l.emit(TokenMinusEq, "-=", pos)
		} else {
			l.emit(TokenMinus, "-", pos)
		}
	case '*':
		if next == '*' {
			l.advance()
			l.emit(TokenDoubleStar, "**", pos)
		} else if next == '=' {
			l.advance()
			l.emit(TokenStarEq, "*=", pos)
		} else {
			l.emit(TokenStar, "*", pos)
		}
	case '/':
		if next == '/' {
			l.advance()
			l.emit(TokenDoubleSlash, "//", pos)
		} else if next == '=' {
			l.advance()
			l.emit(TokenSlashEq, "/=", pos)
		} else {
			l.emit(TokenSlash, "/", pos)
		}
	case '%':
		l.emit(TokenPercent, "%", pos)
	case '=':
		if next == '=' {
			l.advance()
			l.emit(TokenEq, "==", pos)
		} else {
			l.emit(TokenAssign, "=", pos)
		}
	case '!':
		if next == '=' {
			l.advance()
			l.emit(TokenNotEq, "!=", pos)
		} else {
			return &LexError{Pos: pos, Message: "unexpected character '!' (use 'not' in Python)"}
		}
	case '<':
		if next == '=' {
			l.advance()
			l.emit(TokenLtEq, "<=", pos)
		} else {
			l.emit(TokenLt, "<", pos)
		}
	case '>':
		if next == '=' {
			l.advance()
			l.emit(TokenGtEq, ">=", pos)
		} else {
			l.emit(TokenGt, ">", pos)
		}
	case ':':
		l.emit(TokenColon, ":", pos)
	case ',':
		l.emit(TokenComma, ",", pos)
	case '.':
		l.emit(TokenDot, ".", pos)
	case '@':
		l.emit(TokenAt, "@", pos)
	case '|':
		l.emit(TokenPipe, "|", pos)
	case '(':
		l.parenDepth++
		l.emit(TokenLParen, "(", pos)
	case ')':
		if l.parenDepth == 0 {
			return &LexError{Pos: pos, Message: "unmatched ')'"}
		}
		l.parenDepth--
		l.emit(TokenRParen, ")", pos)
	case '[':
		l.parenDepth++
		l.emit(TokenLBracket, "[", pos)
	case ']':
		if l.parenDepth == 0 {
			return &LexError{Pos: pos, Message: "unmatched ']'"}
		}
		l.parenDepth--
		l.emit(TokenRBracket, "]", pos)
	case '{':
		l.parenDepth++
		l.emit(TokenLBrace, "{", pos)
	case '}':
		if l.parenDepth == 0 {
			return &LexError{Pos: pos, Message: "unmatched '}'"}
		}
		l.parenDepth--
		l.emit(TokenRBrace, "}", pos)
	default:
		return &LexError{Pos: pos, Message: fmt.Sprintf("unexpected character %q", ch)}
	}
	return nil
}
