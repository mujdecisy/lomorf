package gogen

import (
	"fmt"
	"go/format"
	"strconv"
	"strings"
	"unicode"

	"github.com/mujdecisy/lomorf/internal/ast"
	"github.com/mujdecisy/lomorf/internal/checker"
)

var goKeywords = map[string]bool{
	"break": true, "default": true, "func": true, "interface": true, "select": true,
	"case": true, "defer": true, "go": true, "map": true, "struct": true,
	"chan": true, "else": true, "goto": true, "package": true, "switch": true,
	"const": true, "fallthrough": true, "if": true, "range": true, "type": true,
	"continue": true, "for": true, "import": true, "return": true, "var": true,
}

type Generator struct {
	cm          *checker.CheckedModule
	pkgName     string
	buf         strings.Builder
	indent      int
	helpers     map[string]bool
	imports     map[string]bool
	localVars   map[string]bool
	hoistedVars map[string]bool
	curFunc     *checker.FuncInfo
	tempCounter int
}

func Generate(cm *checker.CheckedModule, pkgName string) (string, error) {
	if pkgName == "" {
		pkgName = "transpiled"
	}
	g := &Generator{
		cm:      cm,
		pkgName: pkgName,
		helpers: make(map[string]bool),
		imports: make(map[string]bool),
	}

	var bodyBuf strings.Builder
	g.buf = bodyBuf

	// Emit structs
	for _, cls := range cm.ClassOrder {
		g.emitClass(cls)
		g.writeLine("")
	}

	// Emit top-level globals / constants
	emittedGlobal := false
	for _, stmt := range cm.Module.Stmts {
		if assign, ok := stmt.(*ast.AssignStmt); ok {
			g.emitGlobal(assign)
			emittedGlobal = true
		}
	}
	if emittedGlobal {
		g.writeLine("")
	}

	// Emit functions
	for _, fn := range cm.FuncOrder {
		g.emitFunc(fn)
		g.writeLine("")
	}

	body := g.buf.String()

	// Assemble final file with header, needed imports, body, and needed helpers
	var out strings.Builder
	fmt.Fprintf(&out, "package %s\n\n", g.pkgName)

	if len(g.imports) > 0 {
		out.WriteString("import (\n")
		for _, imp := range []string{"fmt", "math", "math/bits", "math/cmplx", "strconv", "strings"} {
			if g.imports[imp] {
				fmt.Fprintf(&out, "\t%q\n", imp)
			}
		}
		out.WriteString(")\n\n")
	}

	out.WriteString(body)
	out.WriteString(g.emitHelpers())

	formatted, err := format.Source([]byte(out.String()))
	if err != nil {
		return out.String(), fmt.Errorf("gofmt failed on generated Go code: %w\n%s", err, out.String())
	}
	return string(formatted), nil
}

func (g *Generator) nextTemp(prefix string) string {
	g.tempCounter++
	return fmt.Sprintf("_%s%d", prefix, g.tempCounter)
}

func (g *Generator) writeIndent() {
	for i := 0; i < g.indent; i++ {
		g.buf.WriteByte('\t')
	}
}

func (g *Generator) writeLine(line string) {
	if line == "" {
		g.buf.WriteByte('\n')
		return
	}
	g.writeIndent()
	g.buf.WriteString(line)
	g.buf.WriteByte('\n')
}

func toExportedGoName(name string) string {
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

func toLocalGoName(name string) string {
	if name == "_" {
		return "_"
	}
	parts := strings.Split(name, "_")
	var b strings.Builder
	first := true
	for _, p := range parts {
		if p == "" {
			continue
		}
		runes := []rune(p)
		if first {
			runes[0] = unicode.ToLower(runes[0])
			first = false
		} else {
			runes[0] = unicode.ToUpper(runes[0])
		}
		b.WriteString(string(runes))
	}
	res := b.String()
	if res == "" {
		res = "v"
	}
	if goKeywords[res] {
		res += "_"
	}
	return res
}

func (g *Generator) goType(t *checker.Type) string {
	if t == nil {
		return "any"
	}
	switch t.Kind {
	case checker.KindStr:
		return "string"
	case checker.KindInt:
		return "int"
	case checker.KindFloat:
		return "float64"
	case checker.KindComplex:
		return "complex128"
	case checker.KindBool:
		return "bool"
	case checker.KindNone:
		return ""
	case checker.KindList:
		return "[]" + g.goType(t.ElemType)
	case checker.KindSet:
		return fmt.Sprintf("map[%s]struct{}", g.goType(t.ElemType))
	case checker.KindDict:
		return fmt.Sprintf("map[%s]%s", g.goType(t.KeyType), g.goType(t.ValueType))
	case checker.KindTuple:
		parts := make([]string, len(t.ElemTypes))
		for i, et := range t.ElemTypes {
			parts[i] = g.goType(et)
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case checker.KindClass:
		return toExportedGoName(t.Name)
	case checker.KindOptional:
		return "*" + g.goType(t.ElemType)
	default:
		return "any"
	}
}

func (g *Generator) emitClass(cls *checker.ClassInfo) {
	g.writeLine(fmt.Sprintf("type %s struct {", toExportedGoName(cls.Name)))
	g.indent++
	for _, f := range cls.Fields {
		g.writeLine(fmt.Sprintf("%s %s", toExportedGoName(f.Name), g.goType(f.Type)))
	}
	g.indent--
	g.writeLine("}")
}

func (g *Generator) emitGlobal(s *ast.AssignStmt) {
	id, ok := s.Target.(*ast.IdentExpr)
	if !ok {
		return
	}
	name := toExportedGoName(id.Name)
	t := g.cm.Globals[id.Name]

	if s.Value == nil {
		g.writeLine(fmt.Sprintf("var %s %s", name, g.goType(t)))
		return
	}

	valCode := g.emitExpr(s.Value, t)
	if isGoConstExpr(s.Value, t) {
		g.writeLine(fmt.Sprintf("const %s %s = %s", name, g.goType(t), valCode))
	} else {
		g.writeLine(fmt.Sprintf("var %s = %s", name, valCode))
	}
}

func isGoConstExpr(expr ast.Expr, t *checker.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case checker.KindStr, checker.KindInt, checker.KindFloat, checker.KindBool:
	default:
		return false
	}
	switch expr.(type) {
	case *ast.StringLit, *ast.IntLit, *ast.FloatLit, *ast.BoolLit:
		return true
	default:
		return false
	}
}

func (g *Generator) emitFunc(fn *checker.FuncInfo) {
	g.curFunc = fn
	g.localVars = make(map[string]bool)
	g.hoistedVars = make(map[string]bool)
	g.tempCounter = 0

	var params []string
	for _, p := range fn.Params {
		g.localVars[p.Name] = true
		params = append(params, fmt.Sprintf("%s %s", toLocalGoName(p.Name), g.goType(p.Type)))
	}

	retSig := ""
	if fn.ReturnType.Kind != checker.KindNone {
		retSig = " " + g.goType(fn.ReturnType)
	}

	g.writeLine(fmt.Sprintf("func %s(%s)%s {", toExportedGoName(fn.Name), strings.Join(params, ", "), retSig))
	g.indent++

	for _, hv := range g.cm.HoistedVars[fn.Decl] {
		g.hoistedVars[hv.Name] = true
		g.localVars[hv.Name] = true
		g.writeLine(fmt.Sprintf("var %s %s", toLocalGoName(hv.Name), g.goType(hv.Type)))
	}

	for _, stmt := range fn.Decl.Body {
		g.emitStmt(stmt)
	}

	g.indent--
	g.writeLine("}")
	g.curFunc = nil
}

func (g *Generator) emitStmt(stmt ast.Stmt) {
	switch s := stmt.(type) {
	case *ast.PassStmt:
		return
	case *ast.BreakStmt:
		g.writeLine("break")
	case *ast.ContinueStmt:
		g.writeLine("continue")
	case *ast.ReturnStmt:
		if s.Value == nil {
			g.writeLine("return")
		} else if tup, ok := s.Value.(*ast.TupleLit); ok && g.curFunc.ReturnType.Kind == checker.KindTuple {
			parts := make([]string, len(tup.Elements))
			for i, el := range tup.Elements {
				parts[i] = g.emitExpr(el, g.curFunc.ReturnType.ElemTypes[i])
			}
			g.writeLine("return " + strings.Join(parts, ", "))
		} else {
			g.writeLine("return " + g.emitExpr(s.Value, g.curFunc.ReturnType))
		}
	case *ast.AssignStmt:
		g.emitAssign(s)
	case *ast.IfStmt:
		g.emitIf(s)
	case *ast.ForStmt:
		g.emitFor(s)
	case *ast.WhileStmt:
		g.writeLine(fmt.Sprintf("for %s {", g.emitCondition(s.Cond)))
		g.indent++
		for _, bodyStmt := range s.Body {
			g.emitStmt(bodyStmt)
		}
		g.indent--
		g.writeLine("}")
	case *ast.ExprStmt:
		g.emitExprStmt(s.Expr)
	}
}

func (g *Generator) emitAssign(s *ast.AssignStmt) {
	switch tgt := s.Target.(type) {
	case *ast.IdentExpr:
		name := toLocalGoName(tgt.Name)
		t := g.cm.ExprTypes[tgt]
		isDecl := g.cm.VarDecls[s] && !g.hoistedVars[tgt.Name]
		g.localVars[tgt.Name] = true

		if s.Value == nil {
			if isDecl {
				g.writeLine(fmt.Sprintf("var %s %s", name, g.goType(t)))
			}
			return
		}

		valCode := g.emitExpr(s.Value, t)
		if isDecl {
			g.writeLine(fmt.Sprintf("%s := %s", name, valCode))
		} else {
			g.writeLine(fmt.Sprintf("%s %s %s", name, s.Op, valCode))
		}
	default:
		lhs := g.emitExpr(s.Target, nil)
		rhs := g.emitExpr(s.Value, g.cm.ExprTypes[s.Target])
		g.writeLine(fmt.Sprintf("%s %s %s", lhs, s.Op, rhs))
	}
}

func (g *Generator) emitIf(s *ast.IfStmt) {
	g.writeLine(fmt.Sprintf("if %s {", g.emitCondition(s.Cond)))
	g.indent++
	for _, st := range s.Body {
		g.emitStmt(st)
	}
	g.indent--
	for _, elif := range s.Elifs {
		g.writeLine(fmt.Sprintf("} else if %s {", g.emitCondition(elif.Cond)))
		g.indent++
		for _, st := range elif.Body {
			g.emitStmt(st)
		}
		g.indent--
	}
	if len(s.Else) > 0 {
		g.writeLine("} else {")
		g.indent++
		for _, st := range s.Else {
			g.emitStmt(st)
		}
		g.indent--
	}
	g.writeLine("}")
}

func (g *Generator) emitFor(s *ast.ForStmt) {
	targetName := toLocalGoName(s.Target)
	prevLocal := g.localVars[s.Target]
	g.localVars[s.Target] = true

	// Special-case range(...) for clean Go for-loop when simple
	if call, ok := s.Iter.(*ast.CallExpr); ok {
		if id, ok := call.Callee.(*ast.IdentExpr); ok && id.Name == "range" {
			loopVar := targetName
			if loopVar == "_" {
				loopVar = g.nextTemp("i")
			}
			if len(call.Args) == 1 {
				endExpr := g.emitExpr(call.Args[0], checker.TypeInt)
				g.writeLine(fmt.Sprintf("for %s := 0; %s < %s; %s++ {", loopVar, loopVar, endExpr, loopVar))
				g.indent++
				for _, st := range s.Body {
					g.emitStmt(st)
				}
				g.indent--
				g.writeLine("}")
				g.localVars[s.Target] = prevLocal
				return
			}
			if len(call.Args) == 2 {
				startExpr := g.emitExpr(call.Args[0], checker.TypeInt)
				endExpr := g.emitExpr(call.Args[1], checker.TypeInt)
				g.writeLine(fmt.Sprintf("for %s := %s; %s < %s; %s++ {", loopVar, startExpr, loopVar, endExpr, loopVar))
				g.indent++
				for _, st := range s.Body {
					g.emitStmt(st)
				}
				g.indent--
				g.writeLine("}")
				g.localVars[s.Target] = prevLocal
				return
			}
		}
	}

	iterType := g.cm.ExprTypes[s.Iter]
	iterCode := g.emitExpr(s.Iter, nil)

	switch {
	case iterType != nil && (iterType.Kind == checker.KindSet || iterType.Kind == checker.KindDict):
		g.writeLine(fmt.Sprintf("for %s := range %s {", targetName, iterCode))
	case iterType != nil && iterType.Kind == checker.KindStr:
		rVar := g.nextTemp("r")
		g.writeLine(fmt.Sprintf("for _, %s := range %s {", rVar, iterCode))
		g.indent++
		g.writeLine(fmt.Sprintf("%s := string(%s)", targetName, rVar))
		for _, st := range s.Body {
			g.emitStmt(st)
		}
		g.indent--
		g.writeLine("}")
		g.localVars[s.Target] = prevLocal
		return
	default:
		g.writeLine(fmt.Sprintf("for _, %s := range %s {", targetName, iterCode))
	}

	g.indent++
	for _, st := range s.Body {
		g.emitStmt(st)
	}
	g.indent--
	g.writeLine("}")
	g.localVars[s.Target] = prevLocal
}

func (g *Generator) emitExprStmt(expr ast.Expr) {
	if call, ok := expr.(*ast.CallExpr); ok {
		if attr, ok := call.Callee.(*ast.AttrExpr); ok {
			objType := g.cm.ExprTypes[attr.Object]

			// Optimize: dict.setdefault(k, []).append(v) -> dict[k] = append(dict[k], v)
			if attr.Attr == "append" && objType != nil && objType.Kind == checker.KindList && len(call.Args) == 1 {
				if innerCall, ok := attr.Object.(*ast.CallExpr); ok {
					if innerAttr, ok := innerCall.Callee.(*ast.AttrExpr); ok && innerAttr.Attr == "setdefault" && len(innerCall.Args) == 2 {
						if isEmptySeqLit(innerCall.Args[1]) {
							dictCode := g.emitExpr(innerAttr.Object, nil)
							keyCode := g.emitExpr(innerCall.Args[0], nil)
							valCode := g.emitExpr(call.Args[0], objType.ElemType)
							g.writeLine(fmt.Sprintf("%s[%s] = append(%s[%s], %s)", dictCode, keyCode, dictCode, keyCode, valCode))
							return
						}
					}
				}
				listCode := g.emitExpr(attr.Object, nil)
				valCode := g.emitExpr(call.Args[0], objType.ElemType)
				g.writeLine(fmt.Sprintf("%s = append(%s, %s)", listCode, listCode, valCode))
				return
			}

			if objType != nil && objType.Kind == checker.KindList {
				switch attr.Attr {
				case "extend":
					listCode := g.emitExpr(attr.Object, nil)
					argType := g.cm.ExprTypes[call.Args[0]]
					argCode := g.emitExpr(call.Args[0], nil)
					if argType != nil && argType.Kind == checker.KindSet {
						itemVar := g.nextTemp("item")
						g.writeLine(fmt.Sprintf("for %s := range %s {", itemVar, argCode))
						g.indent++
						g.writeLine(fmt.Sprintf("%s = append(%s, %s)", listCode, listCode, itemVar))
						g.indent--
						g.writeLine("}")
					} else {
						g.writeLine(fmt.Sprintf("%s = append(%s, %s...)", listCode, listCode, argCode))
					}
					return
				case "clear":
					listCode := g.emitExpr(attr.Object, nil)
					g.writeLine(fmt.Sprintf("%s = %s[:0]", listCode, listCode))
					return
				}
			}

			if objType != nil && objType.Kind == checker.KindSet {
				setCode := g.emitExpr(attr.Object, nil)
				switch attr.Attr {
				case "add":
					valCode := g.emitExpr(call.Args[0], objType.ElemType)
					g.writeLine(fmt.Sprintf("%s[%s] = struct{}{}", setCode, valCode))
					return
				case "discard", "remove":
					valCode := g.emitExpr(call.Args[0], objType.ElemType)
					g.writeLine(fmt.Sprintf("delete(%s, %s)", setCode, valCode))
					return
				case "update":
					argType := g.cm.ExprTypes[call.Args[0]]
					argCode := g.emitExpr(call.Args[0], nil)
					itemVar := g.nextTemp("item")
					if argType != nil && argType.Kind == checker.KindSet {
						g.writeLine(fmt.Sprintf("for %s := range %s {", itemVar, argCode))
					} else {
						g.writeLine(fmt.Sprintf("for _, %s := range %s {", itemVar, argCode))
					}
					g.indent++
					g.writeLine(fmt.Sprintf("%s[%s] = struct{}{}", setCode, itemVar))
					g.indent--
					g.writeLine("}")
					return
				case "clear":
					g.writeLine(fmt.Sprintf("clear(%s)", setCode))
					return
				}
			}
		}
	}

	g.writeLine(g.emitExpr(expr, nil))
}

func (g *Generator) emitCondition(expr ast.Expr) string {
	// Simplify `not x` cleanly for truthy types
	if un, ok := expr.(*ast.UnaryExpr); ok && un.Op == "not" {
		return g.emitNegatedCondition(un.Operand)
	}
	if bin, ok := expr.(*ast.BinaryExpr); ok {
		if bin.Op == "and" {
			return fmt.Sprintf("(%s && %s)", g.emitCondition(bin.Left), g.emitCondition(bin.Right))
		}
		if bin.Op == "or" {
			return fmt.Sprintf("(%s || %s)", g.emitCondition(bin.Left), g.emitCondition(bin.Right))
		}
	}
	t := g.cm.ExprTypes[expr]
	code := g.emitExpr(expr, nil)
	if t == nil {
		return code
	}
	switch t.Kind {
	case checker.KindBool:
		return code
	case checker.KindStr:
		return fmt.Sprintf("%s != \"\"", code)
	case checker.KindInt, checker.KindFloat:
		return fmt.Sprintf("%s != 0", code)
	case checker.KindList, checker.KindSet, checker.KindDict:
		return fmt.Sprintf("len(%s) > 0", code)
	case checker.KindOptional:
		return fmt.Sprintf("%s != nil", code)
	default:
		return code
	}
}

func (g *Generator) emitNegatedCondition(expr ast.Expr) string {
	t := g.cm.ExprTypes[expr]
	code := g.emitExpr(expr, nil)
	if t == nil {
		return "!(" + code + ")"
	}
	switch t.Kind {
	case checker.KindBool:
		if _, isBin := expr.(*ast.BinaryExpr); isBin {
			return "!(" + code + ")"
		}
		return "!" + code
	case checker.KindStr:
		return fmt.Sprintf("%s == \"\"", code)
	case checker.KindInt, checker.KindFloat:
		return fmt.Sprintf("%s == 0", code)
	case checker.KindList, checker.KindSet, checker.KindDict:
		return fmt.Sprintf("len(%s) == 0", code)
	case checker.KindOptional:
		return fmt.Sprintf("%s == nil", code)
	default:
		return "!(" + code + ")"
	}
}

func (g *Generator) emitExpr(expr ast.Expr, expected *checker.Type) string {
	code := g.emitExprCore(expr, expected)
	if g.cm.DerefExprs[expr] {
		code = "*" + code
	}
	if g.cm.WrapOptional[expr] {
		g.helpers["ptr"] = true
		code = fmt.Sprintf("_ptr(%s)", code)
	}
	return code
}

func (g *Generator) emitExprCore(expr ast.Expr, expected *checker.Type) string {
	t := g.cm.ExprTypes[expr]
	if t == nil || t.Kind == checker.KindUnknown {
		t = expected
	}

	switch e := expr.(type) {
	case *ast.IntLit:
		return e.Value
	case *ast.FloatLit:
		return e.Value
	case *ast.ImagLit:
		return fmt.Sprintf("complex(0, %s)", e.Value)
	case *ast.StringLit:
		return strconv.Quote(e.Value)
	case *ast.BoolLit:
		if e.Value {
			return "true"
		}
		return "false"
	case *ast.NoneLit:
		return "nil"
	case *ast.IdentExpr:
		if g.localVars[e.Name] {
			return toLocalGoName(e.Name)
		}
		return toExportedGoName(e.Name)

	case *ast.ListLit:
		goT := g.goType(t)
		if len(e.Elements) == 0 {
			return goT + "{}"
		}
		var elemT *checker.Type
		if t != nil {
			elemT = t.ElemType
		}
		parts := make([]string, len(e.Elements))
		for i, el := range e.Elements {
			parts[i] = g.emitExpr(el, elemT)
		}
		return fmt.Sprintf("%s{%s}", goT, strings.Join(parts, ", "))

	case *ast.TupleLit:
		goT := g.goType(t)
		if len(e.Elements) == 0 {
			return goT + "{}"
		}
		var elemT *checker.Type
		if t != nil {
			elemT = t.ElemType
		}
		parts := make([]string, len(e.Elements))
		for i, el := range e.Elements {
			parts[i] = g.emitExpr(el, elemT)
		}
		return fmt.Sprintf("%s{%s}", goT, strings.Join(parts, ", "))

	case *ast.SetLit:
		goT := g.goType(t)
		var elemT *checker.Type
		if t != nil {
			elemT = t.ElemType
		}
		parts := make([]string, len(e.Elements))
		for i, el := range e.Elements {
			parts[i] = fmt.Sprintf("%s: {}", g.emitExpr(el, elemT))
		}
		return fmt.Sprintf("%s{%s}", goT, strings.Join(parts, ", "))

	case *ast.DictLit:
		goT := g.goType(t)
		if len(e.Entries) == 0 {
			return fmt.Sprintf("make(%s)", goT)
		}
		var kt, vt *checker.Type
		if t != nil {
			kt = t.KeyType
			vt = t.ValueType
		}
		parts := make([]string, len(e.Entries))
		for i, ent := range e.Entries {
			parts[i] = fmt.Sprintf("%s: %s", g.emitExpr(ent.Key, kt), g.emitExpr(ent.Value, vt))
		}
		return fmt.Sprintf("%s{%s}", goT, strings.Join(parts, ", "))

	case *ast.UnaryExpr:
		if e.Op == "not" {
			return g.emitNegatedCondition(e.Operand)
		}
		return fmt.Sprintf("%s%s", e.Op, g.emitExpr(e.Operand, nil))

	case *ast.BinaryExpr:
		return g.emitBinaryExpr(e)

	case *ast.AttrExpr:
		objT := g.cm.ExprTypes[e.Object]
		if objT != nil && objT.Kind == checker.KindComplex {
			if e.Attr == "real" {
				return fmt.Sprintf("real(%s)", g.emitExpr(e.Object, nil))
			}
			if e.Attr == "imag" {
				return fmt.Sprintf("imag(%s)", g.emitExpr(e.Object, nil))
			}
		}
		return fmt.Sprintf("%s.%s", g.emitExpr(e.Object, nil), toExportedGoName(e.Attr))

	case *ast.IndexExpr:
		objT := g.cm.ExprTypes[e.Object]
		objCode := g.emitExpr(e.Object, nil)
		idxCode := g.emitExpr(e.Index, nil)
		if objT != nil && objT.Kind == checker.KindStr {
			return fmt.Sprintf("string(%s[%s])", objCode, idxCode)
		}
		return fmt.Sprintf("%s[%s]", objCode, idxCode)

	case *ast.SliceExpr:
		return g.emitSliceExpr(e)

	case *ast.ListCompExpr:
		return g.emitListComp(e, t)

	case *ast.CallExpr:
		return g.emitCallExpr(e, t)

	default:
		return ""
	}
}

func (g *Generator) emitSliceExpr(e *ast.SliceExpr) string {
	objCode := g.emitExpr(e.Object, nil)
	startCode := ""
	stopCode := ""
	if e.Start != nil {
		startCode = g.emitExpr(e.Start, checker.TypeInt)
	}
	if e.Stop != nil {
		stopCode = g.emitExpr(e.Stop, checker.TypeInt)
	}
	return fmt.Sprintf("%s[%s:%s]", objCode, startCode, stopCode)
}

func (g *Generator) emitListComp(e *ast.ListCompExpr, resType *checker.Type) string {
	goListType := g.goType(resType)
	targetName := toLocalGoName(e.Target)
	prevLocal := g.localVars[e.Target]
	g.localVars[e.Target] = true

	var b strings.Builder
	fmt.Fprintf(&b, "func() %s { _res := %s{}; ", goListType, goListType)

	iterT := g.cm.ExprTypes[e.Iter]
	iterCode := g.emitExpr(e.Iter, nil)
	if iterT != nil && (iterT.Kind == checker.KindSet || iterT.Kind == checker.KindDict) {
		fmt.Fprintf(&b, "for %s := range %s { ", targetName, iterCode)
	} else {
		fmt.Fprintf(&b, "for _, %s := range %s { ", targetName, iterCode)
	}
	var elemT *checker.Type
	if resType != nil {
		elemT = resType.ElemType
	}
	elemCode := g.emitExpr(e.Elem, elemT)
	if e.Cond != nil {
		fmt.Fprintf(&b, "if %s { _res = append(_res, %s) } ", g.emitCondition(e.Cond), elemCode)
	} else {
		fmt.Fprintf(&b, "_res = append(_res, %s) ", elemCode)
	}
	b.WriteString("}; return _res }()")

	g.localVars[e.Target] = prevLocal
	return b.String()
}

func (g *Generator) coerceGoNumeric(code string, from *checker.Type, targetKind checker.TypeKind) string {
	if from == nil || from.Kind == targetKind {
		return code
	}
	switch targetKind {
	case checker.KindFloat:
		if from.Kind == checker.KindInt {
			return fmt.Sprintf("float64(%s)", code)
		}
	case checker.KindComplex:
		if from.Kind == checker.KindInt {
			return fmt.Sprintf("complex(float64(%s), 0)", code)
		}
		if from.Kind == checker.KindFloat {
			return fmt.Sprintf("complex(%s, 0)", code)
		}
	}
	return code
}

func (g *Generator) emitBinaryExpr(e *ast.BinaryExpr) string {
	switch e.Op {
	case "and":
		return fmt.Sprintf("(%s && %s)", g.emitCondition(e.Left), g.emitCondition(e.Right))
	case "or":
		return fmt.Sprintf("(%s || %s)", g.emitCondition(e.Left), g.emitCondition(e.Right))
	case "is":
		return fmt.Sprintf("(%s == %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "is not":
		return fmt.Sprintf("(%s != %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "in", "not in":
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		neg := ""
		if e.Op == "not in" {
			neg = "!"
		}
		if rt != nil {
			switch rt.Kind {
			case checker.KindSet:
				g.helpers["setHas"] = true
				return fmt.Sprintf("%s_setHas(%s, %s)", neg, rCode, lCode)
			case checker.KindList:
				g.helpers["sliceContains"] = true
				return fmt.Sprintf("%s_sliceContains(%s, %s)", neg, rCode, lCode)
			case checker.KindDict:
				g.helpers["dictHas"] = true
				return fmt.Sprintf("%s_dictHas(%s, %s)", neg, rCode, lCode)
			case checker.KindStr:
				g.imports["strings"] = true
				return fmt.Sprintf("%sstrings.Contains(%s, %s)", neg, rCode, lCode)
			}
		}
	case "+":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if lt != nil && lt.Kind == checker.KindList && rt != nil && rt.Kind == checker.KindList {
			g.helpers["sliceConcat"] = true
			return fmt.Sprintf("_sliceConcat(%s, %s)", lCode, rCode)
		}
		if lt != nil && rt != nil && (lt.Kind == checker.KindComplex || rt.Kind == checker.KindComplex) {
			return fmt.Sprintf("(%s + %s)", g.coerceGoNumeric(lCode, lt, checker.KindComplex), g.coerceGoNumeric(rCode, rt, checker.KindComplex))
		}
		if lt != nil && rt != nil && lt.Kind != rt.Kind && lt.IsNumeric() && rt.IsNumeric() {
			return fmt.Sprintf("(%s + %s)", g.coerceGoNumeric(lCode, lt, checker.KindFloat), g.coerceGoNumeric(rCode, rt, checker.KindFloat))
		}
		return fmt.Sprintf("(%s + %s)", lCode, rCode)
	case "-":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if lt != nil && rt != nil && (lt.Kind == checker.KindComplex || rt.Kind == checker.KindComplex) {
			return fmt.Sprintf("(%s - %s)", g.coerceGoNumeric(lCode, lt, checker.KindComplex), g.coerceGoNumeric(rCode, rt, checker.KindComplex))
		}
		if lt != nil && rt != nil && lt.Kind != rt.Kind && lt.IsNumeric() && rt.IsNumeric() {
			return fmt.Sprintf("(%s - %s)", g.coerceGoNumeric(lCode, lt, checker.KindFloat), g.coerceGoNumeric(rCode, rt, checker.KindFloat))
		}
		return fmt.Sprintf("(%s - %s)", lCode, rCode)
	case "*":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if lt != nil && lt.Kind == checker.KindList {
			g.helpers["sliceRepeat"] = true
			return fmt.Sprintf("_sliceRepeat(%s, %s)", lCode, rCode)
		}
		if rt != nil && rt.Kind == checker.KindList {
			g.helpers["sliceRepeat"] = true
			return fmt.Sprintf("_sliceRepeat(%s, %s)", rCode, lCode)
		}
		if lt != nil && rt != nil && (lt.Kind == checker.KindComplex || rt.Kind == checker.KindComplex) {
			return fmt.Sprintf("(%s * %s)", g.coerceGoNumeric(lCode, lt, checker.KindComplex), g.coerceGoNumeric(rCode, rt, checker.KindComplex))
		}
		if lt != nil && rt != nil && lt.Kind != rt.Kind && lt.IsNumeric() && rt.IsNumeric() {
			return fmt.Sprintf("(%s * %s)", g.coerceGoNumeric(lCode, lt, checker.KindFloat), g.coerceGoNumeric(rCode, rt, checker.KindFloat))
		}
		return fmt.Sprintf("(%s * %s)", lCode, rCode)
	case "%":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if (lt != nil && lt.Kind == checker.KindFloat) || (rt != nil && rt.Kind == checker.KindFloat) {
			g.imports["math"] = true
			g.helpers["modFloat"] = true
			return fmt.Sprintf("_modFloat(%s, %s)", g.coerceGoNumeric(lCode, lt, checker.KindFloat), g.coerceGoNumeric(rCode, rt, checker.KindFloat))
		}
		return fmt.Sprintf("(%s %% %s)", lCode, rCode)
	case "/":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if lt != nil && rt != nil && (lt.Kind == checker.KindComplex || rt.Kind == checker.KindComplex) {
			return fmt.Sprintf("(%s / %s)", g.coerceGoNumeric(lCode, lt, checker.KindComplex), g.coerceGoNumeric(rCode, rt, checker.KindComplex))
		}
		return fmt.Sprintf("(%s / %s)", g.coerceGoNumeric(lCode, lt, checker.KindFloat), g.coerceGoNumeric(rCode, rt, checker.KindFloat))
	case "//":
		return fmt.Sprintf("(%s / %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "**":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		g.imports["math"] = true
		if lt != nil && lt.Kind == checker.KindInt && rt != nil && rt.Kind == checker.KindInt {
			return fmt.Sprintf("int(math.Pow(float64(%s), float64(%s)))", lCode, rCode)
		}
		if lt != nil && lt.Kind == checker.KindInt {
			lCode = fmt.Sprintf("float64(%s)", lCode)
		}
		if rt != nil && rt.Kind == checker.KindInt {
			rCode = fmt.Sprintf("float64(%s)", rCode)
		}
		return fmt.Sprintf("math.Pow(%s, %s)", lCode, rCode)
	}

	lt := g.cm.ExprTypes[e.Left]
	rt := g.cm.ExprTypes[e.Right]
	lCode := g.emitExpr(e.Left, nil)
	rCode := g.emitExpr(e.Right, nil)
	if lt != nil && rt != nil && lt.Kind != rt.Kind && lt.IsNumeric() && rt.IsNumeric() {
		if lt.Kind == checker.KindInt {
			lCode = fmt.Sprintf("float64(%s)", lCode)
		}
		if rt.Kind == checker.KindInt {
			rCode = fmt.Sprintf("float64(%s)", rCode)
		}
	}
	return fmt.Sprintf("(%s %s %s)", lCode, e.Op, rCode)
}

func (g *Generator) emitCallExpr(e *ast.CallExpr, expected *checker.Type) string {
	// Method call
	if attr, ok := e.Callee.(*ast.AttrExpr); ok {
		objType := g.cm.ExprTypes[attr.Object]
		objCode := g.emitExpr(attr.Object, nil)

		if objType != nil {
			switch objType.Kind {
			case checker.KindList:
				if attr.Attr == "pop" {
					g.helpers["slicePop"] = true
					return fmt.Sprintf("_slicePop(&%s)", objCode)
				}
			case checker.KindDict:
				switch attr.Attr {
				case "get":
					keyCode := g.emitExpr(e.Args[0], objType.KeyType)
					if objType.ValueType.Kind == checker.KindList && isEmptySeqLit(e.Args[1]) {
						return fmt.Sprintf("%s[%s]", objCode, keyCode)
					}
					defCode := g.emitExpr(e.Args[1], objType.ValueType)
					g.helpers["dictGet"] = true
					return fmt.Sprintf("_dictGet(%s, %s, %s)", objCode, keyCode, defCode)
				case "setdefault":
					keyCode := g.emitExpr(e.Args[0], objType.KeyType)
					defCode := g.emitExpr(e.Args[1], objType.ValueType)
					g.helpers["dictSetDefault"] = true
					return fmt.Sprintf("_dictSetDefault(%s, %s, %s)", objCode, keyCode, defCode)
				case "keys":
					g.helpers["dictKeys"] = true
					return fmt.Sprintf("_dictKeys(%s)", objCode)
				case "values":
					g.helpers["dictValues"] = true
					return fmt.Sprintf("_dictValues(%s)", objCode)
				case "pop":
					keyCode := g.emitExpr(e.Args[0], objType.KeyType)
					g.helpers["dictPop"] = true
					return fmt.Sprintf("_dictPop(%s, %s)", objCode, keyCode)
				}
			case checker.KindInt:
				if attr.Attr == "bit_length" {
					g.imports["math/bits"] = true
					g.helpers["bitLength"] = true
					return fmt.Sprintf("_bitLength(%s)", objCode)
				}
			case checker.KindStr:
				switch attr.Attr {
				case "startswith":
					g.imports["strings"] = true
					return fmt.Sprintf("strings.HasPrefix(%s, %s)", objCode, g.emitExpr(e.Args[0], checker.TypeStr))
				case "endswith":
					g.imports["strings"] = true
					return fmt.Sprintf("strings.HasSuffix(%s, %s)", objCode, g.emitExpr(e.Args[0], checker.TypeStr))
				case "lower":
					g.imports["strings"] = true
					return fmt.Sprintf("strings.ToLower(%s)", objCode)
				case "upper":
					g.imports["strings"] = true
					return fmt.Sprintf("strings.ToUpper(%s)", objCode)
				case "strip":
					g.imports["strings"] = true
					return fmt.Sprintf("strings.TrimSpace(%s)", objCode)
				case "split":
					g.imports["strings"] = true
					return fmt.Sprintf("strings.Split(%s, %s)", objCode, g.emitExpr(e.Args[0], checker.TypeStr))
				case "replace":
					g.imports["strings"] = true
					return fmt.Sprintf("strings.ReplaceAll(%s, %s, %s)", objCode, g.emitExpr(e.Args[0], checker.TypeStr), g.emitExpr(e.Args[1], checker.TypeStr))
				}
			}
		}
	}

	// Built-ins, constructors, and user functions
	id, ok := e.Callee.(*ast.IdentExpr)
	if !ok {
		return ""
	}

	switch id.Name {
	case "set":
		if len(e.Args) == 0 {
			return fmt.Sprintf("make(%s)", g.goType(expected))
		}
		g.helpers["toSet"] = true
		return fmt.Sprintf("_toSet(%s)", g.emitExpr(e.Args[0], nil))
	case "list":
		if len(e.Args) == 0 {
			return fmt.Sprintf("%s{}", g.goType(expected))
		}
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && argT.Kind == checker.KindSet {
			g.helpers["setToSlice"] = true
			return fmt.Sprintf("_setToSlice(%s)", argCode)
		}
		if argT != nil && argT.Kind == checker.KindDict {
			g.helpers["dictKeys"] = true
			return fmt.Sprintf("_dictKeys(%s)", argCode)
		}
		g.helpers["copySlice"] = true
		return fmt.Sprintf("_copySlice(%s)", argCode)
	case "dict":
		return fmt.Sprintf("make(%s)", g.goType(expected))
	case "len":
		return fmt.Sprintf("len(%s)", g.emitExpr(e.Args[0], nil))
	case "range":
		g.helpers["range"] = true
		args := make([]string, len(e.Args))
		for i, a := range e.Args {
			args[i] = g.emitExpr(a, checker.TypeInt)
		}
		return fmt.Sprintf("_range(%s)", strings.Join(args, ", "))
	case "str":
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && argT.Kind == checker.KindStr {
			return argCode
		}
		if argT != nil && argT.Kind == checker.KindInt {
			g.imports["strconv"] = true
			return fmt.Sprintf("strconv.Itoa(%s)", argCode)
		}
		g.imports["fmt"] = true
		return fmt.Sprintf("fmt.Sprint(%s)", argCode)
	case "int":
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && argT.Kind == checker.KindFloat {
			return fmt.Sprintf("int(%s)", argCode)
		}
		if argT != nil && argT.Kind == checker.KindStr {
			g.imports["strconv"] = true
			g.helpers["parseInt"] = true
			return fmt.Sprintf("_parseInt(%s)", argCode)
		}
		return fmt.Sprintf("int(%s)", argCode)
	case "float":
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && argT.Kind == checker.KindStr {
			g.imports["strconv"] = true
			g.helpers["parseFloat"] = true
			return fmt.Sprintf("_parseFloat(%s)", argCode)
		}
		return fmt.Sprintf("float64(%s)", argCode)
	case "bool":
		return g.emitCondition(e.Args[0])
	case "min", "max":
		return fmt.Sprintf("%s(%s, %s)", id.Name, g.emitExpr(e.Args[0], nil), g.emitExpr(e.Args[1], nil))
	case "abs":
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && argT.Kind == checker.KindInt {
			g.helpers["absInt"] = true
			return fmt.Sprintf("_absInt(%s)", argCode)
		}
		if argT != nil && argT.Kind == checker.KindComplex {
			g.imports["math/cmplx"] = true
			return fmt.Sprintf("cmplx.Abs(%s)", argCode)
		}
		g.imports["math"] = true
		return fmt.Sprintf("math.Abs(%s)", argCode)
	case "complex":
		reCode := g.coerceGoNumeric(g.emitExpr(e.Args[0], nil), g.cm.ExprTypes[e.Args[0]], checker.KindFloat)
		imCode := "0.0"
		if len(e.Args) == 2 {
			imCode = g.coerceGoNumeric(g.emitExpr(e.Args[1], nil), g.cm.ExprTypes[e.Args[1]], checker.KindFloat)
		}
		return fmt.Sprintf("complex(%s, %s)", reCode, imCode)
	case "sum":
		g.helpers["sum"] = true
		return fmt.Sprintf("_sum(%s)", g.emitExpr(e.Args[0], nil))
	}

	// Class struct literal constructor
	if cls, ok := g.cm.Classes[id.Name]; ok {
		var fields []string
		if len(e.Args) > 0 {
			for i, a := range e.Args {
				fields = append(fields, fmt.Sprintf("%s: %s", toExportedGoName(cls.Fields[i].Name), g.emitExpr(a, cls.Fields[i].Type)))
			}
		} else {
			for _, kw := range e.KwArgs {
				fi := cls.FieldIndex[kw.Name]
				fields = append(fields, fmt.Sprintf("%s: %s", toExportedGoName(fi.Name), g.emitExpr(kw.Value, fi.Type)))
			}
		}
		return fmt.Sprintf("%s{%s}", toExportedGoName(cls.Name), strings.Join(fields, ", "))
	}

	// User-defined function call
	fn := g.cm.Funcs[id.Name]
	args := make([]string, len(e.Args))
	for i, a := range e.Args {
		var pt *checker.Type
		if fn != nil && i < len(fn.Params) {
			pt = fn.Params[i].Type
		}
		args[i] = g.emitExpr(a, pt)
	}
	return fmt.Sprintf("%s(%s)", toExportedGoName(id.Name), strings.Join(args, ", "))
}

func isEmptySeqLit(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.TupleLit:
		return len(e.Elements) == 0
	case *ast.ListLit:
		return len(e.Elements) == 0
	default:
		return false
	}
}

func (g *Generator) emitHelpers() string {
	var b strings.Builder
	if g.helpers["ptr"] {
		b.WriteString(`func _ptr[T any](v T) *T {
	return &v
}

`)
	}
	if g.helpers["setHas"] {
		b.WriteString(`func _setHas[T comparable](s map[T]struct{}, v T) bool {
	_, ok := s[v]
	return ok
}

`)
	}
	if g.helpers["sliceContains"] {
		b.WriteString(`func _sliceContains[T comparable](s []T, v T) bool {
	for _, item := range s {
		if item == v {
			return true
		}
	}
	return false
}

`)
	}
	if g.helpers["dictHas"] {
		b.WriteString(`func _dictHas[K comparable, V any](m map[K]V, k K) bool {
	_, ok := m[k]
	return ok
}

`)
	}
	if g.helpers["dictGet"] {
		b.WriteString(`func _dictGet[K comparable, V any](m map[K]V, k K, def V) V {
	if v, ok := m[k]; ok {
		return v
	}
	return def
}

`)
	}
	if g.helpers["dictSetDefault"] {
		b.WriteString(`func _dictSetDefault[K comparable, V any](m map[K]V, k K, def V) V {
	if v, ok := m[k]; ok {
		return v
	}
	m[k] = def
	return def
}

`)
	}
	if g.helpers["dictKeys"] {
		b.WriteString(`func _dictKeys[K comparable, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

`)
	}
	if g.helpers["dictValues"] {
		b.WriteString(`func _dictValues[K comparable, V any](m map[K]V) []V {
	vals := make([]V, 0, len(m))
	for _, v := range m {
		vals = append(vals, v)
	}
	return vals
}

`)
	}
	if g.helpers["dictPop"] {
		b.WriteString(`func _dictPop[K comparable, V any](m map[K]V, k K) V {
	v := m[k]
	delete(m, k)
	return v
}

`)
	}
	if g.helpers["slicePop"] {
		b.WriteString(`func _slicePop[T any](s *[]T) T {
	last := (*s)[len(*s)-1]
	*s = (*s)[:len(*s)-1]
	return last
}

`)
	}
	if g.helpers["toSet"] {
		b.WriteString(`func _toSet[T comparable](items []T) map[T]struct{} {
	s := make(map[T]struct{}, len(items))
	for _, item := range items {
		s[item] = struct{}{}
	}
	return s
}

`)
	}
	if g.helpers["setToSlice"] {
		b.WriteString(`func _setToSlice[T comparable](s map[T]struct{}) []T {
	res := make([]T, 0, len(s))
	for k := range s {
		res = append(res, k)
	}
	return res
}

`)
	}
	if g.helpers["copySlice"] {
		b.WriteString(`func _copySlice[T any](s []T) []T {
	res := make([]T, len(s))
	copy(res, s)
	return res
}

`)
	}
	if g.helpers["range"] {
		b.WriteString(`func _range(args ...int) []int {
	start, stop, step := 0, 0, 1
	switch len(args) {
	case 1:
		stop = args[0]
	case 2:
		start, stop = args[0], args[1]
	case 3:
		start, stop, step = args[0], args[1], args[2]
	}
	var res []int
	if step > 0 {
		for i := start; i < stop; i += step {
			res = append(res, i)
		}
	} else if step < 0 {
		for i := start; i > stop; i += step {
			res = append(res, i)
		}
	}
	return res
}

`)
	}
	if g.helpers["absInt"] {
		b.WriteString(`func _absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

`)
	}
	if g.helpers["parseInt"] {
		b.WriteString(`func _parseInt(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}

`)
	}
	if g.helpers["parseFloat"] {
		b.WriteString(`func _parseFloat(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

`)
	}
	if g.helpers["modFloat"] {
		b.WriteString(`func _modFloat(a, b float64) float64 {
	r := math.Mod(a, b)
	if (r < 0 && b > 0) || (r > 0 && b < 0) {
		r += b
	}
	return r
}

`)
	}
	if g.helpers["bitLength"] {
		b.WriteString(`func _bitLength(n int) int {
	if n < 0 {
		n = -n
	}
	return bits.Len(uint(n))
}

`)
	}
	if g.helpers["sliceConcat"] {
		b.WriteString(`func _sliceConcat[T any](a, b []T) []T {
	res := make([]T, 0, len(a)+len(b))
	res = append(res, a...)
	res = append(res, b...)
	return res
}

`)
	}
	if g.helpers["sliceRepeat"] {
		b.WriteString(`func _sliceRepeat[T any](s []T, n int) []T {
	if n <= 0 || len(s) == 0 {
		return []T{}
	}
	res := make([]T, 0, len(s)*n)
	for i := 0; i < n; i++ {
		res = append(res, s...)
	}
	return res
}

`)
	}
	if g.helpers["sum"] {
		b.WriteString(`func _sum[T ~int | ~float64 | ~complex128](items []T) T {
	var total T
	for _, v := range items {
		total += v
	}
	return total
}

`)
	}
	return b.String()
}
