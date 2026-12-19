package checker

import (
	"fmt"
	"strings"

	"github.com/mujdecisy/lomorf/internal/lexer"
)

type ErrorCode string

const (
	ErrNoImports            ErrorCode = "NO_IMPORTS"
	ErrCircularImport       ErrorCode = "CIRCULAR_IMPORT"
	ErrForbiddenBuiltin     ErrorCode = "FORBIDDEN_BUILTIN"
	ErrUnsupportedConstruct ErrorCode = "UNSUPPORTED_CONSTRUCT"
	ErrMissingTypeAnnot     ErrorCode = "MISSING_TYPE_ANNOTATION"
	ErrUnknownType          ErrorCode = "UNKNOWN_TYPE"
	ErrInvalidTypeArgs      ErrorCode = "INVALID_TYPE_ARGS"
	ErrUnhashableType       ErrorCode = "UNHASHABLE_TYPE"
	ErrDuplicateDecl        ErrorCode = "DUPLICATE_DECLARATION"
	ErrUndefinedSymbol      ErrorCode = "UNDEFINED_SYMBOL"
	ErrUnknownField         ErrorCode = "UNKNOWN_FIELD"
	ErrUnknownMethod        ErrorCode = "UNKNOWN_METHOD"
	ErrTypeMismatch         ErrorCode = "TYPE_MISMATCH"
	ErrTypeReassignment     ErrorCode = "TYPE_REASSIGNMENT"
	ErrMissingReturn        ErrorCode = "MISSING_RETURN"
	ErrInvalidControlFlow   ErrorCode = "INVALID_CONTROL_FLOW"
	ErrInvalidCall          ErrorCode = "INVALID_CALL"
	ErrInvalidBinding       ErrorCode = "INVALID_BINDING"
)

type Diagnostic struct {
	File    string
	Pos     lexer.Position
	Code    ErrorCode
	Message string
}

func (d Diagnostic) String() string {
	loc := d.Pos.String()
	if d.File != "" {
		loc = fmt.Sprintf("%s:%s", d.File, loc)
	}
	return fmt.Sprintf("%s: [%s] %s", loc, d.Code, d.Message)
}

type ValidationError struct {
	Diagnostics []Diagnostic
}

func (e *ValidationError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "transpilation checks failed with %d error(s):\n", len(e.Diagnostics))
	for _, d := range e.Diagnostics {
		b.WriteString("  - ")
		b.WriteString(d.String())
		b.WriteByte('\n')
	}
	return b.String()
}
