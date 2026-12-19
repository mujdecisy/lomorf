package ast

import "github.com/mujdecisy/lomorf/internal/lexer"

type Node interface {
	Position() lexer.Position
}

type Stmt interface {
	Node
	stmtNode()
}

type Expr interface {
	Node
	exprNode()
}

type Module struct {
	Filename string
	Stmts    []Stmt
}

// TypeExpr represents a syntactic type annotation like `str`, `list[Task]`, `models.Asset`, or `Asset | None`.
type TypeExpr struct {
	Pos       lexer.Position
	Qualifier string // optional module qualifier for `mod.ClassName`
	Name      string
	Args      []*TypeExpr
	Union     []*TypeExpr // non-empty for union types like `A | B`
}

func (t *TypeExpr) Position() lexer.Position { return t.Pos }

// --- Statements ---

type ImportItem struct {
	Pos   lexer.Position
	Name  string
	Alias string // empty if no `as` alias
}

type ImportStmt struct {
	Pos          lexer.Position
	Module       string       // for `from mod import ...`; empty for bare `import a, b` or `from . import a`
	RelativeDots int          // number of leading dots in `from .mod import ...`
	Items        []ImportItem // imported module names (for `import`) or symbol names (for `from ... import`)
	IsFrom       bool
}

func (s *ImportStmt) Position() lexer.Position { return s.Pos }
func (s *ImportStmt) stmtNode()                {}

type Directive struct {
	Pos     lexer.Position
	Payload string
}

type MisplacedDirectiveStmt struct {
	Pos     lexer.Position
	Payload string
}

func (s *MisplacedDirectiveStmt) Position() lexer.Position { return s.Pos }
func (s *MisplacedDirectiveStmt) stmtNode()                {}

type FieldDecl struct {
	Pos        lexer.Position
	Name       string
	Type       *TypeExpr
	Default    Expr // optional
	Directives []Directive
}

func (f *FieldDecl) Position() lexer.Position { return f.Pos }

type ClassDecl struct {
	Pos                 lexer.Position
	Name                string
	Bases               []string
	Fields              []*FieldDecl
	Methods             []*FuncDecl
	Directives          []Directive
	MisplacedDirectives []Directive
}

func (s *ClassDecl) Position() lexer.Position { return s.Pos }
func (s *ClassDecl) stmtNode()                {}

type Param struct {
	Pos     lexer.Position
	Name    string
	Type    *TypeExpr
	Default Expr // optional
	VarArgs bool // *args
	KwArgs  bool // **kwargs
}

func (p *Param) Position() lexer.Position { return p.Pos }

type FuncDecl struct {
	Pos        lexer.Position
	Name       string
	Params     []*Param
	ReturnType *TypeExpr
	Body       []Stmt
	Decorators []Expr
	IsAsync    bool
}

func (s *FuncDecl) Position() lexer.Position { return s.Pos }
func (s *FuncDecl) stmtNode()                {}

type AssignStmt struct {
	Pos    lexer.Position
	Target Expr      // IdentExpr, IndexExpr, or AttrExpr
	Type   *TypeExpr // optional type annotation
	Op     string    // "=", "+=", "-=", "*=", "/="
	Value  Expr
}

func (s *AssignStmt) Position() lexer.Position { return s.Pos }
func (s *AssignStmt) stmtNode()                {}

type ElifBranch struct {
	Pos  lexer.Position
	Cond Expr
	Body []Stmt
}

type IfStmt struct {
	Pos   lexer.Position
	Cond  Expr
	Body  []Stmt
	Elifs []*ElifBranch
	Else  []Stmt
}

func (s *IfStmt) Position() lexer.Position { return s.Pos }
func (s *IfStmt) stmtNode()                {}

type ForStmt struct {
	Pos    lexer.Position
	Target string
	Iter   Expr
	Body   []Stmt
}

func (s *ForStmt) Position() lexer.Position { return s.Pos }
func (s *ForStmt) stmtNode()                {}

type WhileStmt struct {
	Pos  lexer.Position
	Cond Expr
	Body []Stmt
}

func (s *WhileStmt) Position() lexer.Position { return s.Pos }
func (s *WhileStmt) stmtNode()                {}

type ReturnStmt struct {
	Pos   lexer.Position
	Value Expr // nil for bare `return`
}

func (s *ReturnStmt) Position() lexer.Position { return s.Pos }
func (s *ReturnStmt) stmtNode()                {}

type BreakStmt struct {
	Pos lexer.Position
}

func (s *BreakStmt) Position() lexer.Position { return s.Pos }
func (s *BreakStmt) stmtNode()                {}

type ContinueStmt struct {
	Pos lexer.Position
}

func (s *ContinueStmt) Position() lexer.Position { return s.Pos }
func (s *ContinueStmt) stmtNode()                {}

type PassStmt struct {
	Pos lexer.Position
}

func (s *PassStmt) Position() lexer.Position { return s.Pos }
func (s *PassStmt) stmtNode()                {}

type ExprStmt struct {
	Pos  lexer.Position
	Expr Expr
}

func (s *ExprStmt) Position() lexer.Position { return s.Pos }
func (s *ExprStmt) stmtNode()                {}

// UnsupportedStmt preserves unsupported Python syntax (try/with/global/del/etc.)
// so the checker can report rich, structured validation errors for all of them.
type UnsupportedStmt struct {
	Pos     lexer.Position
	Keyword string
	Detail  string
}

func (s *UnsupportedStmt) Position() lexer.Position { return s.Pos }
func (s *UnsupportedStmt) stmtNode()                {}

// --- Expressions ---

type IdentExpr struct {
	Pos  lexer.Position
	Name string
}

func (e *IdentExpr) Position() lexer.Position { return e.Pos }
func (e *IdentExpr) exprNode()                {}

type IntLit struct {
	Pos   lexer.Position
	Value string
}

func (e *IntLit) Position() lexer.Position { return e.Pos }
func (e *IntLit) exprNode()                {}

type FloatLit struct {
	Pos   lexer.Position
	Value string
}

func (e *FloatLit) Position() lexer.Position { return e.Pos }
func (e *FloatLit) exprNode()                {}

type ImagLit struct {
	Pos   lexer.Position
	Value string
}

func (e *ImagLit) Position() lexer.Position { return e.Pos }
func (e *ImagLit) exprNode()                {}

type StringLit struct {
	Pos   lexer.Position
	Value string
}

func (e *StringLit) Position() lexer.Position { return e.Pos }
func (e *StringLit) exprNode()                {}

type BoolLit struct {
	Pos   lexer.Position
	Value bool
}

func (e *BoolLit) Position() lexer.Position { return e.Pos }
func (e *BoolLit) exprNode()                {}

type NoneLit struct {
	Pos lexer.Position
}

func (e *NoneLit) Position() lexer.Position { return e.Pos }
func (e *NoneLit) exprNode()                {}

type ListLit struct {
	Pos      lexer.Position
	Elements []Expr
}

func (e *ListLit) Position() lexer.Position { return e.Pos }
func (e *ListLit) exprNode()                {}

type TupleLit struct {
	Pos      lexer.Position
	Elements []Expr
}

func (e *TupleLit) Position() lexer.Position { return e.Pos }
func (e *TupleLit) exprNode()                {}

type SetLit struct {
	Pos      lexer.Position
	Elements []Expr
}

func (e *SetLit) Position() lexer.Position { return e.Pos }
func (e *SetLit) exprNode()                {}

type DictEntry struct {
	Key   Expr
	Value Expr
}

type DictLit struct {
	Pos     lexer.Position
	Entries []DictEntry
}

func (e *DictLit) Position() lexer.Position { return e.Pos }
func (e *DictLit) exprNode()                {}

type UnaryExpr struct {
	Pos     lexer.Position
	Op      string // "not", "-", "+"
	Operand Expr
}

func (e *UnaryExpr) Position() lexer.Position { return e.Pos }
func (e *UnaryExpr) exprNode()                {}

type BinaryExpr struct {
	Pos   lexer.Position
	Op    string // "+", "-", "*", "/", "//", "%", "**", "==", "!=", "<", "<=", ">", ">=", "and", "or", "in", "not in", "is", "is not"
	Left  Expr
	Right Expr
}

func (e *BinaryExpr) Position() lexer.Position { return e.Pos }
func (e *BinaryExpr) exprNode()                {}

type AttrExpr struct {
	Pos    lexer.Position
	Object Expr
	Attr   string
}

func (e *AttrExpr) Position() lexer.Position { return e.Pos }
func (e *AttrExpr) exprNode()                {}

type IndexExpr struct {
	Pos    lexer.Position
	Object Expr
	Index  Expr
}

func (e *IndexExpr) Position() lexer.Position { return e.Pos }
func (e *IndexExpr) exprNode()                {}

type SliceExpr struct {
	Pos    lexer.Position
	Object Expr
	Start  Expr // optional
	Stop   Expr // optional
	Step   Expr // optional
}

func (e *SliceExpr) Position() lexer.Position { return e.Pos }
func (e *SliceExpr) exprNode()                {}

type TernaryExpr struct {
	Pos   lexer.Position
	Then  Expr
	Cond  Expr
	Else  Expr
}

func (e *TernaryExpr) Position() lexer.Position { return e.Pos }
func (e *TernaryExpr) exprNode()                {}

type ListCompExpr struct {
	Pos    lexer.Position
	Elem   Expr
	Target string
	Iter   Expr
	Cond   Expr // optional `if ...`
}

func (e *ListCompExpr) Position() lexer.Position { return e.Pos }
func (e *ListCompExpr) exprNode()                {}

type KeywordArg struct {
	Pos   lexer.Position
	Name  string
	Value Expr
}

type CallExpr struct {
	Pos    lexer.Position
	Callee Expr
	Args   []Expr
	KwArgs []KeywordArg
}

func (e *CallExpr) Position() lexer.Position { return e.Pos }
func (e *CallExpr) exprNode()                {}
