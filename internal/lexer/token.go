package lexer

import "fmt"

type TokenType int

const (
	TokenEOF TokenType = iota
	TokenNewline
	TokenIndent
	TokenDedent

	// Identifiers & Literals
	TokenIdent
	TokenInt
	TokenFloat
	TokenImag
	TokenString

	// Keywords
	TokenClass
	TokenDef
	TokenIf
	TokenElif
	TokenElse
	TokenFor
	TokenIn
	TokenWhile
	TokenReturn
	TokenAnd
	TokenOr
	TokenNot
	TokenTrue
	TokenFalse
	TokenNone
	TokenPass
	TokenBreak
	TokenContinue
	TokenImport
	TokenFrom
	TokenAs
	TokenIs
	TokenLambda
	TokenTry
	TokenExcept
	TokenFinally
	TokenRaise
	TokenWith
	TokenYield
	TokenAsync
	TokenAwait
	TokenGlobal
	TokenNonlocal
	TokenDel
	TokenAssert

	// Operators & Delimiters
	TokenPlus        // +
	TokenMinus       // -
	TokenStar        // *
	TokenSlash       // /
	TokenDoubleSlash // //
	TokenPercent     // %
	TokenDoubleStar  // **
	TokenEq          // ==
	TokenNotEq       // !=
	TokenLt          // <
	TokenLtEq        // <=
	TokenGt          // >
	TokenGtEq        // >=
	TokenAssign      // =
	TokenPlusEq      // +=
	TokenMinusEq     // -=
	TokenStarEq      // *=
	TokenSlashEq     // /=
	TokenArrow       // ->
	TokenColon       // :
	TokenComma       // ,
	TokenDot         // .
	TokenLParen      // (
	TokenRParen      // )
	TokenLBracket    // [
	TokenRBracket    // ]
	TokenLBrace      // {
	TokenRBrace      // }
	TokenAt          // @
	TokenPipe        // |
	TokenDirective   // # lomorf:bind ...
)

var keywords = map[string]TokenType{
	"class":    TokenClass,
	"def":      TokenDef,
	"if":       TokenIf,
	"elif":     TokenElif,
	"else":     TokenElse,
	"for":      TokenFor,
	"in":       TokenIn,
	"while":    TokenWhile,
	"return":   TokenReturn,
	"and":      TokenAnd,
	"or":       TokenOr,
	"not":      TokenNot,
	"True":     TokenTrue,
	"False":    TokenFalse,
	"None":     TokenNone,
	"pass":     TokenPass,
	"break":    TokenBreak,
	"continue": TokenContinue,
	"import":   TokenImport,
	"from":     TokenFrom,
	"as":       TokenAs,
	"is":       TokenIs,
	"lambda":   TokenLambda,
	"try":      TokenTry,
	"except":   TokenExcept,
	"finally":  TokenFinally,
	"raise":    TokenRaise,
	"with":     TokenWith,
	"yield":    TokenYield,
	"async":    TokenAsync,
	"await":    TokenAwait,
	"global":   TokenGlobal,
	"nonlocal": TokenNonlocal,
	"del":      TokenDel,
	"assert":   TokenAssert,
}

type Position struct {
	Line   int
	Column int
}

func (p Position) String() string {
	return fmt.Sprintf("%d:%d", p.Line, p.Column)
}

type Token struct {
	Type    TokenType
	Literal string
	Pos     Position
}

func (t Token) String() string {
	return fmt.Sprintf("%s(%q)@%s", t.Type.String(), t.Literal, t.Pos.String())
}

func (tt TokenType) String() string {
	switch tt {
	case TokenEOF:
		return "EOF"
	case TokenNewline:
		return "NEWLINE"
	case TokenIndent:
		return "INDENT"
	case TokenDedent:
		return "DEDENT"
	case TokenIdent:
		return "IDENT"
	case TokenInt:
		return "INT"
	case TokenFloat:
		return "FLOAT"
	case TokenImag:
		return "IMAG"
	case TokenString:
		return "STRING"
	case TokenClass:
		return "class"
	case TokenDef:
		return "def"
	case TokenIf:
		return "if"
	case TokenElif:
		return "elif"
	case TokenElse:
		return "else"
	case TokenFor:
		return "for"
	case TokenIn:
		return "in"
	case TokenWhile:
		return "while"
	case TokenReturn:
		return "return"
	case TokenAnd:
		return "and"
	case TokenOr:
		return "or"
	case TokenNot:
		return "not"
	case TokenTrue:
		return "True"
	case TokenFalse:
		return "False"
	case TokenNone:
		return "None"
	case TokenPass:
		return "pass"
	case TokenBreak:
		return "break"
	case TokenContinue:
		return "continue"
	case TokenImport:
		return "import"
	case TokenFrom:
		return "from"
	case TokenAs:
		return "as"
	case TokenIs:
		return "is"
	case TokenLambda:
		return "lambda"
	case TokenTry:
		return "try"
	case TokenExcept:
		return "except"
	case TokenFinally:
		return "finally"
	case TokenRaise:
		return "raise"
	case TokenWith:
		return "with"
	case TokenYield:
		return "yield"
	case TokenAsync:
		return "async"
	case TokenAwait:
		return "await"
	case TokenGlobal:
		return "global"
	case TokenNonlocal:
		return "nonlocal"
	case TokenDel:
		return "del"
	case TokenAssert:
		return "assert"
	case TokenPlus:
		return "+"
	case TokenMinus:
		return "-"
	case TokenStar:
		return "*"
	case TokenSlash:
		return "/"
	case TokenDoubleSlash:
		return "//"
	case TokenPercent:
		return "%"
	case TokenDoubleStar:
		return "**"
	case TokenEq:
		return "=="
	case TokenNotEq:
		return "!="
	case TokenLt:
		return "<"
	case TokenLtEq:
		return "<="
	case TokenGt:
		return ">"
	case TokenGtEq:
		return ">="
	case TokenAssign:
		return "="
	case TokenPlusEq:
		return "+="
	case TokenMinusEq:
		return "-="
	case TokenStarEq:
		return "*="
	case TokenSlashEq:
		return "/="
	case TokenArrow:
		return "->"
	case TokenColon:
		return ":"
	case TokenComma:
		return ","
	case TokenDot:
		return "."
	case TokenLParen:
		return "("
	case TokenRParen:
		return ")"
	case TokenLBracket:
		return "["
	case TokenRBracket:
		return "]"
	case TokenLBrace:
		return "{"
	case TokenRBrace:
		return "}"
	case TokenAt:
		return "@"
	case TokenPipe:
		return "|"
	case TokenDirective:
		return "DIRECTIVE"
	default:
		return fmt.Sprintf("TOKEN(%d)", int(tt))
	}
}
