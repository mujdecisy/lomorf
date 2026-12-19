package checker

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mujdecisy/lomorf/internal/ast"
	"github.com/mujdecisy/lomorf/internal/lexer"
)

var forbiddenBuiltins = map[string]string{
	"__import__": "dynamic imports are forbidden; no external libraries may be used",
	"eval":       "dynamic code evaluation is not allowed for static transpilation",
	"exec":       "dynamic code execution is not allowed for static transpilation",
	"compile":    "dynamic compilation is not allowed for static transpilation",
	"open":       "file I/O is not allowed in pure transpiled modules",
	"input":      "interactive stdin is not allowed in pure transpiled modules",
	"globals":    "runtime reflection is not supported for static transpilation",
	"locals":     "runtime reflection is not supported for static transpilation",
	"vars":       "runtime reflection is not supported for static transpilation",
	"dir":        "runtime reflection is not supported for static transpilation",
	"getattr":    "dynamic attribute access is not supported for static transpilation",
	"setattr":    "dynamic attribute mutation is not supported for static transpilation",
	"delattr":    "dynamic attribute deletion is not supported for static transpilation",
	"hasattr":    "dynamic attribute inspection is not supported for static transpilation",
	"type":       "runtime type inspection is not supported for static transpilation",
	"isinstance": "runtime type inspection is not supported for static transpilation",
	"issubclass": "runtime type inspection is not supported for static transpilation",
	"id":         "object memory identity is not portable across Go and TypeScript",
	"breakpoint": "debugger hooks are not allowed in transpiled code",
}

var reservedTypeNames = map[string]bool{
	"str": true, "int": true, "float": true, "complex": true, "bool": true, "None": true,
	"list": true, "set": true, "dict": true, "tuple": true,
}

var goReservedKeywords = map[string]bool{
	"break": true, "default": true, "func": true, "interface": true, "select": true,
	"case": true, "defer": true, "go": true, "map": true, "struct": true,
	"chan": true, "else": true, "goto": true, "package": true, "switch": true,
	"const": true, "fallthrough": true, "if": true, "range": true, "type": true,
	"continue": true, "for": true, "import": true, "return": true, "var": true,
}

var tsReservedKeywords = map[string]bool{
	"break": true, "case": true, "catch": true, "class": true, "const": true,
	"continue": true, "debugger": true, "default": true, "delete": true, "do": true,
	"else": true, "enum": true, "export": true, "extends": true, "false": true,
	"finally": true, "for": true, "function": true, "if": true, "import": true,
	"in": true, "instanceof": true, "new": true, "null": true, "return": true,
	"super": true, "switch": true, "this": true, "throw": true, "true": true,
	"try": true, "typeof": true, "var": true, "void": true, "while": true, "with": true,
}

type GoTypeBinding struct {
	ImportPath string // empty for same-package Go binding (`go=":Asset"`)
	TypeName   string // Go type name
	IsPointer  bool   // true for pointer binding (`go="*pkg:Asset"`)
}

type TSTypeBinding struct {
	ImportPath string // empty for ambient TS binding (`ts=":Asset"`)
	TypeName   string // TS type name
}

type FieldInfo struct {
	Name   string
	GoName string // optional override from # lomorf:bind go="..."
	TSName string // optional override from # lomorf:bind ts="..."
	Type   *Type
	Decl   *ast.FieldDecl
}

type ClassInfo struct {
	Namespace  string
	Name       string
	Fields     []*FieldInfo
	FieldIndex map[string]*FieldInfo
	Decl       *ast.ClassDecl
	GoBinding  *GoTypeBinding
	TSBinding  *TSTypeBinding
}

type ParamInfo struct {
	Name string
	Type *Type
}

type HoistedVar struct {
	Name string
	Type *Type
}

type FuncInfo struct {
	Namespace  string
	Name       string
	Params     []*ParamInfo
	ReturnType *Type
	Decl       *ast.FuncDecl
}

type SymbolRef struct {
	Namespace string
	Name      string
}

type ImportedSymbol struct {
	Module    string
	OrigName  string
	LocalName string
	IsType    bool
}

type NamespaceImport struct {
	Module string
	Alias  string
}

type CheckedModule struct {
	Module            *ast.Module
	Namespace         string                // subfolder namespace (empty for root folder files)
	Classes           map[string]*ClassInfo // local + imported classes (keyed by local name)
	LocalClasses      map[string]*ClassInfo // only classes declared in this module
	ClassOrder        []*ClassInfo          // only classes declared in this module
	Funcs             map[string]*FuncInfo  // local + imported funcs (keyed by local name)
	LocalFuncs        map[string]*FuncInfo  // only funcs declared in this module
	FuncOrder         []*FuncInfo           // only funcs declared in this module
	Globals           map[string]*Type      // local + imported globals (keyed by local name)
	LocalGlobals      map[string]*Type      // only globals declared in this module
	GlobalOrigins     map[string]SymbolRef  // global name (local or imported) -> canonical {Namespace, Name}
	Imports           []*ImportedSymbol
	Namespaces        []*NamespaceImport
	NamespaceMap      map[string]*CheckedModule // alias -> imported module / subfolder namespace
	OrigSymbolNames   map[string]string         // local alias -> original name
	SymbolRefs        map[string]SymbolRef      // local identifier -> canonical {Namespace, Name}
	ImportedTSNames   map[string]string         // local class name -> TS display name
	NamespaceExprRef  map[ast.Expr]string       // namespace.member expr -> original member name
	NamespaceExprRefs map[ast.Expr]SymbolRef    // namespace.member expr -> canonical {Namespace, Name}
	ExprTypes         map[ast.Expr]*Type
	VarDecls          map[*ast.AssignStmt]bool
	HoistedVars       map[*ast.FuncDecl][]HoistedVar
	DerefExprs        map[ast.Expr]bool
	WrapOptional      map[ast.Expr]bool
}

type scope struct {
	parent *scope
	vars   map[string]*Type
}

func newScope(parent *scope) *scope {
	return &scope{parent: parent, vars: make(map[string]*Type)}
}

func (s *scope) lookup(name string) (*Type, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if t, ok := cur.vars[name]; ok {
			return t, true
		}
	}
	return nil, false
}

type Checker struct {
	file           string
	mod            *ast.Module
	siblingModules map[string]*CheckedModule
	diags          []Diagnostic
	checked        *CheckedModule
	curFunc        *FuncInfo
	loopDepth      int
	funcVars       map[string]*Type // all vars declared inside current function (Python function scope)
	nextBlockID    int
	blockStack     []int          // active block IDs from outermost (0) to innermost
	blockOrigin    map[string]int // blockID where var was first assigned
	hoistedSet     map[string]bool
	hoistedList    []HoistedVar
	nonNullPaths   map[string]bool // narrowed optional paths (e.g. "x", "asset.parent_id")
	inNoneCheck    bool            // true while checking operand of `is None` / `is not None`
}

func (c *Checker) curBlockID() int {
	if len(c.blockStack) == 0 {
		return 0
	}
	return c.blockStack[len(c.blockStack)-1]
}

func (c *Checker) pushBlock() {
	c.nextBlockID++
	c.blockStack = append(c.blockStack, c.nextBlockID)
}

func (c *Checker) popBlock() {
	if len(c.blockStack) > 1 {
		c.blockStack = c.blockStack[:len(c.blockStack)-1]
	}
}

func (c *Checker) isBlockInScope(originID int) bool {
	for _, id := range c.blockStack {
		if id == originID {
			return true
		}
	}
	return false
}

func Check(mod *ast.Module) (*CheckedModule, error) {
	return CheckModule(mod, "", nil)
}

func CheckWithImports(mod *ast.Module, siblingModules map[string]*CheckedModule) (*CheckedModule, error) {
	return CheckModule(mod, "", siblingModules)
}

func CheckModule(mod *ast.Module, namespace string, siblingModules map[string]*CheckedModule) (*CheckedModule, error) {
	c := &Checker{
		file:           mod.Filename,
		mod:            mod,
		siblingModules: siblingModules,
		checked: &CheckedModule{
			Module:            mod,
			Namespace:         namespace,
			Classes:           make(map[string]*ClassInfo),
			LocalClasses:      make(map[string]*ClassInfo),
			Funcs:             make(map[string]*FuncInfo),
			LocalFuncs:        make(map[string]*FuncInfo),
			Globals:           make(map[string]*Type),
			LocalGlobals:      make(map[string]*Type),
			GlobalOrigins:     make(map[string]SymbolRef),
			NamespaceMap:      make(map[string]*CheckedModule),
			OrigSymbolNames:   make(map[string]string),
			SymbolRefs:        make(map[string]SymbolRef),
			ImportedTSNames:   make(map[string]string),
			NamespaceExprRef:  make(map[ast.Expr]string),
			NamespaceExprRefs: make(map[ast.Expr]SymbolRef),
			ExprTypes:         make(map[ast.Expr]*Type),
			VarDecls:          make(map[*ast.AssignStmt]bool),
			HoistedVars:       make(map[*ast.FuncDecl][]HoistedVar),
			DerefExprs:        make(map[ast.Expr]bool),
			WrapOptional:      make(map[ast.Expr]bool),
		},
	}

	c.run()
	if len(c.diags) > 0 {
		return nil, &ValidationError{Diagnostics: c.diags}
	}
	return c.checked, nil
}

func (c *Checker) addError(pos lexer.Position, code ErrorCode, format string, args ...any) {
	c.diags = append(c.diags, Diagnostic{
		File:    c.file,
		Pos:     pos,
		Code:    code,
		Message: fmt.Sprintf(format, args...),
	})
}

func (c *Checker) run() {
	// Pass 0: Process top-level imports (only sibling .py files in the same folder are allowed)
	for _, stmt := range c.mod.Stmts {
		if imp, ok := stmt.(*ast.ImportStmt); ok {
			c.checkTopLevelImport(imp)
		}
	}

	// Pass 1: Collect top-level class names & reject unsupported top-level statements
	for _, stmt := range c.mod.Stmts {
		switch s := stmt.(type) {
		case *ast.ImportStmt:
			continue
		case *ast.MisplacedDirectiveStmt:
			c.addError(s.Pos, ErrInvalidBinding, "# lomorf:bind directive can only be placed on a class declaration or class field")
		case *ast.UnsupportedStmt:
			c.addError(s.Pos, ErrUnsupportedConstruct, "%s", s.Detail)
		case *ast.ClassDecl:
			if reservedTypeNames[s.Name] {
				c.addError(s.Pos, ErrDuplicateDecl, "class name %q conflicts with built-in type", s.Name)
				continue
			}
			if _, exists := c.checked.Classes[s.Name]; exists {
				c.addError(s.Pos, ErrDuplicateDecl, "duplicate class declaration %q", s.Name)
				continue
			}
			c.checkSiblingCollision(s.Pos, s.Name)
			if len(s.Bases) > 0 {
				c.addError(s.Pos, ErrUnsupportedConstruct, "class inheritance (%v) on class %q is not supported", s.Bases, s.Name)
			}
			if len(s.Methods) > 0 {
				for _, m := range s.Methods {
					c.addError(m.Pos, ErrUnsupportedConstruct, "methods on class %q (%q) are not supported; use standalone typed functions", s.Name, m.Name)
				}
			}
			for _, md := range s.MisplacedDirectives {
				c.addError(md.Pos, ErrInvalidBinding, "# lomorf:bind directive inside class %q can only be placed on a field declaration", s.Name)
			}
			info := &ClassInfo{
				Namespace:  c.checked.Namespace,
				Name:       s.Name,
				FieldIndex: make(map[string]*FieldInfo),
				Decl:       s,
			}
			if len(s.Directives) > 0 {
				goVal, tsVal, hasGo, hasTS := c.mergeBindDirectives(s.Directives)
				if hasGo {
					gb, err := parseGoTypeBinding(goVal, s.Name)
					if err != nil {
						c.addError(s.Directives[0].Pos, ErrInvalidBinding, "invalid go binding on class %q: %v", s.Name, err)
					} else {
						info.GoBinding = gb
					}
				}
				if hasTS {
					tb, err := parseTSTypeBinding(tsVal, s.Name)
					if err != nil {
						c.addError(s.Directives[0].Pos, ErrInvalidBinding, "invalid ts binding on class %q: %v", s.Name, err)
					} else {
						info.TSBinding = tb
					}
				}
			}
			c.checked.Classes[s.Name] = info
			c.checked.LocalClasses[s.Name] = info
			c.checked.ClassOrder = append(c.checked.ClassOrder, info)
			c.checked.SymbolRefs[s.Name] = SymbolRef{Namespace: c.checked.Namespace, Name: s.Name}
		}
	}

	// Pass 2: Resolve class fields and function signatures
	for _, stmt := range c.mod.Stmts {
		switch s := stmt.(type) {
		case *ast.ClassDecl:
			info, ok := c.checked.LocalClasses[s.Name]
			if !ok {
				continue
			}
			for _, f := range s.Fields {
				if _, dup := info.FieldIndex[f.Name]; dup {
					c.addError(f.Pos, ErrDuplicateDecl, "duplicate field %q on class %q", f.Name, s.Name)
					continue
				}
				if f.Type == nil {
					c.addError(f.Pos, ErrMissingTypeAnnot, "field %q on class %q must have an explicit type annotation", f.Name, s.Name)
					continue
				}
				ft := c.resolveType(f.Type)
				if f.Default != nil {
					c.addError(f.Pos, ErrUnsupportedConstruct, "default field value on %s.%s is not supported", s.Name, f.Name)
				}
				fi := &FieldInfo{Name: f.Name, Type: ft, Decl: f}
				if len(f.Directives) > 0 {
					goVal, tsVal, hasGo, hasTS := c.mergeBindDirectives(f.Directives)
					if hasGo {
						if !isValidGoIdent(goVal) {
							c.addError(f.Directives[0].Pos, ErrInvalidBinding, "invalid go field name %q on %s.%s", goVal, s.Name, f.Name)
						} else if info.GoBinding != nil && info.GoBinding.ImportPath != "" && !isExportedGoIdent(goVal) {
							c.addError(f.Directives[0].Pos, ErrInvalidBinding, "go field name %q on externally bound %s.%s must be exported (start with an uppercase letter)", goVal, s.Name, f.Name)
						} else {
							fi.GoName = goVal
						}
					}
					if hasTS {
						if !isValidTSIdent(tsVal) {
							c.addError(f.Directives[0].Pos, ErrInvalidBinding, "invalid ts field name %q on %s.%s", tsVal, s.Name, f.Name)
						} else {
							fi.TSName = tsVal
						}
					}
				}
				info.Fields = append(info.Fields, fi)
				info.FieldIndex[f.Name] = fi
			}
		case *ast.FuncDecl:
			if len(s.Decorators) > 0 {
				c.addError(s.Pos, ErrUnsupportedConstruct, "decorators on function %q are not supported", s.Name)
			}
			if s.IsAsync {
				c.addError(s.Pos, ErrUnsupportedConstruct, "async function %q is not supported", s.Name)
			}
			if _, exists := c.checked.Funcs[s.Name]; exists {
				c.addError(s.Pos, ErrDuplicateDecl, "duplicate function declaration %q", s.Name)
				continue
			}
			if _, exists := c.checked.Classes[s.Name]; exists {
				c.addError(s.Pos, ErrDuplicateDecl, "function name %q conflicts with class name", s.Name)
				continue
			}
			c.checkSiblingCollision(s.Pos, s.Name)
			fnInfo := &FuncInfo{Namespace: c.checked.Namespace, Name: s.Name, Decl: s}
			seenParams := make(map[string]bool)
			for _, p := range s.Params {
				if p.VarArgs || p.KwArgs {
					c.addError(p.Pos, ErrUnsupportedConstruct, "variadic parameter %q in function %q is not supported", p.Name, s.Name)
					continue
				}
				if p.Default != nil {
					c.addError(p.Pos, ErrUnsupportedConstruct, "default parameter value on %q in function %q is not supported", p.Name, s.Name)
				}
				if seenParams[p.Name] {
					c.addError(p.Pos, ErrDuplicateDecl, "duplicate parameter %q in function %q", p.Name, s.Name)
					continue
				}
				seenParams[p.Name] = true
				if p.Type == nil {
					c.addError(p.Pos, ErrMissingTypeAnnot, "parameter %q of function %q must have an explicit type annotation", p.Name, s.Name)
					fnInfo.Params = append(fnInfo.Params, &ParamInfo{Name: p.Name, Type: TypeUnknown})
					continue
				}
				pt := c.resolveType(p.Type)
				fnInfo.Params = append(fnInfo.Params, &ParamInfo{Name: p.Name, Type: pt})
			}
			if s.ReturnType == nil {
				c.addError(s.Pos, ErrMissingTypeAnnot, "function %q must have an explicit return type annotation (-> Type)", s.Name)
				fnInfo.ReturnType = TypeUnknown
			} else {
				fnInfo.ReturnType = c.resolveType(s.ReturnType)
			}
			c.checked.Funcs[s.Name] = fnInfo
			c.checked.LocalFuncs[s.Name] = fnInfo
			c.checked.FuncOrder = append(c.checked.FuncOrder, fnInfo)
			c.checked.SymbolRefs[s.Name] = SymbolRef{Namespace: c.checked.Namespace, Name: s.Name}
		}
	}

	// Pass 3: Check top-level assignments/statements and function bodies
	globalScope := newScope(nil)
	for name, t := range c.checked.Globals {
		globalScope.vars[name] = t
	}
	for _, stmt := range c.mod.Stmts {
		switch s := stmt.(type) {
		case *ast.ImportStmt, *ast.MisplacedDirectiveStmt, *ast.UnsupportedStmt, *ast.ClassDecl, *ast.FuncDecl, *ast.PassStmt:
			continue
		case *ast.AssignStmt:
			c.checkTopLevelAssign(s, globalScope)
		case *ast.ReturnStmt:
			c.addError(s.Pos, ErrInvalidControlFlow, "return statement is not allowed at module top level")
		case *ast.BreakStmt, *ast.ContinueStmt:
			c.addError(s.Position(), ErrInvalidControlFlow, "break/continue statement is not allowed outside a loop")
		default:
			c.addError(stmt.Position(), ErrUnsupportedConstruct, "executable statements other than variable declarations are not supported at module top level")
		}
	}

	for _, fnInfo := range c.checked.FuncOrder {
		c.checkFuncBody(fnInfo, globalScope)
	}
}

func ImportLookupKey(dots int, mod string) string {
	return strings.Repeat(".", dots) + mod
}

func (c *Checker) checkTopLevelImport(s *ast.ImportStmt) {
	if s.RelativeDots > 2 {
		c.addError(s.Pos, ErrNoImports, "relative import escaping outside the input root folder is forbidden")
		return
	}

	// `import a, b`, `import ns.mod as m`, `from . import a`, or `from .. import ns`
	if !s.IsFrom || s.Module == "" {
		for _, item := range s.Items {
			if item.Name == "*" {
				c.addError(item.Pos, ErrUnsupportedConstruct, "wildcard imports ('*') are not supported")
				continue
			}
			key := ImportLookupKey(s.RelativeDots, item.Name)
			dep, ok := c.siblingModules[key]
			if !ok {
				c.addError(item.Pos, ErrNoImports, "importing %q is forbidden: module not found inside input folder (no external libraries allowed)", key)
				continue
			}
			alias := item.Alias
			if alias == "" {
				if strings.Contains(item.Name, ".") {
					c.addError(item.Pos, ErrUnsupportedConstruct, "dotted import 'import %s' requires an alias ('import %s as <alias>') or 'from %s import ...'", item.Name, item.Name, item.Name)
					continue
				}
				alias = item.Name
			}
			if _, exists := c.checked.NamespaceMap[alias]; exists {
				c.addError(item.Pos, ErrDuplicateDecl, "duplicate imported module alias %q", alias)
				continue
			}
			c.checked.NamespaceMap[alias] = dep
			c.checked.Namespaces = append(c.checked.Namespaces, &NamespaceImport{
				Module: item.Name,
				Alias:  alias,
			})
		}
		return
	}

	// `from mod import Name [as Alias]`, `from ns.mod import ...`, `from .mod import ...`, `from ..ns import ...`
	key := ImportLookupKey(s.RelativeDots, s.Module)
	dep, ok := c.siblingModules[key]
	if !ok {
		c.addError(s.Pos, ErrNoImports, "importing from %q is forbidden: module not found inside input folder (no external libraries allowed)", key)
		return
	}

	for _, item := range s.Items {
		if item.Name == "*" {
			c.addError(item.Pos, ErrUnsupportedConstruct, "wildcard import 'from %s import *' is not supported; import explicit symbol names", s.Module)
			continue
		}
		localName := item.Name
		if item.Alias != "" {
			localName = item.Alias
		}
		if cls, ok := dep.Classes[item.Name]; ok {
			if _, dup := c.checked.Classes[localName]; dup {
				c.addError(item.Pos, ErrDuplicateDecl, "duplicate imported class %q", localName)
				continue
			}
			c.checked.Classes[localName] = cls
			c.checked.OrigSymbolNames[localName] = cls.Name
			c.checked.SymbolRefs[localName] = SymbolRef{Namespace: cls.Namespace, Name: cls.Name}
			if localName != cls.Name {
				c.checked.ImportedTSNames[localName] = localName
			}
			c.checked.Imports = append(c.checked.Imports, &ImportedSymbol{
				Module:    s.Module,
				OrigName:  item.Name,
				LocalName: localName,
				IsType:    true,
			})
			continue
		}
		if fn, ok := dep.Funcs[item.Name]; ok {
			if _, dup := c.checked.Funcs[localName]; dup {
				c.addError(item.Pos, ErrDuplicateDecl, "duplicate imported function %q", localName)
				continue
			}
			c.checked.Funcs[localName] = fn
			c.checked.OrigSymbolNames[localName] = fn.Name
			c.checked.SymbolRefs[localName] = SymbolRef{Namespace: fn.Namespace, Name: fn.Name}
			c.checked.Imports = append(c.checked.Imports, &ImportedSymbol{
				Module:    s.Module,
				OrigName:  item.Name,
				LocalName: localName,
				IsType:    false,
			})
			continue
		}
		if gt, ok := dep.Globals[item.Name]; ok {
			if _, dup := c.checked.Globals[localName]; dup {
				c.addError(item.Pos, ErrDuplicateDecl, "duplicate imported variable %q", localName)
				continue
			}
			origin, hasOrigin := dep.GlobalOrigins[item.Name]
			if !hasOrigin {
				origin = SymbolRef{Namespace: dep.Namespace, Name: item.Name}
			}
			c.checked.Globals[localName] = gt
			c.checked.GlobalOrigins[localName] = origin
			c.checked.OrigSymbolNames[localName] = origin.Name
			c.checked.SymbolRefs[localName] = origin
			c.checked.Imports = append(c.checked.Imports, &ImportedSymbol{
				Module:    s.Module,
				OrigName:  item.Name,
				LocalName: localName,
				IsType:    false,
			})
			continue
		}
		c.addError(item.Pos, ErrUndefinedSymbol, "module %q has no exported symbol %q", s.Module, item.Name)
	}
}

func (c *Checker) checkSiblingCollision(pos lexer.Position, name string) {
	for modName, dep := range c.siblingModules {
		if dep.Namespace != c.checked.Namespace {
			continue
		}
		if _, ok := dep.LocalClasses[name]; ok {
			c.addError(pos, ErrDuplicateDecl, "symbol %q conflicts with class in sibling module %q within the same namespace", name, modName)
			return
		}
		if _, ok := dep.LocalFuncs[name]; ok {
			c.addError(pos, ErrDuplicateDecl, "symbol %q conflicts with function in sibling module %q within the same namespace", name, modName)
			return
		}
		if _, ok := dep.LocalGlobals[name]; ok {
			c.addError(pos, ErrDuplicateDecl, "symbol %q conflicts with variable in sibling module %q within the same namespace", name, modName)
			return
		}
	}
}

func (c *Checker) lookupClass(namespace, name string) *ClassInfo {
	for _, cls := range c.checked.Classes {
		if cls.Namespace == namespace && cls.Name == name {
			return cls
		}
	}
	for _, dep := range c.checked.NamespaceMap {
		for _, cls := range dep.Classes {
			if cls.Namespace == namespace && cls.Name == name {
				return cls
			}
		}
	}
	for _, dep := range c.siblingModules {
		for _, cls := range dep.Classes {
			if cls.Namespace == namespace && cls.Name == name {
				return cls
			}
		}
	}
	return nil
}

func (c *Checker) resolveType(te *ast.TypeExpr) *Type {
	if te == nil {
		return TypeUnknown
	}
	if len(te.Union) > 0 {
		if len(te.Union) == 2 {
			t0 := c.resolveType(te.Union[0])
			t1 := c.resolveType(te.Union[1])
			if t0.Kind == KindNone && t1.Kind != KindNone && t1.Kind != KindUnknown {
				if t1.Kind == KindOptional {
					return t1
				}
				return OptionalOf(t1)
			}
			if t1.Kind == KindNone && t0.Kind != KindNone && t0.Kind != KindUnknown {
				if t0.Kind == KindOptional {
					return t0
				}
				return OptionalOf(t0)
			}
			if t0.Kind == KindUnknown || t1.Kind == KindUnknown {
				return TypeUnknown
			}
		}
		c.addError(te.Pos, ErrUnsupportedConstruct, "union types other than 'T | None' are not supported for Go transpilation")
		return TypeUnknown
	}
	if te.Qualifier != "" {
		dep, ok := c.checked.NamespaceMap[te.Qualifier]
		if !ok {
			c.addError(te.Pos, ErrUnknownType, "unknown imported module %q in type %s.%s", te.Qualifier, te.Qualifier, te.Name)
			return TypeUnknown
		}
		cls, ok := dep.Classes[te.Name]
		if !ok {
			c.addError(te.Pos, ErrUnknownType, "module %q has no class type %q", te.Qualifier, te.Name)
			return TypeUnknown
		}
		if len(te.Args) != 0 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "class type %s.%s does not accept type arguments", te.Qualifier, te.Name)
		}
		return &Type{Kind: KindClass, Namespace: cls.Namespace, Name: cls.Name, TSName: te.Qualifier + "." + te.Name}
	}
	switch te.Name {
	case "str":
		if len(te.Args) != 0 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'str' does not accept type arguments")
		}
		return TypeStr
	case "int":
		if len(te.Args) != 0 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'int' does not accept type arguments")
		}
		return TypeInt
	case "float":
		if len(te.Args) != 0 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'float' does not accept type arguments")
		}
		return TypeFloat
	case "complex":
		if len(te.Args) != 0 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'complex' does not accept type arguments")
		}
		return TypeComplex
	case "bool":
		if len(te.Args) != 0 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'bool' does not accept type arguments")
		}
		return TypeBool
	case "None":
		if len(te.Args) != 0 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'None' does not accept type arguments")
		}
		return TypeNone
	case "list":
		if len(te.Args) != 1 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'list' requires exactly 1 type argument (e.g., list[str])")
			return TypeUnknown
		}
		return ListOf(c.resolveType(te.Args[0]))
	case "set":
		if len(te.Args) != 1 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'set' requires exactly 1 type argument (e.g., set[str])")
			return TypeUnknown
		}
		elem := c.resolveType(te.Args[0])
		if elem.Kind != KindUnknown && !elem.IsHashable() {
			c.addError(te.Pos, ErrUnhashableType, "set element type %q is not comparable/hashable in Go and TypeScript", elem.String())
		}
		return SetOf(elem)
	case "dict":
		if len(te.Args) != 2 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'dict' requires exactly 2 type arguments (e.g., dict[str, int])")
			return TypeUnknown
		}
		kt := c.resolveType(te.Args[0])
		vt := c.resolveType(te.Args[1])
		if kt.Kind != KindUnknown && !kt.IsHashable() {
			c.addError(te.Pos, ErrUnhashableType, "dict key type %q is not comparable/hashable in Go and TypeScript", kt.String())
		}
		return DictOf(kt, vt)
	case "tuple":
		if len(te.Args) < 1 {
			c.addError(te.Pos, ErrInvalidTypeArgs, "type 'tuple' requires at least 1 type argument (e.g., tuple[list[float], list[float]])")
			return TypeUnknown
		}
		elems := make([]*Type, len(te.Args))
		for i, a := range te.Args {
			elems[i] = c.resolveType(a)
		}
		return TupleOf(elems...)
	default:
		if cls, ok := c.checked.Classes[te.Name]; ok {
			if len(te.Args) != 0 {
				c.addError(te.Pos, ErrInvalidTypeArgs, "class type %q does not accept type arguments", te.Name)
			}
			tsAlias := c.checked.ImportedTSNames[te.Name]
			return &Type{Kind: KindClass, Namespace: cls.Namespace, Name: cls.Name, TSName: tsAlias}
		}
		c.addError(te.Pos, ErrUnknownType, "unknown type %q", te.Name)
		return TypeUnknown
	}
}

func (c *Checker) checkTopLevelAssign(s *ast.AssignStmt, globalScope *scope) {
	id, ok := s.Target.(*ast.IdentExpr)
	if !ok {
		c.addError(s.Pos, ErrUnsupportedConstruct, "top-level assignments must target a simple identifier")
		return
	}
	if s.Op != "=" {
		c.addError(s.Pos, ErrUnsupportedConstruct, "augmented assignment %q is not allowed at module top level", s.Op)
		return
	}
	if _, exists := c.checked.Globals[id.Name]; exists {
		c.addError(s.Pos, ErrDuplicateDecl, "duplicate top-level variable %q", id.Name)
		return
	}
	if _, exists := c.checked.Classes[id.Name]; exists {
		c.addError(s.Pos, ErrDuplicateDecl, "variable %q conflicts with class name", id.Name)
		return
	}
	if _, exists := c.checked.Funcs[id.Name]; exists {
		c.addError(s.Pos, ErrDuplicateDecl, "variable %q conflicts with function name", id.Name)
		return
	}
	c.checkSiblingCollision(s.Pos, id.Name)

	var declaredType *Type
	if s.Type != nil {
		declaredType = c.resolveType(s.Type)
	} else {
		c.addError(s.Pos, ErrMissingTypeAnnot, "top-level variable %q must have an explicit type annotation", id.Name)
	}
	if s.Value == nil {
		if declaredType == nil {
			return
		}
		origin := SymbolRef{Namespace: c.checked.Namespace, Name: id.Name}
		c.checked.Globals[id.Name] = declaredType
		c.checked.LocalGlobals[id.Name] = declaredType
		c.checked.GlobalOrigins[id.Name] = origin
		c.checked.SymbolRefs[id.Name] = origin
		globalScope.vars[id.Name] = declaredType
		return
	}

	valType := c.checkExpr(s.Value, globalScope, declaredType)
	if declaredType != nil && valType.Kind != KindUnknown {
		if !valType.AssignableTo(declaredType) {
			c.addError(s.Pos, ErrTypeMismatch, "cannot assign %s to variable %q of type %s", valType.String(), id.Name, declaredType.String())
		} else if declaredType.Kind == KindOptional && valType.Kind != KindOptional && valType.Kind != KindNone {
			c.checked.WrapOptional[s.Value] = true
		}
		valType = declaredType
	}
	origin := SymbolRef{Namespace: c.checked.Namespace, Name: id.Name}
	c.checked.Globals[id.Name] = valType
	c.checked.LocalGlobals[id.Name] = valType
	c.checked.GlobalOrigins[id.Name] = origin
	c.checked.SymbolRefs[id.Name] = origin
	globalScope.vars[id.Name] = valType
}

func cloneStringSet(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func exprPathKey(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.IdentExpr:
		return e.Name, true
	case *ast.AttrExpr:
		base, ok := exprPathKey(e.Object)
		if !ok {
			return "", false
		}
		return base + "." + e.Attr, true
	default:
		return "", false
	}
}

func extractNoneCheck(cond ast.Expr) (path string, isNotNone bool, ok bool) {
	bin, isBin := cond.(*ast.BinaryExpr)
	if !isBin || (bin.Op != "is" && bin.Op != "is not") {
		return "", false, false
	}
	var target ast.Expr
	if _, rNone := bin.Right.(*ast.NoneLit); rNone {
		target = bin.Left
	} else if _, lNone := bin.Left.(*ast.NoneLit); lNone {
		target = bin.Right
	} else {
		return "", false, false
	}
	p, ok := exprPathKey(target)
	if !ok {
		return "", false, false
	}
	return p, bin.Op == "is not", true
}

// extractNonNullPaths collects all paths guaranteed to be non-None when cond is true
// (supports `x is not None` and compound `a is not None and b is not None and ...`).
func extractNonNullPaths(cond ast.Expr) []string {
	if p, isNotNone, ok := extractNoneCheck(cond); ok && isNotNone {
		return []string{p}
	}
	if bin, ok := cond.(*ast.BinaryExpr); ok && bin.Op == "and" {
		left := extractNonNullPaths(bin.Left)
		right := extractNonNullPaths(bin.Right)
		return append(left, right...)
	}
	return nil
}

// invalidatePath removes path and any nested attribute paths (path.*) from nonNullPaths.
func invalidatePath(paths map[string]bool, root string) {
	delete(paths, root)
	prefix := root + "."
	for k := range paths {
		if strings.HasPrefix(k, prefix) {
			delete(paths, k)
		}
	}
}

func stmtsAlwaysExit(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		switch st := s.(type) {
		case *ast.ReturnStmt, *ast.BreakStmt, *ast.ContinueStmt:
			return true
		case *ast.IfStmt:
			if len(st.Else) == 0 {
				continue
			}
			allExit := stmtsAlwaysExit(st.Body) && stmtsAlwaysExit(st.Else)
			for _, elif := range st.Elifs {
				if !stmtsAlwaysExit(elif.Body) {
					allExit = false
					break
				}
			}
			if allExit {
				return true
			}
		}
	}
	return false
}

func (c *Checker) checkFuncBody(fn *FuncInfo, globalScope *scope) {
	c.curFunc = fn
	c.loopDepth = 0
	c.nextBlockID = 0
	c.blockStack = []int{0}
	c.funcVars = make(map[string]*Type)
	c.blockOrigin = make(map[string]int)
	c.hoistedSet = make(map[string]bool)
	c.hoistedList = nil
	c.nonNullPaths = make(map[string]bool)

	fnScope := newScope(globalScope)
	for _, p := range fn.Params {
		fnScope.vars[p.Name] = p.Type
		c.funcVars[p.Name] = p.Type
		c.blockOrigin[p.Name] = 0
	}

	c.checkStmts(fn.Decl.Body, fnScope)

	if len(c.hoistedList) > 0 {
		c.checked.HoistedVars[fn.Decl] = c.hoistedList
	}

	if fn.ReturnType.Kind != KindNone && fn.ReturnType.Kind != KindUnknown {
		if !stmtsDefinitelyReturn(fn.Decl.Body) {
			c.addError(fn.Decl.Pos, ErrMissingReturn, "function %q with return type %s may not return a value on all code paths", fn.Name, fn.ReturnType.String())
		}
	}

	c.curFunc = nil
}

func stmtsDefinitelyReturn(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		switch st := s.(type) {
		case *ast.ReturnStmt:
			return true
		case *ast.IfStmt:
			if len(st.Else) == 0 {
				continue
			}
			allReturn := stmtsDefinitelyReturn(st.Body) && stmtsDefinitelyReturn(st.Else)
			for _, elif := range st.Elifs {
				if !stmtsDefinitelyReturn(elif.Body) {
					allReturn = false
					break
				}
			}
			if allReturn {
				return true
			}
		}
	}
	return false
}

func (c *Checker) checkStmts(stmts []ast.Stmt, sc *scope) {
	for _, stmt := range stmts {
		c.checkStmt(stmt, sc)
	}
}

func (c *Checker) checkStmt(stmt ast.Stmt, sc *scope) {
	switch s := stmt.(type) {
	case *ast.ImportStmt:
		c.addError(s.Pos, ErrNoImports, "imports are only allowed at module top level")
	case *ast.MisplacedDirectiveStmt:
		c.addError(s.Pos, ErrInvalidBinding, "# lomorf:bind directive can only be placed on a class declaration or class field")
	case *ast.UnsupportedStmt:
		c.addError(s.Pos, ErrUnsupportedConstruct, "%s", s.Detail)
	case *ast.ClassDecl:
		c.addError(s.Pos, ErrUnsupportedConstruct, "nested class declarations inside functions are not supported")
	case *ast.FuncDecl:
		c.addError(s.Pos, ErrUnsupportedConstruct, "nested function declarations inside functions are not supported")
	case *ast.PassStmt:
		return
	case *ast.BreakStmt:
		if c.loopDepth == 0 {
			c.addError(s.Pos, ErrInvalidControlFlow, "'break' outside loop")
		}
	case *ast.ContinueStmt:
		if c.loopDepth == 0 {
			c.addError(s.Pos, ErrInvalidControlFlow, "'continue' outside loop")
		}
	case *ast.ReturnStmt:
		if c.curFunc == nil {
			c.addError(s.Pos, ErrInvalidControlFlow, "'return' outside function")
			return
		}
		if s.Value == nil {
			if c.curFunc.ReturnType.Kind != KindNone && c.curFunc.ReturnType.Kind != KindUnknown {
				c.addError(s.Pos, ErrTypeMismatch, "missing return value in function %q returning %s", c.curFunc.Name, c.curFunc.ReturnType.String())
			}
			return
		}
		valType := c.checkExpr(s.Value, sc, c.curFunc.ReturnType)
		if c.curFunc.ReturnType.Kind == KindNone {
			if valType.Kind != KindNone && valType.Kind != KindUnknown {
				c.addError(s.Pos, ErrTypeMismatch, "cannot return %s from function %q declared to return None", valType.String(), c.curFunc.Name)
			}
		} else if c.curFunc.ReturnType.Kind != KindUnknown && valType.Kind != KindUnknown {
			if !valType.AssignableTo(c.curFunc.ReturnType) {
				c.addError(s.Pos, ErrTypeMismatch, "return type mismatch in function %q: expected %s, got %s", c.curFunc.Name, c.curFunc.ReturnType.String(), valType.String())
			} else if c.curFunc.ReturnType.Kind == KindOptional && valType.Kind != KindOptional && valType.Kind != KindNone {
				c.checked.WrapOptional[s.Value] = true
			}
		}
	case *ast.AssignStmt:
		c.checkLocalAssign(s, sc)
	case *ast.IfStmt:
		condType := c.checkExpr(s.Cond, sc, nil)
		if condType.Kind != KindUnknown && !condType.IsTruthyCompatible() {
			c.addError(s.Cond.Position(), ErrTypeMismatch, "condition of type %s cannot be evaluated as boolean", condType.String())
		}
		savedNarrow := cloneStringSet(c.nonNullPaths)
		nPath, isNotNone, hasNoneCheck := extractNoneCheck(s.Cond)

		for _, p := range extractNonNullPaths(s.Cond) {
			c.nonNullPaths[p] = true
		}
		c.pushBlock()
		c.checkStmts(s.Body, sc)
		c.popBlock()

		c.nonNullPaths = cloneStringSet(savedNarrow)
		if hasNoneCheck && !isNotNone {
			c.nonNullPaths[nPath] = true
		}
		for _, elif := range s.Elifs {
			eCondType := c.checkExpr(elif.Cond, sc, nil)
			if eCondType.Kind != KindUnknown && !eCondType.IsTruthyCompatible() {
				c.addError(elif.Cond.Position(), ErrTypeMismatch, "elif condition of type %s cannot be evaluated as boolean", eCondType.String())
			}
			elifSaved := cloneStringSet(c.nonNullPaths)
			ePath, eNotNone, eHas := extractNoneCheck(elif.Cond)
			for _, p := range extractNonNullPaths(elif.Cond) {
				c.nonNullPaths[p] = true
			}
			c.pushBlock()
			c.checkStmts(elif.Body, sc)
			c.popBlock()
			c.nonNullPaths = elifSaved
			if eHas && !eNotNone {
				c.nonNullPaths[ePath] = true
			}
		}
		if len(s.Else) > 0 {
			c.pushBlock()
			c.checkStmts(s.Else, sc)
			c.popBlock()
		}

		c.nonNullPaths = savedNarrow
		if hasNoneCheck && !isNotNone && len(s.Elifs) == 0 && len(s.Else) == 0 && stmtsAlwaysExit(s.Body) {
			c.nonNullPaths[nPath] = true
		}
	case *ast.ForStmt:
		iterType := c.checkExpr(s.Iter, sc, nil)
		elemType := TypeUnknown
		switch iterType.Kind {
		case KindList, KindSet:
			elemType = iterType.ElemType
		case KindDict:
			elemType = iterType.KeyType
		case KindStr:
			elemType = TypeStr
		case KindUnknown:
			elemType = TypeUnknown
		default:
			c.addError(s.Iter.Position(), ErrTypeMismatch, "cannot iterate over expression of type %s", iterType.String())
		}
		loopScope := newScope(sc)
		loopScope.vars[s.Target] = elemType
		c.loopDepth++
		c.pushBlock()
		c.checkStmts(s.Body, loopScope)
		c.popBlock()
		c.loopDepth--
	case *ast.WhileStmt:
		condType := c.checkExpr(s.Cond, sc, nil)
		if condType.Kind != KindUnknown && !condType.IsTruthyCompatible() {
			c.addError(s.Cond.Position(), ErrTypeMismatch, "while condition of type %s cannot be evaluated as boolean", condType.String())
		}
		savedNarrow := cloneStringSet(c.nonNullPaths)
		for _, p := range extractNonNullPaths(s.Cond) {
			c.nonNullPaths[p] = true
		}
		c.loopDepth++
		c.pushBlock()
		c.checkStmts(s.Body, sc)
		c.popBlock()
		c.loopDepth--
		c.nonNullPaths = savedNarrow
	case *ast.ExprStmt:
		c.checkExpr(s.Expr, sc, nil)
	}
}

func (c *Checker) checkLocalAssign(s *ast.AssignStmt, sc *scope) {
	switch tgt := s.Target.(type) {
	case *ast.IdentExpr:
		var declaredType *Type
		if s.Type != nil {
			declaredType = c.resolveType(s.Type)
		}

		existingType, existsInFunc := c.funcVars[tgt.Name]
		if s.Op != "=" {
			if !existsInFunc {
				c.addError(s.Pos, ErrUndefinedSymbol, "variable %q used in augmented assignment %q before declaration", tgt.Name, s.Op)
				return
			}
			valType := c.checkExpr(s.Value, sc, existingType)
			c.checkAugmentedOp(s.Pos, s.Op, existingType, valType)
			c.checked.ExprTypes[tgt] = existingType
			return
		}

		if s.Value == nil {
			if declaredType == nil {
				c.addError(s.Pos, ErrMissingTypeAnnot, "variable %q requires a type annotation or value", tgt.Name)
				return
			}
			if !existsInFunc {
				c.funcVars[tgt.Name] = declaredType
				c.blockOrigin[tgt.Name] = c.curBlockID()
				sc.vars[tgt.Name] = declaredType
				c.checked.VarDecls[s] = true
			}
			c.checked.ExprTypes[tgt] = declaredType
			return
		}

		expected := declaredType
		if expected == nil && existsInFunc {
			expected = existingType
		}
		valType := c.checkExpr(s.Value, sc, expected)

		if declaredType != nil && valType.Kind != KindUnknown {
			if !valType.AssignableTo(declaredType) {
				c.addError(s.Pos, ErrTypeMismatch, "cannot assign %s to variable %q declared as %s", valType.String(), tgt.Name, declaredType.String())
			} else if declaredType.Kind == KindOptional && valType.Kind != KindOptional && valType.Kind != KindNone {
				c.checked.WrapOptional[s.Value] = true
			}
			valType = declaredType
		}

		if existsInFunc {
			if existingType.Kind != KindUnknown && valType.Kind != KindUnknown {
				if !valType.AssignableTo(existingType) {
					c.addError(s.Pos, ErrTypeReassignment, "cannot reassign variable %q of type %s to value of type %s", tgt.Name, existingType.String(), valType.String())
				} else if existingType.Kind == KindOptional && valType.Kind != KindOptional && valType.Kind != KindNone {
					c.checked.WrapOptional[s.Value] = true
				}
			}
			invalidatePath(c.nonNullPaths, tgt.Name)
			if !c.isBlockInScope(c.blockOrigin[tgt.Name]) {
				c.markHoisted(tgt.Name, existingType)
			}
			c.checked.VarDecls[s] = false
		} else {
			if s.Type == nil {
				c.addError(s.Pos, ErrMissingTypeAnnot, "local variable %q must have an explicit type annotation on declaration", tgt.Name)
			}
			c.funcVars[tgt.Name] = valType
			c.blockOrigin[tgt.Name] = c.curBlockID()
			sc.vars[tgt.Name] = valType
			c.checked.VarDecls[s] = true
		}
		c.checked.ExprTypes[tgt] = c.funcVars[tgt.Name]

	case *ast.IndexExpr:
		objType := c.checkExpr(tgt.Object, sc, nil)
		switch objType.Kind {
		case KindDict:
			keyType := c.checkExpr(tgt.Index, sc, objType.KeyType)
			if keyType.Kind != KindUnknown && !keyType.Equals(objType.KeyType) {
				c.addError(tgt.Index.Position(), ErrTypeMismatch, "dict key mismatch: expected %s, got %s", objType.KeyType.String(), keyType.String())
			}
			valType := c.checkExpr(s.Value, sc, objType.ValueType)
			if s.Op != "=" {
				c.checkAugmentedOp(s.Pos, s.Op, objType.ValueType, valType)
			} else if valType.Kind != KindUnknown && !valType.Equals(objType.ValueType) {
				c.addError(s.Value.Position(), ErrTypeMismatch, "dict value mismatch: expected %s, got %s", objType.ValueType.String(), valType.String())
			}
			c.checked.ExprTypes[tgt] = objType.ValueType
		case KindList:
			idxType := c.checkExpr(tgt.Index, sc, TypeInt)
			if idxType.Kind != KindUnknown && idxType.Kind != KindInt {
				c.addError(tgt.Index.Position(), ErrTypeMismatch, "list index must be int, got %s", idxType.String())
			}
			valType := c.checkExpr(s.Value, sc, objType.ElemType)
			if s.Op != "=" {
				c.checkAugmentedOp(s.Pos, s.Op, objType.ElemType, valType)
			} else if valType.Kind != KindUnknown && !valType.Equals(objType.ElemType) {
				c.addError(s.Value.Position(), ErrTypeMismatch, "list element mismatch: expected %s, got %s", objType.ElemType.String(), valType.String())
			}
			c.checked.ExprTypes[tgt] = objType.ElemType
		case KindUnknown:
			c.checkExpr(tgt.Index, sc, nil)
			c.checkExpr(s.Value, sc, nil)
		default:
			c.addError(tgt.Pos, ErrTypeMismatch, "cannot assign by index on type %s", objType.String())
		}

	case *ast.AttrExpr:
		var fieldType *Type
		if s.Op == "=" {
			prevInNone := c.inNoneCheck
			c.inNoneCheck = true
			fieldType = c.checkAttrExpr(tgt, sc)
			c.inNoneCheck = prevInNone
		} else {
			fieldType = c.checkAttrExpr(tgt, sc)
		}
		valType := c.checkExpr(s.Value, sc, fieldType)
		if s.Op != "=" {
			c.checkAugmentedOp(s.Pos, s.Op, fieldType, valType)
		} else {
			if fieldType.Kind != KindUnknown && valType.Kind != KindUnknown {
				if !valType.AssignableTo(fieldType) {
					c.addError(s.Value.Position(), ErrTypeMismatch, "cannot assign %s to field %q of type %s", valType.String(), tgt.Attr, fieldType.String())
				} else if fieldType.Kind == KindOptional && valType.Kind != KindOptional && valType.Kind != KindNone {
					c.checked.WrapOptional[s.Value] = true
				}
			}
			if path, ok := exprPathKey(tgt); ok {
				invalidatePath(c.nonNullPaths, path)
			}
		}

	default:
		c.addError(s.Pos, ErrUnsupportedConstruct, "unsupported assignment target")
	}
}

func (c *Checker) markHoisted(name string, t *Type) {
	if !c.hoistedSet[name] {
		c.hoistedSet[name] = true
		c.hoistedList = append(c.hoistedList, HoistedVar{Name: name, Type: t})
	}
}

func (c *Checker) checkAugmentedOp(pos lexer.Position, op string, left, right *Type) {
	if left.Kind == KindUnknown || right.Kind == KindUnknown {
		return
	}
	if op == "+=" && left.Kind == KindStr && right.Kind == KindStr {
		return
	}
	if left.IsNumeric() && right.IsNumeric() {
		if left.Kind == KindInt && right.Kind == KindFloat {
			c.addError(pos, ErrTypeMismatch, "cannot apply %s with float onto int variable", op)
		}
		return
	}
	c.addError(pos, ErrTypeMismatch, "operator %s is not supported for %s and %s", op, left.String(), right.String())
}

func (c *Checker) checkExpr(expr ast.Expr, sc *scope, expected *Type) *Type {
	t := c.inferExpr(expr, sc, expected)
	c.checked.ExprTypes[expr] = t
	return t
}

func (c *Checker) inferExpr(expr ast.Expr, sc *scope, expected *Type) *Type {
	switch e := expr.(type) {
	case *ast.IntLit:
		return TypeInt
	case *ast.FloatLit:
		return TypeFloat
	case *ast.ImagLit:
		return TypeComplex
	case *ast.StringLit:
		return TypeStr
	case *ast.BoolLit:
		return TypeBool
	case *ast.NoneLit:
		return TypeNone
	case *ast.IdentExpr:
		if t, ok := sc.lookup(e.Name); ok {
			if c.curFunc != nil {
				if orig, ok2 := c.blockOrigin[e.Name]; ok2 && !c.isBlockInScope(orig) {
					c.markHoisted(e.Name, t)
				}
			}
			if t.Kind == KindOptional && !c.inNoneCheck && c.nonNullPaths[e.Name] {
				c.checked.DerefExprs[e] = true
				return t.ElemType
			}
			return t
		}
		if t, ok := c.funcVars[e.Name]; ok {
			if orig, ok2 := c.blockOrigin[e.Name]; ok2 && !c.isBlockInScope(orig) {
				c.markHoisted(e.Name, t)
			}
			if t.Kind == KindOptional && !c.inNoneCheck && c.nonNullPaths[e.Name] {
				c.checked.DerefExprs[e] = true
				return t.ElemType
			}
			return t
		}
		if reason, forbidden := forbiddenBuiltins[e.Name]; forbidden {
			c.addError(e.Pos, ErrForbiddenBuiltin, "built-in %q is forbidden: %s", e.Name, reason)
			return TypeUnknown
		}
		c.addError(e.Pos, ErrUndefinedSymbol, "undefined identifier %q", e.Name)
		return TypeUnknown

	case *ast.ListLit:
		if len(e.Elements) == 0 {
			if expected != nil && expected.Kind == KindList {
				return expected
			}
			c.addError(e.Pos, ErrMissingTypeAnnot, "empty list literal '[]' requires an explicit type annotation (e.g., items: list[str] = [])")
			return TypeUnknown
		}
		var elemExpected *Type
		if expected != nil && expected.Kind == KindList {
			elemExpected = expected.ElemType
		}
		firstType := c.checkExpr(e.Elements[0], sc, elemExpected)
		for i := 1; i < len(e.Elements); i++ {
			et := c.checkExpr(e.Elements[i], sc, firstType)
			if firstType.Kind != KindUnknown && et.Kind != KindUnknown && !firstType.Equals(et) {
				c.addError(e.Elements[i].Position(), ErrTypeMismatch, "heterogeneous list literal: expected element of type %s, got %s", firstType.String(), et.String())
			}
		}
		if firstType.Kind == KindUnknown {
			return TypeUnknown
		}
		return ListOf(firstType)

	case *ast.TupleLit:
		if expected != nil && expected.Kind == KindTuple {
			if len(e.Elements) != len(expected.ElemTypes) {
				c.addError(e.Pos, ErrTypeMismatch, "tuple length mismatch: expected %d elements (%s), got %d", len(expected.ElemTypes), expected.String(), len(e.Elements))
				for _, el := range e.Elements {
					c.checkExpr(el, sc, nil)
				}
				return TypeUnknown
			}
			elemTypes := make([]*Type, len(e.Elements))
			for i, el := range e.Elements {
				et := c.checkExpr(el, sc, expected.ElemTypes[i])
				if et.Kind != KindUnknown && !et.AssignableTo(expected.ElemTypes[i]) {
					c.addError(el.Position(), ErrTypeMismatch, "tuple element %d expects %s, got %s", i, expected.ElemTypes[i].String(), et.String())
				} else if expected.ElemTypes[i].Kind == KindOptional && et.Kind != KindOptional && et.Kind != KindNone {
					c.checked.WrapOptional[el] = true
				}
				elemTypes[i] = expected.ElemTypes[i]
			}
			return TupleOf(elemTypes...)
		}
		// Empty tuple as default empty sequence (such as `dict.get(k, ())`)
		if len(e.Elements) == 0 {
			if expected != nil && expected.Kind == KindList {
				return expected
			}
			c.addError(e.Pos, ErrMissingTypeAnnot, "empty tuple literal '()' requires a typed list/sequence context")
			return TypeUnknown
		}
		if expected != nil && expected.Kind == KindList {
			firstType := c.checkExpr(e.Elements[0], sc, expected.ElemType)
			for i := 1; i < len(e.Elements); i++ {
				et := c.checkExpr(e.Elements[i], sc, firstType)
				if firstType.Kind != KindUnknown && et.Kind != KindUnknown && !firstType.Equals(et) {
					c.addError(e.Elements[i].Position(), ErrTypeMismatch, "heterogeneous sequence literal: expected %s, got %s", firstType.String(), et.String())
				}
			}
			if firstType.Kind == KindUnknown {
				return TypeUnknown
			}
			return ListOf(firstType)
		}
		elemTypes := make([]*Type, len(e.Elements))
		for i, el := range e.Elements {
			elemTypes[i] = c.checkExpr(el, sc, nil)
		}
		return TupleOf(elemTypes...)

	case *ast.SetLit:
		var elemExpected *Type
		if expected != nil && expected.Kind == KindSet {
			elemExpected = expected.ElemType
		}
		firstType := c.checkExpr(e.Elements[0], sc, elemExpected)
		if firstType.Kind != KindUnknown && !firstType.IsHashable() {
			c.addError(e.Elements[0].Position(), ErrUnhashableType, "set element type %q is not comparable/hashable", firstType.String())
		}
		for i := 1; i < len(e.Elements); i++ {
			et := c.checkExpr(e.Elements[i], sc, firstType)
			if firstType.Kind != KindUnknown && et.Kind != KindUnknown && !firstType.Equals(et) {
				c.addError(e.Elements[i].Position(), ErrTypeMismatch, "heterogeneous set literal: expected %s, got %s", firstType.String(), et.String())
			}
		}
		if firstType.Kind == KindUnknown {
			return TypeUnknown
		}
		return SetOf(firstType)

	case *ast.DictLit:
		if len(e.Entries) == 0 {
			if expected != nil && expected.Kind == KindDict {
				return expected
			}
			c.addError(e.Pos, ErrMissingTypeAnnot, "empty dict literal '{}' requires an explicit type annotation (e.g., m: dict[str, int] = {})")
			return TypeUnknown
		}
		var keyExp, valExp *Type
		if expected != nil && expected.Kind == KindDict {
			keyExp = expected.KeyType
			valExp = expected.ValueType
		}
		kType := c.checkExpr(e.Entries[0].Key, sc, keyExp)
		vType := c.checkExpr(e.Entries[0].Value, sc, valExp)
		if kType.Kind != KindUnknown && !kType.IsHashable() {
			c.addError(e.Entries[0].Key.Position(), ErrUnhashableType, "dict key type %q is not comparable/hashable", kType.String())
		}
		for i := 1; i < len(e.Entries); i++ {
			kt := c.checkExpr(e.Entries[i].Key, sc, kType)
			vt := c.checkExpr(e.Entries[i].Value, sc, vType)
			if kType.Kind != KindUnknown && kt.Kind != KindUnknown && !kType.Equals(kt) {
				c.addError(e.Entries[i].Key.Position(), ErrTypeMismatch, "heterogeneous dict key: expected %s, got %s", kType.String(), kt.String())
			}
			if vType.Kind != KindUnknown && vt.Kind != KindUnknown && !vType.Equals(vt) {
				c.addError(e.Entries[i].Value.Position(), ErrTypeMismatch, "heterogeneous dict value: expected %s, got %s", vType.String(), vt.String())
			}
		}
		if kType.Kind == KindUnknown || vType.Kind == KindUnknown {
			return TypeUnknown
		}
		return DictOf(kType, vType)

	case *ast.UnaryExpr:
		opType := c.checkExpr(e.Operand, sc, nil)
		switch e.Op {
		case "not":
			if opType.Kind != KindUnknown && !opType.IsTruthyCompatible() {
				c.addError(e.Pos, ErrTypeMismatch, "'not' cannot be applied to type %s", opType.String())
			}
			return TypeBool
		case "-", "+":
			if opType.Kind != KindUnknown && !opType.IsNumberOrComplex() {
				c.addError(e.Pos, ErrTypeMismatch, "unary %q requires numeric operand, got %s", e.Op, opType.String())
				return TypeUnknown
			}
			return opType
		default:
			c.addError(e.Pos, ErrUnsupportedConstruct, "unsupported unary operator %q", e.Op)
			return TypeUnknown
		}

	case *ast.BinaryExpr:
		return c.checkBinaryExpr(e, sc)

	case *ast.AttrExpr:
		return c.checkAttrExpr(e, sc)

	case *ast.IndexExpr:
		prevInNone := c.inNoneCheck
		c.inNoneCheck = false
		defer func() { c.inNoneCheck = prevInNone }()
		objType := c.checkExpr(e.Object, sc, nil)
		switch objType.Kind {
		case KindList:
			idxType := c.checkExpr(e.Index, sc, TypeInt)
			if idxType.Kind != KindUnknown && idxType.Kind != KindInt {
				c.addError(e.Index.Position(), ErrTypeMismatch, "list index must be int, got %s", idxType.String())
			}
			return objType.ElemType
		case KindDict:
			keyType := c.checkExpr(e.Index, sc, objType.KeyType)
			if keyType.Kind != KindUnknown && !keyType.Equals(objType.KeyType) {
				c.addError(e.Index.Position(), ErrTypeMismatch, "dict key mismatch: expected %s, got %s", objType.KeyType.String(), keyType.String())
			}
			return objType.ValueType
		case KindStr:
			idxType := c.checkExpr(e.Index, sc, TypeInt)
			if idxType.Kind != KindUnknown && idxType.Kind != KindInt {
				c.addError(e.Index.Position(), ErrTypeMismatch, "string index must be int, got %s", idxType.String())
			}
			return TypeStr
		case KindUnknown:
			c.checkExpr(e.Index, sc, nil)
			return TypeUnknown
		default:
			c.addError(e.Pos, ErrTypeMismatch, "type %s is not indexable", objType.String())
			return TypeUnknown
		}

	case *ast.SliceExpr:
		return c.checkSliceExpr(e, sc)

	case *ast.TernaryExpr:
		return c.checkTernaryExpr(e, sc, expected)

	case *ast.ListCompExpr:
		return c.checkListCompExpr(e, sc, expected)

	case *ast.CallExpr:
		return c.checkCallExpr(e, sc, expected)

	default:
		c.addError(expr.Position(), ErrUnsupportedConstruct, "unsupported expression")
		return TypeUnknown
	}
}

func (c *Checker) checkSliceExpr(e *ast.SliceExpr, sc *scope) *Type {
	prevInNone := c.inNoneCheck
	c.inNoneCheck = false
	objType := c.checkExpr(e.Object, sc, nil)
	c.inNoneCheck = prevInNone
	if e.Step != nil {
		c.addError(e.Pos, ErrUnsupportedConstruct, "stepped/complex slicing ('x[start:stop:step]') is not allowed; extract a loop or helper method instead")
	}
	for _, part := range []ast.Expr{e.Start, e.Stop, e.Step} {
		if part != nil {
			pt := c.checkExpr(part, sc, TypeInt)
			if pt.Kind != KindUnknown && pt.Kind != KindInt {
				c.addError(part.Position(), ErrTypeMismatch, "slice bound/step must be int, got %s", pt.String())
			}
		}
	}
	switch objType.Kind {
	case KindList, KindStr, KindUnknown:
		return objType
	default:
		c.addError(e.Pos, ErrTypeMismatch, "type %s does not support slicing", objType.String())
		return TypeUnknown
	}
}

func (c *Checker) checkTernaryExpr(e *ast.TernaryExpr, sc *scope, expected *Type) *Type {
	c.addError(e.Pos, ErrUnsupportedConstruct, "ternary expressions ('a if cond else b') are not allowed; use an explicit if/else statement instead")
	c.checkExpr(e.Cond, sc, nil)
	tt := c.checkExpr(e.Then, sc, expected)
	c.checkExpr(e.Else, sc, expected)
	return tt
}

func (c *Checker) checkListCompExpr(e *ast.ListCompExpr, sc *scope, expected *Type) *Type {
	iterType := c.checkExpr(e.Iter, sc, nil)
	elemIterType := TypeUnknown
	switch iterType.Kind {
	case KindList, KindSet:
		elemIterType = iterType.ElemType
	case KindDict:
		elemIterType = iterType.KeyType
	case KindStr:
		elemIterType = TypeStr
	case KindUnknown:
		elemIterType = TypeUnknown
	default:
		c.addError(e.Iter.Position(), ErrTypeMismatch, "cannot iterate over expression of type %s in list comprehension", iterType.String())
	}
	compScope := newScope(sc)
	compScope.vars[e.Target] = elemIterType
	if e.Cond != nil {
		ct := c.checkExpr(e.Cond, compScope, nil)
		if ct.Kind != KindUnknown && !ct.IsTruthyCompatible() {
			c.addError(e.Cond.Position(), ErrTypeMismatch, "list comprehension filter of type %s cannot be evaluated as boolean", ct.String())
		}
	}
	var elemExpected *Type
	if expected != nil && expected.Kind == KindList {
		elemExpected = expected.ElemType
	}
	outElemType := c.checkExpr(e.Elem, compScope, elemExpected)
	if outElemType.Kind == KindUnknown {
		return TypeUnknown
	}
	return ListOf(outElemType)
}

func (c *Checker) checkBinaryExpr(e *ast.BinaryExpr, sc *scope) *Type {
	if e.Op == "is" || e.Op == "is not" {
		prev := c.inNoneCheck
		c.inNoneCheck = true
		lt := c.checkExpr(e.Left, sc, nil)
		rt := c.checkExpr(e.Right, sc, nil)
		c.inNoneCheck = prev
		if lt.Kind == KindUnknown || rt.Kind == KindUnknown {
			return TypeBool
		}
		_, lNone := e.Left.(*ast.NoneLit)
		_, rNone := e.Right.(*ast.NoneLit)
		if !lNone && !rNone {
			c.addError(e.Pos, ErrUnsupportedConstruct, "identity operator %q is only supported with None; use == / != instead", e.Op)
			return TypeBool
		}
		other := lt
		if lNone {
			other = rt
		}
		if other.Kind != KindOptional && other.Kind != KindNone {
			c.addError(e.Pos, ErrTypeMismatch, "cannot compare non-optional type %s with '%s None'; declare it as '%s | None' if it can be None", other.String(), e.Op, other.String())
		}
		return TypeBool
	}

	if e.Op == "and" {
		lt := c.checkExpr(e.Left, sc, nil)
		savedNarrow := cloneStringSet(c.nonNullPaths)
		for _, p := range extractNonNullPaths(e.Left) {
			c.nonNullPaths[p] = true
		}
		rt := c.checkExpr(e.Right, sc, nil)
		c.nonNullPaths = savedNarrow
		if lt.Kind != KindUnknown && !lt.IsTruthyCompatible() {
			c.addError(e.Left.Position(), ErrTypeMismatch, "operand of \"and\" has non-truthy type %s", lt.String())
		}
		if rt.Kind != KindUnknown && !rt.IsTruthyCompatible() {
			c.addError(e.Right.Position(), ErrTypeMismatch, "operand of \"and\" has non-truthy type %s", rt.String())
		}
		return TypeBool
	}

	if e.Op == "or" {
		lt := c.checkExpr(e.Left, sc, nil)
		savedNarrow := cloneStringSet(c.nonNullPaths)
		if p, isNotNone, ok := extractNoneCheck(e.Left); ok && !isNotNone {
			c.nonNullPaths[p] = true
		}
		rt := c.checkExpr(e.Right, sc, nil)
		c.nonNullPaths = savedNarrow
		if lt.Kind != KindUnknown && !lt.IsTruthyCompatible() {
			c.addError(e.Left.Position(), ErrTypeMismatch, "operand of \"or\" has non-truthy type %s", lt.String())
		}
		if rt.Kind != KindUnknown && !rt.IsTruthyCompatible() {
			c.addError(e.Right.Position(), ErrTypeMismatch, "operand of \"or\" has non-truthy type %s", rt.String())
		}
		return TypeBool
	}

	lt := c.checkExpr(e.Left, sc, nil)
	rt := c.checkExpr(e.Right, sc, nil)
	if lt.Kind == KindUnknown || rt.Kind == KindUnknown {
		switch e.Op {
		case "and", "or", "==", "!=", "<", "<=", ">", ">=", "in", "not in", "is", "is not":
			return TypeBool
		default:
			return TypeUnknown
		}
	}

	switch e.Op {
	case "==", "!=":
		compatible := lt.Equals(rt) || (lt.IsNumeric() && rt.IsNumeric())
		if !compatible && lt.Kind == KindOptional && rt.Kind != KindOptional {
			compatible = lt.ElemType.Equals(rt) || (lt.ElemType.IsNumeric() && rt.IsNumeric())
		}
		if !compatible && rt.Kind == KindOptional && lt.Kind != KindOptional {
			compatible = rt.ElemType.Equals(lt) || (rt.ElemType.IsNumeric() && lt.IsNumeric())
		}
		if !compatible {
			c.addError(e.Pos, ErrTypeMismatch, "cannot compare %s and %s with %s", lt.String(), rt.String(), e.Op)
		}
		return TypeBool
	case "is", "is not":
		c.addError(e.Pos, ErrUnsupportedConstruct, "identity operator %q is not supported; use == / != instead", e.Op)
		return TypeBool
	case "<", "<=", ">", ">=":
		if !(lt.IsOrdered() && rt.IsOrdered() && (lt.Equals(rt) || (lt.IsNumeric() && rt.IsNumeric()))) {
			c.addError(e.Pos, ErrTypeMismatch, "cannot order-compare %s and %s with %s", lt.String(), rt.String(), e.Op)
		}
		return TypeBool
	case "in", "not in":
		switch rt.Kind {
		case KindSet, KindList:
			if !lt.Equals(rt.ElemType) {
				c.addError(e.Pos, ErrTypeMismatch, "membership check %q: element type %s does not match collection element type %s", e.Op, lt.String(), rt.ElemType.String())
			}
		case KindDict:
			if !lt.Equals(rt.KeyType) {
				c.addError(e.Pos, ErrTypeMismatch, "membership check %q: key type %s does not match dict key type %s", e.Op, lt.String(), rt.KeyType.String())
			}
		case KindStr:
			if lt.Kind != KindStr {
				c.addError(e.Pos, ErrTypeMismatch, "substring check %q requires str left operand, got %s", e.Op, lt.String())
			}
		default:
			c.addError(e.Pos, ErrTypeMismatch, "right operand of %q must be a set, list, dict, or str, got %s", e.Op, rt.String())
		}
		return TypeBool
	case "+":
		if lt.Kind == KindStr && rt.Kind == KindStr {
			return TypeStr
		}
		if lt.Kind == KindList && rt.Kind == KindList && lt.ElemType.Equals(rt.ElemType) {
			return lt
		}
		if lt.IsNumberOrComplex() && rt.IsNumberOrComplex() {
			if lt.Kind == KindComplex || rt.Kind == KindComplex {
				return TypeComplex
			}
			if lt.Kind == KindFloat || rt.Kind == KindFloat {
				return TypeFloat
			}
			return TypeInt
		}
		c.addError(e.Pos, ErrTypeMismatch, "operator '+' not supported for %s and %s", lt.String(), rt.String())
		return TypeUnknown
	case "-":
		if lt.IsNumberOrComplex() && rt.IsNumberOrComplex() {
			if lt.Kind == KindComplex || rt.Kind == KindComplex {
				return TypeComplex
			}
			if lt.Kind == KindFloat || rt.Kind == KindFloat {
				return TypeFloat
			}
			return TypeInt
		}
		c.addError(e.Pos, ErrTypeMismatch, "operator '-' not supported for %s and %s", lt.String(), rt.String())
		return TypeUnknown
	case "*":
		if lt.Kind == KindList && rt.Kind == KindInt {
			return lt
		}
		if lt.Kind == KindInt && rt.Kind == KindList {
			return rt
		}
		if lt.IsNumberOrComplex() && rt.IsNumberOrComplex() {
			if lt.Kind == KindComplex || rt.Kind == KindComplex {
				return TypeComplex
			}
			if lt.Kind == KindFloat || rt.Kind == KindFloat {
				return TypeFloat
			}
			return TypeInt
		}
		c.addError(e.Pos, ErrTypeMismatch, "operator '*' not supported for %s and %s", lt.String(), rt.String())
		return TypeUnknown
	case "%", "**":
		if lt.IsNumeric() && rt.IsNumeric() {
			if lt.Kind == KindFloat || rt.Kind == KindFloat {
				return TypeFloat
			}
			return TypeInt
		}
		c.addError(e.Pos, ErrTypeMismatch, "operator %q not supported for %s and %s", e.Op, lt.String(), rt.String())
		return TypeUnknown
	case "/":
		if lt.IsNumberOrComplex() && rt.IsNumberOrComplex() {
			if lt.Kind == KindComplex || rt.Kind == KindComplex {
				return TypeComplex
			}
			return TypeFloat
		}
		c.addError(e.Pos, ErrTypeMismatch, "operator '/' not supported for %s and %s", lt.String(), rt.String())
		return TypeUnknown
	case "//":
		if lt.Kind == KindInt && rt.Kind == KindInt {
			return TypeInt
		}
		c.addError(e.Pos, ErrTypeMismatch, "operator '//' requires int operands, got %s and %s", lt.String(), rt.String())
		return TypeUnknown
	default:
		c.addError(e.Pos, ErrUnsupportedConstruct, "unsupported binary operator %q", e.Op)
		return TypeUnknown
	}
}

func (c *Checker) checkAttrExpr(e *ast.AttrExpr, sc *scope) *Type {
	// Module namespace attribute access: mod.GLOBAL_CONST
	if nsIdent, ok := e.Object.(*ast.IdentExpr); ok {
		if dep, isNS := c.checked.NamespaceMap[nsIdent.Name]; isNS {
			if gt, ok := dep.Globals[e.Attr]; ok {
				origin, hasOrigin := dep.GlobalOrigins[e.Attr]
				if !hasOrigin {
					origin = SymbolRef{Namespace: dep.Namespace, Name: e.Attr}
				}
				c.checked.NamespaceExprRef[e] = origin.Name
				c.checked.NamespaceExprRefs[e] = origin
				return gt
			}
			c.addError(e.Pos, ErrUndefinedSymbol, "module %q has no exported variable %q", nsIdent.Name, e.Attr)
			return TypeUnknown
		}
	}

	prevInNone := c.inNoneCheck
	c.inNoneCheck = false
	objType := c.checkExpr(e.Object, sc, nil)
	c.inNoneCheck = prevInNone
	if objType.Kind == KindUnknown {
		return TypeUnknown
	}
	if objType.Kind == KindComplex {
		if e.Attr == "real" || e.Attr == "imag" {
			return TypeFloat
		}
		c.addError(e.Pos, ErrUnknownField, "complex has no attribute %q (only .real and .imag)", e.Attr)
		return TypeUnknown
	}
	if objType.Kind != KindClass {
		c.addError(e.Pos, ErrUnknownField, "type %s has no field %q", objType.String(), e.Attr)
		return TypeUnknown
	}
	cls := c.lookupClass(objType.Namespace, objType.Name)
	if cls == nil {
		return TypeUnknown
	}
	fi, ok := cls.FieldIndex[e.Attr]
	if !ok {
		c.addError(e.Pos, ErrUnknownField, "class %q has no field %q", cls.Name, e.Attr)
		return TypeUnknown
	}
	if fi.Type.Kind == KindOptional && !c.inNoneCheck {
		if path, ok := exprPathKey(e); ok && c.nonNullPaths[path] {
			c.checked.DerefExprs[e] = true
			return fi.Type.ElemType
		}
	}
	return fi.Type
}

func (c *Checker) checkClassConstructorCall(e *ast.CallExpr, cls *ClassInfo, sc *scope, tsName string) *Type {
	if len(e.Args) > 0 || len(e.KwArgs) > 0 {
		c.addError(e.Pos, ErrInvalidCall, "class %q does not support constructor arguments; instantiate with %s() and assign fields directly", cls.Name, cls.Name)
		for _, arg := range e.Args {
			c.checkExpr(arg, sc, nil)
		}
		for _, kw := range e.KwArgs {
			c.checkExpr(kw.Value, sc, nil)
		}
	}
	return &Type{Kind: KindClass, Namespace: cls.Namespace, Name: cls.Name, TSName: tsName}
}

func (c *Checker) checkFuncCall(e *ast.CallExpr, fn *FuncInfo, sc *scope) *Type {
	if len(e.KwArgs) > 0 {
		c.addError(e.Pos, ErrUnsupportedConstruct, "keyword arguments in call to function %q are not supported", fn.Name)
	}
	if len(e.Args) != len(fn.Params) {
		c.addError(e.Pos, ErrInvalidCall, "function %q expects %d argument(s), got %d", fn.Name, len(fn.Params), len(e.Args))
	} else {
		for i, arg := range e.Args {
			at := c.checkExpr(arg, sc, fn.Params[i].Type)
			if at.Kind != KindUnknown && fn.Params[i].Type.Kind != KindUnknown {
				if !at.AssignableTo(fn.Params[i].Type) {
					c.addError(arg.Position(), ErrTypeMismatch, "argument %d (%s) to %q expects %s, got %s", i+1, fn.Params[i].Name, fn.Name, fn.Params[i].Type.String(), at.String())
				} else if fn.Params[i].Type.Kind == KindOptional && at.Kind != KindOptional && at.Kind != KindNone {
					c.checked.WrapOptional[arg] = true
				}
			}
		}
	}
	return fn.ReturnType
}

func (c *Checker) checkCallExpr(e *ast.CallExpr, sc *scope, expected *Type) *Type {
	// Namespace call (mod.func(...) or mod.Class(...)) or method call (obj.method(...))
	if attr, ok := e.Callee.(*ast.AttrExpr); ok {
		if nsIdent, ok := attr.Object.(*ast.IdentExpr); ok {
			if dep, isNS := c.checked.NamespaceMap[nsIdent.Name]; isNS {
				if cls, ok := dep.Classes[attr.Attr]; ok {
					c.checked.NamespaceExprRef[attr] = cls.Name
					c.checked.NamespaceExprRefs[attr] = SymbolRef{Namespace: cls.Namespace, Name: cls.Name}
					return c.checkClassConstructorCall(e, cls, sc, nsIdent.Name+"."+attr.Attr)
				}
				if fn, ok := dep.Funcs[attr.Attr]; ok {
					c.checked.NamespaceExprRef[attr] = fn.Name
					c.checked.NamespaceExprRefs[attr] = SymbolRef{Namespace: fn.Namespace, Name: fn.Name}
					return c.checkFuncCall(e, fn, sc)
				}
				c.addError(attr.Pos, ErrUndefinedSymbol, "module %q has no exported function or class %q", nsIdent.Name, attr.Attr)
				return TypeUnknown
			}
		}
		return c.checkMethodCall(e, attr, sc)
	}

	// Direct function / built-in / class constructor call
	id, ok := e.Callee.(*ast.IdentExpr)
	if !ok {
		c.addError(e.Pos, ErrInvalidCall, "call target must be a function, class constructor, or method")
		return TypeUnknown
	}

	if reason, forbidden := forbiddenBuiltins[id.Name]; forbidden {
		c.addError(e.Pos, ErrForbiddenBuiltin, "calling %q is forbidden: %s", id.Name, reason)
		return TypeUnknown
	}

	// Built-in functions
	switch id.Name {
	case "set":
		if len(e.KwArgs) > 0 || len(e.Args) > 1 {
			c.addError(e.Pos, ErrInvalidCall, "set() takes 0 or 1 positional argument")
			return TypeUnknown
		}
		if len(e.Args) == 0 {
			if expected != nil && expected.Kind == KindSet {
				return expected
			}
			c.addError(e.Pos, ErrMissingTypeAnnot, "empty set() call requires an explicit type annotation (e.g., s: set[str] = set())")
			return TypeUnknown
		}
		argT := c.checkExpr(e.Args[0], sc, nil)
		switch argT.Kind {
		case KindList, KindSet:
			if !argT.ElemType.IsHashable() {
				c.addError(e.Args[0].Position(), ErrUnhashableType, "set element type %q is not hashable", argT.ElemType.String())
			}
			return SetOf(argT.ElemType)
		case KindUnknown:
			return TypeUnknown
		default:
			c.addError(e.Args[0].Position(), ErrTypeMismatch, "set() argument must be a list or set, got %s", argT.String())
			return TypeUnknown
		}
	case "list":
		if len(e.KwArgs) > 0 || len(e.Args) > 1 {
			c.addError(e.Pos, ErrInvalidCall, "list() takes 0 or 1 positional argument")
			return TypeUnknown
		}
		if len(e.Args) == 0 {
			if expected != nil && expected.Kind == KindList {
				return expected
			}
			c.addError(e.Pos, ErrMissingTypeAnnot, "empty list() call requires an explicit type annotation")
			return TypeUnknown
		}
		argT := c.checkExpr(e.Args[0], sc, nil)
		switch argT.Kind {
		case KindList, KindSet:
			return ListOf(argT.ElemType)
		case KindDict:
			return ListOf(argT.KeyType)
		case KindUnknown:
			return TypeUnknown
		default:
			c.addError(e.Args[0].Position(), ErrTypeMismatch, "list() argument must be iterable, got %s", argT.String())
			return TypeUnknown
		}
	case "dict":
		if len(e.KwArgs) > 0 || len(e.Args) > 0 {
			c.addError(e.Pos, ErrInvalidCall, "dict() only supports 0 arguments")
			return TypeUnknown
		}
		if expected != nil && expected.Kind == KindDict {
			return expected
		}
		c.addError(e.Pos, ErrMissingTypeAnnot, "empty dict() call requires an explicit type annotation")
		return TypeUnknown
	case "len":
		if len(e.KwArgs) > 0 || len(e.Args) != 1 {
			c.addError(e.Pos, ErrInvalidCall, "len() requires exactly 1 argument")
			return TypeInt
		}
		argT := c.checkExpr(e.Args[0], sc, nil)
		switch argT.Kind {
		case KindList, KindSet, KindDict, KindStr, KindUnknown:
			return TypeInt
		default:
			c.addError(e.Args[0].Position(), ErrTypeMismatch, "len() cannot be applied to type %s", argT.String())
			return TypeInt
		}
	case "range":
		if len(e.KwArgs) > 0 || len(e.Args) < 1 || len(e.Args) > 3 {
			c.addError(e.Pos, ErrInvalidCall, "range() takes 1 to 3 int arguments")
			return ListOf(TypeInt)
		}
		for _, a := range e.Args {
			at := c.checkExpr(a, sc, TypeInt)
			if at.Kind != KindUnknown && at.Kind != KindInt {
				c.addError(a.Position(), ErrTypeMismatch, "range() arguments must be int, got %s", at.String())
			}
		}
		return ListOf(TypeInt)
	case "str":
		if len(e.KwArgs) > 0 || len(e.Args) != 1 {
			c.addError(e.Pos, ErrInvalidCall, "str() requires exactly 1 argument")
			return TypeStr
		}
		c.checkExpr(e.Args[0], sc, nil)
		return TypeStr
	case "int":
		if len(e.KwArgs) > 0 || len(e.Args) != 1 {
			c.addError(e.Pos, ErrInvalidCall, "int() requires exactly 1 argument")
			return TypeInt
		}
		c.checkExpr(e.Args[0], sc, nil)
		return TypeInt
	case "float":
		if len(e.KwArgs) > 0 || len(e.Args) != 1 {
			c.addError(e.Pos, ErrInvalidCall, "float() requires exactly 1 argument")
			return TypeFloat
		}
		c.checkExpr(e.Args[0], sc, nil)
		return TypeFloat
	case "bool":
		if len(e.KwArgs) > 0 || len(e.Args) != 1 {
			c.addError(e.Pos, ErrInvalidCall, "bool() requires exactly 1 argument")
			return TypeBool
		}
		argT := c.checkExpr(e.Args[0], sc, nil)
		if argT.Kind != KindUnknown && !argT.IsTruthyCompatible() {
			c.addError(e.Args[0].Position(), ErrTypeMismatch, "bool() cannot convert type %s", argT.String())
		}
		return TypeBool
	case "min", "max":
		if len(e.KwArgs) > 0 || len(e.Args) != 2 {
			c.addError(e.Pos, ErrInvalidCall, "%s() requires exactly 2 arguments", id.Name)
			return TypeUnknown
		}
		t1 := c.checkExpr(e.Args[0], sc, nil)
		t2 := c.checkExpr(e.Args[1], sc, t1)
		if t1.Kind != KindUnknown && t2.Kind != KindUnknown {
			if !t1.Equals(t2) || !t1.IsOrdered() {
				c.addError(e.Pos, ErrTypeMismatch, "%s() requires two matching ordered arguments, got %s and %s", id.Name, t1.String(), t2.String())
			}
		}
		return t1
	case "abs":
		if len(e.KwArgs) > 0 || len(e.Args) != 1 {
			c.addError(e.Pos, ErrInvalidCall, "abs() requires exactly 1 argument")
			return TypeUnknown
		}
		at := c.checkExpr(e.Args[0], sc, nil)
		if at.Kind == KindComplex {
			return TypeFloat
		}
		if at.Kind != KindUnknown && !at.IsNumeric() {
			c.addError(e.Args[0].Position(), ErrTypeMismatch, "abs() requires a numeric argument, got %s", at.String())
		}
		return at
	case "complex":
		if len(e.KwArgs) > 0 || len(e.Args) < 1 || len(e.Args) > 2 {
			c.addError(e.Pos, ErrInvalidCall, "complex() takes 1 or 2 numeric arguments")
			return TypeComplex
		}
		for _, a := range e.Args {
			at := c.checkExpr(a, sc, TypeFloat)
			if at.Kind != KindUnknown && !at.IsNumeric() {
				c.addError(a.Position(), ErrTypeMismatch, "complex() arguments must be int or float, got %s", at.String())
			}
		}
		return TypeComplex
	case "sum":
		if len(e.KwArgs) > 0 || len(e.Args) != 1 {
			c.addError(e.Pos, ErrInvalidCall, "sum() requires exactly 1 list argument")
			return TypeUnknown
		}
		at := c.checkExpr(e.Args[0], sc, nil)
		if at.Kind == KindUnknown {
			return TypeUnknown
		}
		if (at.Kind != KindList && at.Kind != KindSet) || !at.ElemType.IsNumberOrComplex() {
			c.addError(e.Args[0].Position(), ErrTypeMismatch, "sum() requires a list or set of numbers, got %s", at.String())
			return TypeUnknown
		}
		return at.ElemType
	}

	// Class constructor call: Asset(id="a1", parent_id="") or Asset("a1", "")
	if cls, ok := c.checked.Classes[id.Name]; ok {
		tsName := c.checked.ImportedTSNames[id.Name]
		return c.checkClassConstructorCall(e, cls, sc, tsName)
	}

	// User-defined function call
	if fn, ok := c.checked.Funcs[id.Name]; ok {
		return c.checkFuncCall(e, fn, sc)
	}

	c.addError(e.Pos, ErrUndefinedSymbol, "undefined function or built-in %q", id.Name)
	return TypeUnknown
}

func (c *Checker) checkMethodCall(e *ast.CallExpr, attr *ast.AttrExpr, sc *scope) *Type {
	if len(e.KwArgs) > 0 {
		c.addError(e.Pos, ErrUnsupportedConstruct, "keyword arguments in method call .%s() are not supported", attr.Attr)
	}
	objType := c.checkExpr(attr.Object, sc, nil)
	if objType.Kind == KindUnknown {
		for _, a := range e.Args {
			c.checkExpr(a, sc, nil)
		}
		return TypeUnknown
	}

	switch objType.Kind {
	case KindList:
		switch attr.Attr {
		case "append":
			if len(e.Args) != 1 {
				c.addError(e.Pos, ErrInvalidCall, "list.append() requires exactly 1 argument")
				return TypeNone
			}
			at := c.checkExpr(e.Args[0], sc, objType.ElemType)
			if at.Kind != KindUnknown && !at.Equals(objType.ElemType) {
				c.addError(e.Args[0].Position(), ErrTypeMismatch, "list.append() expects %s, got %s", objType.ElemType.String(), at.String())
			}
			return TypeNone
		case "extend":
			if len(e.Args) != 1 {
				c.addError(e.Pos, ErrInvalidCall, "list.extend() requires exactly 1 argument")
				return TypeNone
			}
			at := c.checkExpr(e.Args[0], sc, objType)
			if at.Kind != KindUnknown {
				if (at.Kind != KindList && at.Kind != KindSet) || !at.ElemType.Equals(objType.ElemType) {
					c.addError(e.Args[0].Position(), ErrTypeMismatch, "list.extend() expects iterable of %s, got %s", objType.ElemType.String(), at.String())
				}
			}
			return TypeNone
		case "pop":
			if len(e.Args) != 0 {
				c.addError(e.Pos, ErrInvalidCall, "list.pop() currently supports 0 arguments")
			}
			return objType.ElemType
		case "clear":
			if len(e.Args) != 0 {
				c.addError(e.Pos, ErrInvalidCall, "list.clear() takes 0 arguments")
			}
			return TypeNone
		default:
			c.addError(attr.Pos, ErrUnknownMethod, "unsupported list method %q", attr.Attr)
			return TypeUnknown
		}

	case KindSet:
		switch attr.Attr {
		case "add", "discard", "remove":
			if len(e.Args) != 1 {
				c.addError(e.Pos, ErrInvalidCall, "set.%s() requires exactly 1 argument", attr.Attr)
				return TypeNone
			}
			at := c.checkExpr(e.Args[0], sc, objType.ElemType)
			if at.Kind != KindUnknown && !at.Equals(objType.ElemType) {
				c.addError(e.Args[0].Position(), ErrTypeMismatch, "set.%s() expects %s, got %s", attr.Attr, objType.ElemType.String(), at.String())
			}
			return TypeNone
		case "update":
			if len(e.Args) != 1 {
				c.addError(e.Pos, ErrInvalidCall, "set.update() requires exactly 1 iterable argument")
				return TypeNone
			}
			at := c.checkExpr(e.Args[0], sc, ListOf(objType.ElemType))
			if at.Kind != KindUnknown {
				switch at.Kind {
				case KindList, KindSet:
					if !at.ElemType.Equals(objType.ElemType) {
						c.addError(e.Args[0].Position(), ErrTypeMismatch, "set.update() expects iterable of %s, got %s", objType.ElemType.String(), at.String())
					}
				default:
					c.addError(e.Args[0].Position(), ErrTypeMismatch, "set.update() expects a list or set, got %s", at.String())
				}
			}
			return TypeNone
		case "clear":
			if len(e.Args) != 0 {
				c.addError(e.Pos, ErrInvalidCall, "set.clear() takes 0 arguments")
			}
			return TypeNone
		default:
			c.addError(attr.Pos, ErrUnknownMethod, "unsupported set method %q", attr.Attr)
			return TypeUnknown
		}

	case KindDict:
		switch attr.Attr {
		case "get":
			if len(e.Args) != 2 {
				c.addError(e.Pos, ErrInvalidCall, "dict.get() requires 2 arguments (key, default) for static type safety")
				return objType.ValueType
			}
			kt := c.checkExpr(e.Args[0], sc, objType.KeyType)
			if kt.Kind != KindUnknown && !kt.Equals(objType.KeyType) {
				c.addError(e.Args[0].Position(), ErrTypeMismatch, "dict.get() key expects %s, got %s", objType.KeyType.String(), kt.String())
			}
			dt := c.checkExpr(e.Args[1], sc, objType.ValueType)
			if dt.Kind != KindUnknown && !dt.Equals(objType.ValueType) {
				c.addError(e.Args[1].Position(), ErrTypeMismatch, "dict.get() default expects %s, got %s", objType.ValueType.String(), dt.String())
			}
			return objType.ValueType
		case "setdefault":
			if len(e.Args) != 2 {
				c.addError(e.Pos, ErrInvalidCall, "dict.setdefault() requires 2 arguments (key, default)")
				return objType.ValueType
			}
			kt := c.checkExpr(e.Args[0], sc, objType.KeyType)
			if kt.Kind != KindUnknown && !kt.Equals(objType.KeyType) {
				c.addError(e.Args[0].Position(), ErrTypeMismatch, "dict.setdefault() key expects %s, got %s", objType.KeyType.String(), kt.String())
			}
			dt := c.checkExpr(e.Args[1], sc, objType.ValueType)
			if dt.Kind != KindUnknown && !dt.Equals(objType.ValueType) {
				c.addError(e.Args[1].Position(), ErrTypeMismatch, "dict.setdefault() default expects %s, got %s", objType.ValueType.String(), dt.String())
			}
			return objType.ValueType
		case "keys":
			if len(e.Args) != 0 {
				c.addError(e.Pos, ErrInvalidCall, "dict.keys() takes 0 arguments")
			}
			return ListOf(objType.KeyType)
		case "values":
			if len(e.Args) != 0 {
				c.addError(e.Pos, ErrInvalidCall, "dict.values() takes 0 arguments")
			}
			return ListOf(objType.ValueType)
		case "pop":
			if len(e.Args) != 1 {
				c.addError(e.Pos, ErrInvalidCall, "dict.pop() requires 1 key argument")
				return objType.ValueType
			}
			kt := c.checkExpr(e.Args[0], sc, objType.KeyType)
			if kt.Kind != KindUnknown && !kt.Equals(objType.KeyType) {
				c.addError(e.Args[0].Position(), ErrTypeMismatch, "dict.pop() key expects %s, got %s", objType.KeyType.String(), kt.String())
			}
			return objType.ValueType
		default:
			c.addError(attr.Pos, ErrUnknownMethod, "unsupported dict method %q", attr.Attr)
			return TypeUnknown
		}

	case KindInt:
		switch attr.Attr {
		case "bit_length":
			if len(e.Args) != 0 {
				c.addError(e.Pos, ErrInvalidCall, "int.bit_length() takes 0 arguments")
			}
			return TypeInt
		default:
			c.addError(attr.Pos, ErrUnknownMethod, "unsupported int method %q", attr.Attr)
			return TypeUnknown
		}

	case KindStr:
		switch attr.Attr {
		case "startswith", "endswith":
			if len(e.Args) != 1 {
				c.addError(e.Pos, ErrInvalidCall, "str.%s() requires 1 str argument", attr.Attr)
				return TypeBool
			}
			at := c.checkExpr(e.Args[0], sc, TypeStr)
			if at.Kind != KindUnknown && at.Kind != KindStr {
				c.addError(e.Args[0].Position(), ErrTypeMismatch, "str.%s() expects str, got %s", attr.Attr, at.String())
			}
			return TypeBool
		case "lower", "upper", "strip":
			if len(e.Args) != 0 {
				c.addError(e.Pos, ErrInvalidCall, "str.%s() takes 0 arguments", attr.Attr)
			}
			return TypeStr
		case "split":
			if len(e.Args) != 1 {
				c.addError(e.Pos, ErrInvalidCall, "str.split() requires 1 separator str argument")
				return ListOf(TypeStr)
			}
			at := c.checkExpr(e.Args[0], sc, TypeStr)
			if at.Kind != KindUnknown && at.Kind != KindStr {
				c.addError(e.Args[0].Position(), ErrTypeMismatch, "str.split() expects str, got %s", at.String())
			}
			return ListOf(TypeStr)
		case "replace":
			if len(e.Args) != 2 {
				c.addError(e.Pos, ErrInvalidCall, "str.replace() requires 2 str arguments")
				return TypeStr
			}
			for _, a := range e.Args {
				at := c.checkExpr(a, sc, TypeStr)
				if at.Kind != KindUnknown && at.Kind != KindStr {
					c.addError(a.Position(), ErrTypeMismatch, "str.replace() expects str, got %s", at.String())
				}
			}
			return TypeStr
		default:
			c.addError(attr.Pos, ErrUnknownMethod, "unsupported str method %q", attr.Attr)
			return TypeUnknown
		}

	default:
		c.addError(attr.Pos, ErrUnknownMethod, "type %s has no method %q", objType.String(), attr.Attr)
		return TypeUnknown
	}
}

func parseBindPayload(payload string) (map[string]string, error) {
	s := strings.TrimSpace(payload)
	if s == "" {
		return nil, fmt.Errorf("empty # lomorf:bind directive (expected go=\"...\" and/or ts=\"...\")")
	}

	out := make(map[string]string)
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}

		// Parse key
		keyStart := i
		for i < len(s) && (s[i] == '_' || (s[i] >= 'a' && s[i] <= 'z') || (s[i] >= 'A' && s[i] <= 'Z') || (s[i] >= '0' && s[i] <= '9')) {
			i++
		}
		if i == keyStart {
			return nil, fmt.Errorf("expected key (go or ts) near %q", s[i:])
		}
		key := s[keyStart:i]
		if key != "go" && key != "ts" {
			return nil, fmt.Errorf("unknown binding key %q (only \"go\" and \"ts\" are supported)", key)
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("duplicate binding key %q", key)
		}

		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) || s[i] != '=' {
			return nil, fmt.Errorf("expected '=' after binding key %q", key)
		}
		i++
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) || (s[i] != '"' && s[i] != '\'') {
			return nil, fmt.Errorf("binding value for %q must be a quoted string", key)
		}
		quote := s[i]
		i++

		var val strings.Builder
		closed := false
		for i < len(s) {
			ch := s[i]
			i++
			if ch == '\\' {
				if i >= len(s) {
					return nil, fmt.Errorf("unterminated escape sequence in binding value for %q", key)
				}
				esc := s[i]
				i++
				switch esc {
				case '"', '\'', '\\':
					val.WriteByte(esc)
				default:
					val.WriteByte('\\')
					val.WriteByte(esc)
				}
				continue
			}
			if ch == quote {
				closed = true
				break
			}
			val.WriteByte(ch)
		}
		if !closed {
			return nil, fmt.Errorf("unterminated quoted string for binding key %q", key)
		}

		if i < len(s) && s[i] != ' ' && s[i] != '\t' {
			return nil, fmt.Errorf("unexpected trailing characters %q after value for %q", s[i:], key)
		}
		out[key] = val.String()
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("empty # lomorf:bind directive (expected go=\"...\" and/or ts=\"...\")")
	}
	return out, nil
}

func (c *Checker) mergeBindDirectives(directives []ast.Directive) (goVal, tsVal string, hasGo, hasTS bool) {
	for _, d := range directives {
		kv, err := parseBindPayload(d.Payload)
		if err != nil {
			c.addError(d.Pos, ErrInvalidBinding, "%v", err)
			continue
		}
		if v, ok := kv["go"]; ok {
			if hasGo {
				c.addError(d.Pos, ErrInvalidBinding, "duplicate \"go\" binding directive")
			} else {
				hasGo = true
				goVal = v
			}
		}
		if v, ok := kv["ts"]; ok {
			if hasTS {
				c.addError(d.Pos, ErrInvalidBinding, "duplicate \"ts\" binding directive")
			} else {
				hasTS = true
				tsVal = v
			}
		}
	}
	return goVal, tsVal, hasGo, hasTS
}

func defaultGoExportedName(name string) string {
	parts := strings.Split(name, "_")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		runes := []rune(p)
		runes[0] = unicode.ToUpper(runes[0])
		b.WriteString(string(runes))
	}
	res := b.String()
	if res == "" {
		return "Exported"
	}
	return res
}

func parseGoTypeBinding(raw, className string) (*GoTypeBinding, error) {
	rest := raw
	isPtr := false
	if strings.HasPrefix(rest, "*") {
		isPtr = true
		rest = rest[1:]
	}
	if rest == "" {
		return nil, fmt.Errorf("go binding cannot be empty")
	}
	if strings.Count(rest, ":") > 1 {
		return nil, fmt.Errorf("go binding %q must contain at most one ':' separating import path and type name", raw)
	}

	var importPath, typeName string
	if idx := strings.IndexByte(rest, ':'); idx >= 0 {
		importPath = rest[:idx]
		typeName = rest[idx+1:]
	} else {
		importPath = rest
		typeName = ""
	}

	if typeName == "" {
		typeName = defaultGoExportedName(className)
	}
	if !isValidGoIdent(typeName) {
		return nil, fmt.Errorf("invalid Go type name %q", typeName)
	}
	if importPath != "" {
		if strings.ContainsAny(importPath, " \t\r\n\"'`") {
			return nil, fmt.Errorf("invalid Go import path %q", importPath)
		}
		if !isExportedGoIdent(typeName) {
			return nil, fmt.Errorf("Go type name %q from external package %q must be exported (start with an uppercase letter)", typeName, importPath)
		}
	}

	return &GoTypeBinding{
		ImportPath: importPath,
		TypeName:   typeName,
		IsPointer:  isPtr,
	}, nil
}

func parseTSTypeBinding(raw, className string) (*TSTypeBinding, error) {
	if raw == "" {
		return nil, fmt.Errorf("ts binding cannot be empty")
	}
	if strings.Count(raw, ":") > 1 {
		return nil, fmt.Errorf("ts binding %q must contain at most one ':' separating module path and type name", raw)
	}

	var importPath, typeName string
	if idx := strings.IndexByte(raw, ':'); idx >= 0 {
		importPath = raw[:idx]
		typeName = raw[idx+1:]
	} else {
		importPath = raw
		typeName = ""
	}

	if typeName == "" {
		typeName = className
	}
	if !isValidTSIdent(typeName) {
		return nil, fmt.Errorf("invalid TypeScript type name %q", typeName)
	}
	if importPath != "" && strings.ContainsAny(importPath, " \t\r\n\"'`") {
		return nil, fmt.Errorf("invalid TypeScript import path %q", importPath)
	}

	return &TSTypeBinding{
		ImportPath: importPath,
		TypeName:   typeName,
	}, nil
}

func isValidGoIdent(s string) bool {
	if s == "" || goReservedKeywords[s] {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return false
			}
		} else {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
				return false
			}
		}
	}
	return true
}

func isExportedGoIdent(s string) bool {
	if !isValidGoIdent(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}

func isValidTSIdent(s string) bool {
	if s == "" || tsReservedKeywords[s] {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' && r != '$' {
				return false
			}
		} else {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$' {
				return false
			}
		}
	}
	return true
}
