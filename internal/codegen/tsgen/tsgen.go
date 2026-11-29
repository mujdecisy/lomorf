package tsgen

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mujdecisy/lomorf/internal/ast"
	"github.com/mujdecisy/lomorf/internal/checker"
)

var tsKeywords = map[string]bool{
	"break": true, "case": true, "catch": true, "class": true, "const": true,
	"continue": true, "debugger": true, "default": true, "delete": true, "do": true,
	"else": true, "enum": true, "export": true, "extends": true, "false": true,
	"finally": true, "for": true, "function": true, "if": true, "import": true,
	"in": true, "instanceof": true, "new": true, "null": true, "return": true,
	"super": true, "switch": true, "this": true, "throw": true, "true": true,
	"try": true, "typeof": true, "var": true, "void": true, "while": true, "with": true,
}

type Generator struct {
	cm          *checker.CheckedModule
	buf         strings.Builder
	indent      int
	helpers     map[string]bool
	hoistedVars map[string]bool
	curFunc     *checker.FuncInfo
	tempCounter int
}

func Generate(cm *checker.CheckedModule) (string, error) {
	g := &Generator{
		cm:      cm,
		helpers: make(map[string]bool),
	}

	// Emit interfaces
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
	helpers := g.emitHelpers()
	if helpers != "" {
		return body + helpers, nil
	}
	return strings.TrimRight(body, "\n") + "\n", nil
}

func (g *Generator) nextTemp(prefix string) string {
	g.tempCounter++
	return fmt.Sprintf("_%s%d", prefix, g.tempCounter)
}

func (g *Generator) writeIndent() {
	for i := 0; i < g.indent; i++ {
		g.buf.WriteString("  ")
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

func safeTSName(name string) string {
	if tsKeywords[name] {
		return name + "_"
	}
	return name
}

func (g *Generator) tsType(t *checker.Type) string {
	if t == nil {
		return "unknown"
	}
	switch t.Kind {
	case checker.KindStr:
		return "string"
	case checker.KindInt, checker.KindFloat:
		return "number"
	case checker.KindComplex:
		g.helpers["complex"] = true
		return "Complex"
	case checker.KindBool:
		return "boolean"
	case checker.KindNone:
		return "void"
	case checker.KindList:
		return g.tsType(t.ElemType) + "[]"
	case checker.KindSet:
		return fmt.Sprintf("Set<%s>", g.tsType(t.ElemType))
	case checker.KindDict:
		return fmt.Sprintf("Map<%s, %s>", g.tsType(t.KeyType), g.tsType(t.ValueType))
	case checker.KindTuple:
		parts := make([]string, len(t.ElemTypes))
		for i, et := range t.ElemTypes {
			parts[i] = g.tsType(et)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case checker.KindClass:
		return safeTSName(t.Name)
	case checker.KindOptional:
		return g.tsType(t.ElemType) + " | null"
	default:
		return "unknown"
	}
}

func (g *Generator) emitClass(cls *checker.ClassInfo) {
	g.writeLine(fmt.Sprintf("export interface %s {", safeTSName(cls.Name)))
	g.indent++
	for _, f := range cls.Fields {
		g.writeLine(fmt.Sprintf("%s: %s;", safeTSName(f.Name), g.tsType(f.Type)))
	}
	g.indent--
	g.writeLine("}")
}

func (g *Generator) emitGlobal(s *ast.AssignStmt) {
	id, ok := s.Target.(*ast.IdentExpr)
	if !ok {
		return
	}
	t := g.cm.Globals[id.Name]
	name := safeTSName(id.Name)
	if s.Value == nil {
		g.writeLine(fmt.Sprintf("export let %s: %s;", name, g.tsType(t)))
		return
	}
	g.writeLine(fmt.Sprintf("export const %s: %s = %s;", name, g.tsType(t), g.emitExpr(s.Value, t)))
}

func (g *Generator) emitFunc(fn *checker.FuncInfo) {
	g.curFunc = fn
	g.hoistedVars = make(map[string]bool)
	g.tempCounter = 0

	var params []string
	for _, p := range fn.Params {
		params = append(params, fmt.Sprintf("%s: %s", safeTSName(p.Name), g.tsType(p.Type)))
	}

	g.writeLine(fmt.Sprintf("export function %s(%s): %s {", safeTSName(fn.Name), strings.Join(params, ", "), g.tsType(fn.ReturnType)))
	g.indent++

	for _, hv := range g.cm.HoistedVars[fn.Decl] {
		g.hoistedVars[hv.Name] = true
		g.writeLine(fmt.Sprintf("let %s: %s;", safeTSName(hv.Name), g.tsType(hv.Type)))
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
		g.writeLine("break;")
	case *ast.ContinueStmt:
		g.writeLine("continue;")
	case *ast.ReturnStmt:
		if s.Value == nil {
			g.writeLine("return;")
		} else {
			g.writeLine("return " + g.emitExpr(s.Value, g.curFunc.ReturnType) + ";")
		}
	case *ast.AssignStmt:
		g.emitAssign(s)
	case *ast.IfStmt:
		g.emitIf(s)
	case *ast.ForStmt:
		g.emitFor(s)
	case *ast.WhileStmt:
		g.writeLine(fmt.Sprintf("while (%s) {", g.emitCondition(s.Cond)))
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
		name := safeTSName(tgt.Name)
		t := g.cm.ExprTypes[tgt]
		isDecl := g.cm.VarDecls[s] && !g.hoistedVars[tgt.Name]
		if s.Value == nil {
			if isDecl {
				g.writeLine(fmt.Sprintf("let %s: %s;", name, g.tsType(t)))
			}
			return
		}
		valCode := g.emitExpr(s.Value, t)
		if isDecl {
			g.writeLine(fmt.Sprintf("let %s: %s = %s;", name, g.tsType(t), valCode))
		} else {
			g.writeLine(fmt.Sprintf("%s %s %s;", name, s.Op, valCode))
		}

	case *ast.IndexExpr:
		objT := g.cm.ExprTypes[tgt.Object]
		if objT != nil && objT.Kind == checker.KindDict {
			mapCode := g.emitExpr(tgt.Object, nil)
			keyCode := g.emitExpr(tgt.Index, objT.KeyType)
			valCode := g.emitExpr(s.Value, objT.ValueType)
			if s.Op == "=" {
				g.writeLine(fmt.Sprintf("%s.set(%s, %s);", mapCode, keyCode, valCode))
			} else {
				op := strings.TrimSuffix(s.Op, "=")
				g.writeLine(fmt.Sprintf("%s.set(%s, (%s.get(%s)!) %s %s);", mapCode, keyCode, mapCode, keyCode, op, valCode))
			}
			return
		}
		lhs := g.emitExpr(tgt, nil)
		rhs := g.emitExpr(s.Value, g.cm.ExprTypes[tgt])
		g.writeLine(fmt.Sprintf("%s %s %s;", lhs, s.Op, rhs))

	default:
		lhs := g.emitExpr(s.Target, nil)
		rhs := g.emitExpr(s.Value, g.cm.ExprTypes[s.Target])
		g.writeLine(fmt.Sprintf("%s %s %s;", lhs, s.Op, rhs))
	}
}

func (g *Generator) emitIf(s *ast.IfStmt) {
	g.writeLine(fmt.Sprintf("if (%s) {", g.emitCondition(s.Cond)))
	g.indent++
	for _, st := range s.Body {
		g.emitStmt(st)
	}
	g.indent--
	for _, elif := range s.Elifs {
		g.writeLine(fmt.Sprintf("} else if (%s) {", g.emitCondition(elif.Cond)))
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
	targetName := safeTSName(s.Target)

	// Special-case range(...) for clean JS/TS for-loop
	if call, ok := s.Iter.(*ast.CallExpr); ok {
		if id, ok := call.Callee.(*ast.IdentExpr); ok && id.Name == "range" {
			loopVar := targetName
			if loopVar == "_" {
				loopVar = g.nextTemp("i")
			}
			if len(call.Args) == 1 {
				endExpr := g.emitExpr(call.Args[0], checker.TypeInt)
				g.writeLine(fmt.Sprintf("for (let %s = 0; %s < %s; %s++) {", loopVar, loopVar, endExpr, loopVar))
				g.indent++
				for _, st := range s.Body {
					g.emitStmt(st)
				}
				g.indent--
				g.writeLine("}")
				return
			}
			if len(call.Args) == 2 {
				startExpr := g.emitExpr(call.Args[0], checker.TypeInt)
				endExpr := g.emitExpr(call.Args[1], checker.TypeInt)
				g.writeLine(fmt.Sprintf("for (let %s = %s; %s < %s; %s++) {", loopVar, startExpr, loopVar, endExpr, loopVar))
				g.indent++
				for _, st := range s.Body {
					g.emitStmt(st)
				}
				g.indent--
				g.writeLine("}")
				return
			}
		}
	}

	iterType := g.cm.ExprTypes[s.Iter]
	iterCode := g.emitExpr(s.Iter, nil)
	if iterType != nil && iterType.Kind == checker.KindDict {
		iterCode = iterCode + ".keys()"
	}

	g.writeLine(fmt.Sprintf("for (const %s of %s) {", targetName, iterCode))
	g.indent++
	for _, st := range s.Body {
		g.emitStmt(st)
	}
	g.indent--
	g.writeLine("}")
}

func (g *Generator) emitExprStmt(expr ast.Expr) {
	if call, ok := expr.(*ast.CallExpr); ok {
		if attr, ok := call.Callee.(*ast.AttrExpr); ok {
			objType := g.cm.ExprTypes[attr.Object]
			if objType != nil && objType.Kind == checker.KindSet && attr.Attr == "update" {
				setCode := g.emitExpr(attr.Object, nil)
				argCode := g.emitExpr(call.Args[0], nil)
				itemVar := g.nextTemp("item")
				g.writeLine(fmt.Sprintf("for (const %s of %s) {", itemVar, argCode))
				g.indent++
				g.writeLine(fmt.Sprintf("%s.add(%s);", setCode, itemVar))
				g.indent--
				g.writeLine("}")
				return
			}
			if objType != nil && objType.Kind == checker.KindList && attr.Attr == "clear" {
				g.writeLine(fmt.Sprintf("%s.length = 0;", g.emitExpr(attr.Object, nil)))
				return
			}
		}
	}
	g.writeLine(g.emitExpr(expr, nil) + ";")
}

func (g *Generator) emitCondition(expr ast.Expr) string {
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
		return fmt.Sprintf("%s !== \"\"", code)
	case checker.KindInt, checker.KindFloat:
		return fmt.Sprintf("%s !== 0", code)
	case checker.KindList:
		return fmt.Sprintf("%s.length > 0", code)
	case checker.KindSet, checker.KindDict:
		return fmt.Sprintf("%s.size > 0", code)
	case checker.KindOptional:
		return fmt.Sprintf("%s !== null", code)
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
		return fmt.Sprintf("%s === \"\"", code)
	case checker.KindInt, checker.KindFloat:
		return fmt.Sprintf("%s === 0", code)
	case checker.KindList:
		return fmt.Sprintf("%s.length === 0", code)
	case checker.KindSet, checker.KindDict:
		return fmt.Sprintf("%s.size === 0", code)
	case checker.KindOptional:
		return fmt.Sprintf("%s === null", code)
	default:
		return "!(" + code + ")"
	}
}

func (g *Generator) emitExpr(expr ast.Expr, expected *checker.Type) string {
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
		g.helpers["complex"] = true
		return fmt.Sprintf("_complex(0, %s)", e.Value)
	case *ast.StringLit:
		return strconv.Quote(e.Value)
	case *ast.BoolLit:
		if e.Value {
			return "true"
		}
		return "false"
	case *ast.NoneLit:
		return "null"
	case *ast.IdentExpr:
		return safeTSName(e.Name)

	case *ast.ListLit:
		if len(e.Elements) == 0 {
			return "[]"
		}
		var elemT *checker.Type
		if t != nil {
			elemT = t.ElemType
		}
		parts := make([]string, len(e.Elements))
		for i, el := range e.Elements {
			parts[i] = g.emitExpr(el, elemT)
		}
		return fmt.Sprintf("[%s]", strings.Join(parts, ", "))

	case *ast.TupleLit:
		if len(e.Elements) == 0 {
			return "[]"
		}
		parts := make([]string, len(e.Elements))
		for i, el := range e.Elements {
			var elemT *checker.Type
			if t != nil {
				if t.Kind == checker.KindTuple && i < len(t.ElemTypes) {
					elemT = t.ElemTypes[i]
				} else {
					elemT = t.ElemType
				}
			}
			parts[i] = g.emitExpr(el, elemT)
		}
		return fmt.Sprintf("[%s]", strings.Join(parts, ", "))

	case *ast.SetLit:
		var elemT *checker.Type
		if t != nil {
			elemT = t.ElemType
		}
		parts := make([]string, len(e.Elements))
		for i, el := range e.Elements {
			parts[i] = g.emitExpr(el, elemT)
		}
		return fmt.Sprintf("new Set<%s>([%s])", g.tsType(elemT), strings.Join(parts, ", "))

	case *ast.DictLit:
		var kt, vt *checker.Type
		if t != nil {
			kt = t.KeyType
			vt = t.ValueType
		}
		if len(e.Entries) == 0 {
			return fmt.Sprintf("new Map<%s, %s>()", g.tsType(kt), g.tsType(vt))
		}
		parts := make([]string, len(e.Entries))
		for i, ent := range e.Entries {
			parts[i] = fmt.Sprintf("[%s, %s]", g.emitExpr(ent.Key, kt), g.emitExpr(ent.Value, vt))
		}
		return fmt.Sprintf("new Map<%s, %s>([%s])", g.tsType(kt), g.tsType(vt), strings.Join(parts, ", "))

	case *ast.UnaryExpr:
		if e.Op == "not" {
			return g.emitNegatedCondition(e.Operand)
		}
		return fmt.Sprintf("%s%s", e.Op, g.emitExpr(e.Operand, nil))

	case *ast.BinaryExpr:
		return g.emitBinaryExpr(e)

	case *ast.AttrExpr:
		return fmt.Sprintf("%s.%s", g.emitExpr(e.Object, nil), safeTSName(e.Attr))

	case *ast.IndexExpr:
		objT := g.cm.ExprTypes[e.Object]
		objCode := g.emitExpr(e.Object, nil)
		idxCode := g.emitExpr(e.Index, nil)
		if objT != nil && objT.Kind == checker.KindDict {
			return fmt.Sprintf("%s.get(%s)!", objCode, idxCode)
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
	startCode := "0"
	if e.Start != nil {
		startCode = g.emitExpr(e.Start, checker.TypeInt)
	}
	if e.Stop != nil {
		return fmt.Sprintf("%s.slice(%s, %s)", objCode, startCode, g.emitExpr(e.Stop, checker.TypeInt))
	}
	return fmt.Sprintf("%s.slice(%s)", objCode, startCode)
}

func (g *Generator) emitListComp(e *ast.ListCompExpr, resType *checker.Type) string {
	targetName := safeTSName(e.Target)
	iterT := g.cm.ExprTypes[e.Iter]
	iterCode := g.emitExpr(e.Iter, nil)
	if iterT != nil && iterT.Kind == checker.KindDict {
		iterCode += ".keys()"
	}
	var elemT *checker.Type
	if resType != nil {
		elemT = resType.ElemType
	}
	elemCode := g.emitExpr(e.Elem, elemT)
	var b strings.Builder
	fmt.Fprintf(&b, "(() => { const _res: %s = []; for (const %s of %s) { ", g.tsType(resType), targetName, iterCode)
	if e.Cond != nil {
		fmt.Fprintf(&b, "if (%s) { _res.push(%s); } ", g.emitCondition(e.Cond), elemCode)
	} else {
		fmt.Fprintf(&b, "_res.push(%s); ", elemCode)
	}
	b.WriteString("} return _res; })()")
	return b.String()
}

func (g *Generator) coerceTSComplex(code string, from *checker.Type) string {
	if from != nil && from.Kind == checker.KindComplex {
		return code
	}
	g.helpers["complex"] = true
	return fmt.Sprintf("_complex(%s, 0)", code)
}

func (g *Generator) emitBinaryExpr(e *ast.BinaryExpr) string {
	switch e.Op {
	case "and":
		return fmt.Sprintf("(%s && %s)", g.emitCondition(e.Left), g.emitCondition(e.Right))
	case "or":
		return fmt.Sprintf("(%s || %s)", g.emitCondition(e.Left), g.emitCondition(e.Right))
	case "==":
		return fmt.Sprintf("(%s === %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "!=":
		return fmt.Sprintf("(%s !== %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "is":
		return fmt.Sprintf("(%s === %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "is not":
		return fmt.Sprintf("(%s !== %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "//":
		return fmt.Sprintf("Math.floor(%s / %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "%":
		g.helpers["pyMod"] = true
		return fmt.Sprintf("_pyMod(%s, %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
	case "+":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if lt != nil && lt.Kind == checker.KindList && rt != nil && rt.Kind == checker.KindList {
			return fmt.Sprintf("[...%s, ...%s]", lCode, rCode)
		}
		if (lt != nil && lt.Kind == checker.KindComplex) || (rt != nil && rt.Kind == checker.KindComplex) {
			g.helpers["complex"] = true
			return fmt.Sprintf("_cAdd(%s, %s)", g.coerceTSComplex(lCode, lt), g.coerceTSComplex(rCode, rt))
		}
		return fmt.Sprintf("(%s + %s)", lCode, rCode)
	case "-":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if (lt != nil && lt.Kind == checker.KindComplex) || (rt != nil && rt.Kind == checker.KindComplex) {
			g.helpers["complex"] = true
			return fmt.Sprintf("_cSub(%s, %s)", g.coerceTSComplex(lCode, lt), g.coerceTSComplex(rCode, rt))
		}
		return fmt.Sprintf("(%s - %s)", lCode, rCode)
	case "*":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if lt != nil && lt.Kind == checker.KindList {
			g.helpers["listRepeat"] = true
			return fmt.Sprintf("_listRepeat(%s, %s)", lCode, rCode)
		}
		if rt != nil && rt.Kind == checker.KindList {
			g.helpers["listRepeat"] = true
			return fmt.Sprintf("_listRepeat(%s, %s)", rCode, lCode)
		}
		if (lt != nil && lt.Kind == checker.KindComplex) || (rt != nil && rt.Kind == checker.KindComplex) {
			g.helpers["complex"] = true
			return fmt.Sprintf("_cMul(%s, %s)", g.coerceTSComplex(lCode, lt), g.coerceTSComplex(rCode, rt))
		}
		return fmt.Sprintf("(%s * %s)", lCode, rCode)
	case "/":
		lt := g.cm.ExprTypes[e.Left]
		rt := g.cm.ExprTypes[e.Right]
		lCode := g.emitExpr(e.Left, nil)
		rCode := g.emitExpr(e.Right, nil)
		if (lt != nil && lt.Kind == checker.KindComplex) || (rt != nil && rt.Kind == checker.KindComplex) {
			g.helpers["complex"] = true
			return fmt.Sprintf("_cDiv(%s, %s)", g.coerceTSComplex(lCode, lt), g.coerceTSComplex(rCode, rt))
		}
		return fmt.Sprintf("(%s / %s)", lCode, rCode)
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
			case checker.KindSet, checker.KindDict:
				return fmt.Sprintf("%s%s.has(%s)", neg, rCode, lCode)
			case checker.KindList, checker.KindStr:
				return fmt.Sprintf("%s%s.includes(%s)", neg, rCode, lCode)
			}
		}
	}
	return fmt.Sprintf("(%s %s %s)", g.emitExpr(e.Left, nil), e.Op, g.emitExpr(e.Right, nil))
}

func (g *Generator) emitCallExpr(e *ast.CallExpr, expected *checker.Type) string {
	// Method call
	if attr, ok := e.Callee.(*ast.AttrExpr); ok {
		objType := g.cm.ExprTypes[attr.Object]
		objCode := g.emitExpr(attr.Object, nil)

		if objType != nil {
			switch objType.Kind {
			case checker.KindList:
				switch attr.Attr {
				case "append":
					return fmt.Sprintf("%s.push(%s)", objCode, g.emitExpr(e.Args[0], objType.ElemType))
				case "extend":
					return fmt.Sprintf("%s.push(...%s)", objCode, g.emitExpr(e.Args[0], nil))
				case "pop":
					return fmt.Sprintf("%s.pop()!", objCode)
				}
			case checker.KindSet:
				switch attr.Attr {
				case "add":
					return fmt.Sprintf("%s.add(%s)", objCode, g.emitExpr(e.Args[0], objType.ElemType))
				case "discard", "remove":
					return fmt.Sprintf("%s.delete(%s)", objCode, g.emitExpr(e.Args[0], objType.ElemType))
				case "clear":
					return fmt.Sprintf("%s.clear()", objCode)
				}
			case checker.KindDict:
				switch attr.Attr {
				case "get":
					keyCode := g.emitExpr(e.Args[0], objType.KeyType)
					defCode := g.emitExpr(e.Args[1], objType.ValueType)
					return fmt.Sprintf("(%s.get(%s) ?? %s)", objCode, keyCode, defCode)
				case "setdefault":
					g.helpers["dictSetDefault"] = true
					keyCode := g.emitExpr(e.Args[0], objType.KeyType)
					defCode := g.emitExpr(e.Args[1], objType.ValueType)
					return fmt.Sprintf("_dictSetDefault(%s, %s, %s)", objCode, keyCode, defCode)
				case "keys":
					return fmt.Sprintf("Array.from(%s.keys())", objCode)
				case "values":
					return fmt.Sprintf("Array.from(%s.values())", objCode)
				case "pop":
					g.helpers["dictPop"] = true
					return fmt.Sprintf("_dictPop(%s, %s)", objCode, g.emitExpr(e.Args[0], objType.KeyType))
				}
			case checker.KindInt:
				if attr.Attr == "bit_length" {
					g.helpers["bitLength"] = true
					return fmt.Sprintf("_bitLength(%s)", objCode)
				}
			case checker.KindStr:
				switch attr.Attr {
				case "startswith":
					return fmt.Sprintf("%s.startsWith(%s)", objCode, g.emitExpr(e.Args[0], checker.TypeStr))
				case "endswith":
					return fmt.Sprintf("%s.endsWith(%s)", objCode, g.emitExpr(e.Args[0], checker.TypeStr))
				case "lower":
					return fmt.Sprintf("%s.toLowerCase()", objCode)
				case "upper":
					return fmt.Sprintf("%s.toUpperCase()", objCode)
				case "strip":
					return fmt.Sprintf("%s.trim()", objCode)
				case "split":
					return fmt.Sprintf("%s.split(%s)", objCode, g.emitExpr(e.Args[0], checker.TypeStr))
				case "replace":
					return fmt.Sprintf("%s.replaceAll(%s, %s)", objCode, g.emitExpr(e.Args[0], checker.TypeStr), g.emitExpr(e.Args[1], checker.TypeStr))
				}
			}
		}
	}

	id, ok := e.Callee.(*ast.IdentExpr)
	if !ok {
		return ""
	}

	switch id.Name {
	case "set":
		var elemT *checker.Type
		if expected != nil {
			elemT = expected.ElemType
		}
		if len(e.Args) == 0 {
			return fmt.Sprintf("new Set<%s>()", g.tsType(elemT))
		}
		return fmt.Sprintf("new Set<%s>(%s)", g.tsType(elemT), g.emitExpr(e.Args[0], nil))
	case "list":
		if len(e.Args) == 0 {
			return "[]"
		}
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && argT.Kind == checker.KindDict {
			return fmt.Sprintf("Array.from(%s.keys())", argCode)
		}
		return fmt.Sprintf("Array.from(%s)", argCode)
	case "dict":
		var kt, vt *checker.Type
		if expected != nil {
			kt = expected.KeyType
			vt = expected.ValueType
		}
		return fmt.Sprintf("new Map<%s, %s>()", g.tsType(kt), g.tsType(vt))
	case "len":
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && (argT.Kind == checker.KindSet || argT.Kind == checker.KindDict) {
			return fmt.Sprintf("%s.size", argCode)
		}
		return fmt.Sprintf("%s.length", argCode)
	case "range":
		g.helpers["range"] = true
		args := make([]string, len(e.Args))
		for i, a := range e.Args {
			args[i] = g.emitExpr(a, checker.TypeInt)
		}
		return fmt.Sprintf("_range(%s)", strings.Join(args, ", "))
	case "str":
		return fmt.Sprintf("String(%s)", g.emitExpr(e.Args[0], nil))
	case "int":
		return fmt.Sprintf("Math.trunc(Number(%s))", g.emitExpr(e.Args[0], nil))
	case "float":
		return fmt.Sprintf("Number(%s)", g.emitExpr(e.Args[0], nil))
	case "bool":
		return g.emitCondition(e.Args[0])
	case "min":
		return fmt.Sprintf("Math.min(%s, %s)", g.emitExpr(e.Args[0], nil), g.emitExpr(e.Args[1], nil))
	case "max":
		return fmt.Sprintf("Math.max(%s, %s)", g.emitExpr(e.Args[0], nil), g.emitExpr(e.Args[1], nil))
	case "abs":
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && argT.Kind == checker.KindComplex {
			return fmt.Sprintf("Math.hypot(%s.real, %s.imag)", argCode, argCode)
		}
		return fmt.Sprintf("Math.abs(%s)", argCode)
	case "complex":
		g.helpers["complex"] = true
		reCode := g.emitExpr(e.Args[0], nil)
		imCode := "0"
		if len(e.Args) == 2 {
			imCode = g.emitExpr(e.Args[1], nil)
		}
		return fmt.Sprintf("_complex(%s, %s)", reCode, imCode)
	case "sum":
		argT := g.cm.ExprTypes[e.Args[0]]
		argCode := g.emitExpr(e.Args[0], nil)
		if argT != nil && argT.ElemType != nil && argT.ElemType.Kind == checker.KindComplex {
			g.helpers["complex"] = true
			g.helpers["sumComplex"] = true
			return fmt.Sprintf("_sumComplex(%s)", argCode)
		}
		g.helpers["sum"] = true
		return fmt.Sprintf("_sum(%s)", argCode)
	}

	// Class object literal constructor
	if cls, ok := g.cm.Classes[id.Name]; ok {
		var fields []string
		if len(e.Args) > 0 {
			for i, a := range e.Args {
				fields = append(fields, fmt.Sprintf("%s: %s", safeTSName(cls.Fields[i].Name), g.emitExpr(a, cls.Fields[i].Type)))
			}
		} else {
			for _, kw := range e.KwArgs {
				fi := cls.FieldIndex[kw.Name]
				fields = append(fields, fmt.Sprintf("%s: %s", safeTSName(fi.Name), g.emitExpr(kw.Value, fi.Type)))
			}
		}
		return fmt.Sprintf("{ %s }", strings.Join(fields, ", "))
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
	return fmt.Sprintf("%s(%s)", safeTSName(id.Name), strings.Join(args, ", "))
}

func (g *Generator) emitHelpers() string {
	var b strings.Builder
	if g.helpers["dictSetDefault"] {
		b.WriteString(`function _dictSetDefault<K, V>(map: Map<K, V>, key: K, defaultValue: V): V {
  let existing = map.get(key);
  if (existing === undefined) {
    existing = defaultValue;
    map.set(key, existing);
  }
  return existing;
}

`)
	}
	if g.helpers["dictPop"] {
		b.WriteString(`function _dictPop<K, V>(map: Map<K, V>, key: K): V {
  const val = map.get(key)!;
  map.delete(key);
  return val;
}

`)
	}
	if g.helpers["range"] {
		b.WriteString(`function _range(...args: number[]): number[] {
  let start = 0;
  let stop = 0;
  let step = 1;
  if (args.length === 1) {
    stop = args[0];
  } else if (args.length === 2) {
    start = args[0];
    stop = args[1];
  } else if (args.length === 3) {
    start = args[0];
    stop = args[1];
    step = args[2];
  }
  const res: number[] = [];
  if (step > 0) {
    for (let i = start; i < stop; i += step) {
      res.push(i);
    }
  } else if (step < 0) {
    for (let i = start; i > stop; i += step) {
      res.push(i);
    }
  }
  return res;
}

`)
	}
	if g.helpers["complex"] {
		b.WriteString(`export interface Complex {
  real: number;
  imag: number;
}

function _complex(real: number, imag: number): Complex {
  return { real, imag };
}

function _cAdd(a: Complex, b: Complex): Complex {
  return { real: a.real + b.real, imag: a.imag + b.imag };
}

function _cSub(a: Complex, b: Complex): Complex {
  return { real: a.real - b.real, imag: a.imag - b.imag };
}

function _cMul(a: Complex, b: Complex): Complex {
  return {
    real: a.real * b.real - a.imag * b.imag,
    imag: a.real * b.imag + a.imag * b.real,
  };
}

function _cDiv(a: Complex, b: Complex): Complex {
  const denom = b.real * b.real + b.imag * b.imag;
  return {
    real: (a.real * b.real + a.imag * b.imag) / denom,
    imag: (a.imag * b.real - a.real * b.imag) / denom,
  };
}

`)
	}
	if g.helpers["pyMod"] {
		b.WriteString(`function _pyMod(a: number, b: number): number {
  const r = a % b;
  return (r < 0 && b > 0) || (r > 0 && b < 0) ? r + b : r;
}

`)
	}
	if g.helpers["bitLength"] {
		b.WriteString(`function _bitLength(n: number): number {
  const v = Math.abs(Math.trunc(n));
  return v === 0 ? 0 : v.toString(2).length;
}

`)
	}
	if g.helpers["listRepeat"] {
		b.WriteString(`function _listRepeat<T>(items: T[], n: number): T[] {
  const res: T[] = [];
  for (let i = 0; i < n; i++) {
    res.push(...items);
  }
  return res;
}

`)
	}
	if g.helpers["sum"] {
		b.WriteString(`function _sum(items: Iterable<number>): number {
  let total = 0;
  for (const v of items) {
    total += v;
  }
  return total;
}

`)
	}
	if g.helpers["sumComplex"] {
		b.WriteString(`function _sumComplex(items: Iterable<Complex>): Complex {
  let real = 0;
  let imag = 0;
  for (const v of items) {
    real += v.real;
    imag += v.imag;
  }
  return { real, imag };
}

`)
	}
	if b.Len() == 0 {
		return ""
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}
