package parser

import (
	"fmt"
	"strings"

	"github.com/mujdecisy/lomorf/internal/ast"
	"github.com/mujdecisy/lomorf/internal/lexer"
)

type ParseError struct {
	Pos     lexer.Position
	Message string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("parse error at %s: %s", e.Pos.String(), e.Message)
}

type Parser struct {
	tokens []lexer.Token
	pos    int
}

func Parse(filename string, tokens []lexer.Token) (*ast.Module, error) {
	p := &Parser{tokens: tokens}
	mod := &ast.Module{Filename: filename}

	p.skipNewlines()
	for !p.at(lexer.TokenEOF) {
		stmt, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		if stmt != nil {
			mod.Stmts = append(mod.Stmts, stmt)
		}
		p.skipNewlines()
	}
	return mod, nil
}

func (p *Parser) cur() lexer.Token {
	if p.pos >= len(p.tokens) {
		return lexer.Token{Type: lexer.TokenEOF}
	}
	return p.tokens[p.pos]
}

func (p *Parser) peek(offset int) lexer.Token {
	idx := p.pos + offset
	if idx < 0 || idx >= len(p.tokens) {
		return lexer.Token{Type: lexer.TokenEOF}
	}
	return p.tokens[idx]
}

func (p *Parser) at(tt lexer.TokenType) bool {
	return p.cur().Type == tt
}

func (p *Parser) advance() lexer.Token {
	tok := p.cur()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return tok
}

func (p *Parser) expect(tt lexer.TokenType) (lexer.Token, error) {
	if p.cur().Type != tt {
		return lexer.Token{}, &ParseError{
			Pos:     p.cur().Pos,
			Message: fmt.Sprintf("expected %s, got %s (%q)", tt.String(), p.cur().Type.String(), p.cur().Literal),
		}
	}
	return p.advance(), nil
}

func (p *Parser) skipNewlines() {
	for p.at(lexer.TokenNewline) {
		p.advance()
	}
}

func (p *Parser) expectNewlineOrEOF() error {
	if p.at(lexer.TokenNewline) {
		p.advance()
		return nil
	}
	if p.at(lexer.TokenEOF) || p.at(lexer.TokenDedent) {
		return nil
	}
	return &ParseError{
		Pos:     p.cur().Pos,
		Message: fmt.Sprintf("expected newline, got %s (%q)", p.cur().Type.String(), p.cur().Literal),
	}
}

func (p *Parser) parseBlock() ([]ast.Stmt, error) {
	if _, err := p.expect(lexer.TokenNewline); err != nil {
		return nil, err
	}
	p.skipNewlines()
	if _, err := p.expect(lexer.TokenIndent); err != nil {
		return nil, err
	}

	var stmts []ast.Stmt
	p.skipNewlines()
	for !p.at(lexer.TokenDedent) && !p.at(lexer.TokenEOF) {
		stmt, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		if stmt != nil {
			stmts = append(stmts, stmt)
		}
		p.skipNewlines()
	}
	if _, err := p.expect(lexer.TokenDedent); err != nil {
		return nil, err
	}
	return stmts, nil
}

func (p *Parser) parseStmt() (ast.Stmt, error) {
	switch p.cur().Type {
	case lexer.TokenImport:
		return p.parseImport()
	case lexer.TokenFrom:
		return p.parseFromImport()
	case lexer.TokenAt:
		return p.parseDecorated()
	case lexer.TokenDirective:
		return p.parseDirectedStmt()
	case lexer.TokenAsync:
		return p.parseAsyncStmt()
	case lexer.TokenClass:
		return p.parseClass(nil)
	case lexer.TokenDef:
		return p.parseFunc(nil, false)
	case lexer.TokenIf:
		return p.parseIf()
	case lexer.TokenFor:
		return p.parseFor()
	case lexer.TokenWhile:
		return p.parseWhile()
	case lexer.TokenReturn:
		return p.parseReturn()
	case lexer.TokenBreak:
		tok := p.advance()
		if err := p.expectNewlineOrEOF(); err != nil {
			return nil, err
		}
		return &ast.BreakStmt{Pos: tok.Pos}, nil
	case lexer.TokenContinue:
		tok := p.advance()
		if err := p.expectNewlineOrEOF(); err != nil {
			return nil, err
		}
		return &ast.ContinueStmt{Pos: tok.Pos}, nil
	case lexer.TokenPass:
		tok := p.advance()
		if err := p.expectNewlineOrEOF(); err != nil {
			return nil, err
		}
		return &ast.PassStmt{Pos: tok.Pos}, nil
	case lexer.TokenTry, lexer.TokenWith, lexer.TokenRaise, lexer.TokenYield,
		lexer.TokenGlobal, lexer.TokenNonlocal, lexer.TokenDel, lexer.TokenAssert:
		return p.parseUnsupportedStmt()
	default:
		return p.parseSimpleStmt()
	}
}

func (p *Parser) parseImport() (*ast.ImportStmt, error) {
	tok := p.advance() // import
	var items []ast.ImportItem
	for {
		itemPos := p.cur().Pos
		name, err := p.parseDottedName()
		if err != nil {
			return nil, err
		}
		alias := ""
		if p.at(lexer.TokenAs) {
			p.advance()
			aliasTok, err := p.expect(lexer.TokenIdent)
			if err != nil {
				return nil, err
			}
			alias = aliasTok.Literal
		}
		items = append(items, ast.ImportItem{Pos: itemPos, Name: name, Alias: alias})
		if !p.at(lexer.TokenComma) {
			break
		}
		p.advance()
	}
	if err := p.expectNewlineOrEOF(); err != nil {
		return nil, err
	}
	return &ast.ImportStmt{
		Pos:    tok.Pos,
		Items:  items,
		IsFrom: false,
	}, nil
}

func (p *Parser) parseFromImport() (*ast.ImportStmt, error) {
	tok := p.advance() // from
	dots := 0
	for p.at(lexer.TokenDot) {
		p.advance()
		dots++
	}
	modName := ""
	if p.at(lexer.TokenIdent) {
		var err error
		modName, err = p.parseDottedName()
		if err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(lexer.TokenImport); err != nil {
		return nil, err
	}
	var items []ast.ImportItem
	inParens := false
	if p.at(lexer.TokenLParen) {
		inParens = true
		p.advance()
	}
	for {
		if inParens && p.at(lexer.TokenRParen) {
			break
		}
		itemPos := p.cur().Pos
		if p.at(lexer.TokenStar) {
			p.advance()
			items = append(items, ast.ImportItem{Pos: itemPos, Name: "*"})
		} else {
			id, err := p.expect(lexer.TokenIdent)
			if err != nil {
				return nil, err
			}
			alias := ""
			if p.at(lexer.TokenAs) {
				p.advance()
				aliasTok, err := p.expect(lexer.TokenIdent)
				if err != nil {
					return nil, err
				}
				alias = aliasTok.Literal
			}
			items = append(items, ast.ImportItem{Pos: itemPos, Name: id.Literal, Alias: alias})
		}
		if !p.at(lexer.TokenComma) {
			break
		}
		p.advance()
	}
	if inParens {
		if _, err := p.expect(lexer.TokenRParen); err != nil {
			return nil, err
		}
	}
	if err := p.expectNewlineOrEOF(); err != nil {
		return nil, err
	}
	return &ast.ImportStmt{
		Pos:          tok.Pos,
		Module:       modName,
		RelativeDots: dots,
		Items:        items,
		IsFrom:       true,
	}, nil
}

func (p *Parser) parseDottedName() (string, error) {
	first, err := p.expect(lexer.TokenIdent)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(first.Literal)
	for p.at(lexer.TokenDot) {
		p.advance()
		part, err := p.expect(lexer.TokenIdent)
		if err != nil {
			return "", err
		}
		b.WriteByte('.')
		b.WriteString(part.Literal)
	}
	return b.String(), nil
}

func (p *Parser) parseDirectedStmt() (ast.Stmt, error) {
	var directives []ast.Directive
	for p.at(lexer.TokenDirective) {
		tok := p.advance()
		directives = append(directives, ast.Directive{
			Pos:     tok.Pos,
			Payload: tok.Literal,
		})
		if err := p.expectNewlineOrEOF(); err != nil {
			return nil, err
		}
		p.skipNewlines()
	}
	if p.at(lexer.TokenClass) {
		return p.parseClass(directives)
	}
	return &ast.MisplacedDirectiveStmt{
		Pos:     directives[0].Pos,
		Payload: directives[0].Payload,
	}, nil
}

func (p *Parser) parseDecorated() (ast.Stmt, error) {
	var decorators []ast.Expr
	firstPos := p.cur().Pos
	for p.at(lexer.TokenAt) {
		p.advance()
		expr, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		decorators = append(decorators, expr)
		if err := p.expectNewlineOrEOF(); err != nil {
			return nil, err
		}
		p.skipNewlines()
	}
	if p.at(lexer.TokenDef) {
		return p.parseFunc(decorators, false)
	}
	if p.at(lexer.TokenAsync) {
		p.advance()
		if p.at(lexer.TokenDef) {
			return p.parseFunc(decorators, true)
		}
		return &ast.UnsupportedStmt{Pos: firstPos, Keyword: "async", Detail: "async statements are not supported"}, nil
	}
	if p.at(lexer.TokenClass) {
		if _, err := p.parseClass(nil); err != nil {
			return nil, err
		}
		return &ast.UnsupportedStmt{Pos: firstPos, Keyword: "@decorator", Detail: "class decorators are not supported"}, nil
	}
	return nil, &ParseError{Pos: p.cur().Pos, Message: "expected def or class after decorator"}
}

func (p *Parser) parseAsyncStmt() (ast.Stmt, error) {
	tok := p.advance()
	if p.at(lexer.TokenDef) {
		return p.parseFunc(nil, true)
	}
	p.skipUnsupportedBody()
	return &ast.UnsupportedStmt{Pos: tok.Pos, Keyword: "async", Detail: "async statements are not supported"}, nil
}

func (p *Parser) parseUnsupportedStmt() (ast.Stmt, error) {
	tok := p.advance()
	p.skipUnsupportedBody()
	// Also skip trailing except/finally clauses if this was a try statement
	if tok.Type == lexer.TokenTry {
		p.skipNewlines()
		for p.at(lexer.TokenExcept) || p.at(lexer.TokenFinally) || p.at(lexer.TokenElse) {
			p.advance()
			p.skipUnsupportedBody()
			p.skipNewlines()
		}
	}
	return &ast.UnsupportedStmt{
		Pos:     tok.Pos,
		Keyword: tok.Literal,
		Detail:  fmt.Sprintf("%q statements are not supported for transpilation", tok.Literal),
	}, nil
}

func (p *Parser) skipUnsupportedBody() {
	for !p.at(lexer.TokenNewline) && !p.at(lexer.TokenEOF) && !p.at(lexer.TokenDedent) {
		p.advance()
	}
	if p.at(lexer.TokenNewline) {
		p.advance()
	}
	p.skipNewlines()
	if p.at(lexer.TokenIndent) {
		depth := 0
		for !p.at(lexer.TokenEOF) {
			if p.at(lexer.TokenIndent) {
				depth++
			} else if p.at(lexer.TokenDedent) {
				depth--
				if depth == 0 {
					p.advance()
					break
				}
			}
			p.advance()
		}
	}
}

func (p *Parser) parseClass(directives []ast.Directive) (*ast.ClassDecl, error) {
	tok := p.advance() // class
	nameTok, err := p.expect(lexer.TokenIdent)
	if err != nil {
		return nil, err
	}

	var bases []string
	if p.at(lexer.TokenLParen) {
		p.advance()
		for !p.at(lexer.TokenRParen) && !p.at(lexer.TokenEOF) {
			baseTok, err := p.expect(lexer.TokenIdent)
			if err != nil {
				return nil, err
			}
			bases = append(bases, baseTok.Literal)
			if p.at(lexer.TokenComma) {
				p.advance()
			} else {
				break
			}
		}
		if _, err := p.expect(lexer.TokenRParen); err != nil {
			return nil, err
		}
	}

	if _, err := p.expect(lexer.TokenColon); err != nil {
		return nil, err
	}
	if _, err := p.expect(lexer.TokenNewline); err != nil {
		return nil, err
	}
	p.skipNewlines()
	if _, err := p.expect(lexer.TokenIndent); err != nil {
		return nil, err
	}

	cls := &ast.ClassDecl{
		Pos:        tok.Pos,
		Name:       nameTok.Literal,
		Bases:      bases,
		Directives: directives,
	}

	var pendingDirectives []ast.Directive
	p.skipNewlines()
	for !p.at(lexer.TokenDedent) && !p.at(lexer.TokenEOF) {
		switch p.cur().Type {
		case lexer.TokenDirective:
			dTok := p.advance()
			if err := p.expectNewlineOrEOF(); err != nil {
				return nil, err
			}
			pendingDirectives = append(pendingDirectives, ast.Directive{
				Pos:     dTok.Pos,
				Payload: dTok.Literal,
			})
		case lexer.TokenPass:
			p.advance()
			if err := p.expectNewlineOrEOF(); err != nil {
				return nil, err
			}
			if len(pendingDirectives) > 0 {
				cls.MisplacedDirectives = append(cls.MisplacedDirectives, pendingDirectives...)
				pendingDirectives = nil
			}
		case lexer.TokenDef:
			fn, err := p.parseFunc(nil, false)
			if err != nil {
				return nil, err
			}
			if len(pendingDirectives) > 0 {
				cls.MisplacedDirectives = append(cls.MisplacedDirectives, pendingDirectives...)
				pendingDirectives = nil
			}
			cls.Methods = append(cls.Methods, fn)
		case lexer.TokenIdent:
			fieldTok := p.advance()
			field := &ast.FieldDecl{Pos: fieldTok.Pos, Name: fieldTok.Literal}
			if p.at(lexer.TokenColon) {
				p.advance()
				te, err := p.parseTypeExpr()
				if err != nil {
					return nil, err
				}
				field.Type = te
			}
			if p.at(lexer.TokenAssign) {
				p.advance()
				val, err := p.parseExpr()
				if err != nil {
					return nil, err
				}
				field.Default = val
			}
			if len(pendingDirectives) > 0 {
				field.Directives = append(field.Directives, pendingDirectives...)
				pendingDirectives = nil
			}
			if p.at(lexer.TokenDirective) {
				dTok := p.advance()
				field.Directives = append(field.Directives, ast.Directive{
					Pos:     dTok.Pos,
					Payload: dTok.Literal,
				})
			}
			if err := p.expectNewlineOrEOF(); err != nil {
				return nil, err
			}
			cls.Fields = append(cls.Fields, field)
		default:
			return nil, &ParseError{
				Pos:     p.cur().Pos,
				Message: fmt.Sprintf("unexpected token %s in class body", p.cur().Type.String()),
			}
		}
		p.skipNewlines()
	}

	if len(pendingDirectives) > 0 {
		cls.MisplacedDirectives = append(cls.MisplacedDirectives, pendingDirectives...)
	}

	if _, err := p.expect(lexer.TokenDedent); err != nil {
		return nil, err
	}
	return cls, nil
}

func (p *Parser) parseFunc(decorators []ast.Expr, isAsync bool) (*ast.FuncDecl, error) {
	tok := p.advance() // def
	nameTok, err := p.expect(lexer.TokenIdent)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(lexer.TokenLParen); err != nil {
		return nil, err
	}

	var params []*ast.Param
	for !p.at(lexer.TokenRParen) && !p.at(lexer.TokenEOF) {
		paramPos := p.cur().Pos
		varArgs := false
		kwArgs := false
		if p.at(lexer.TokenDoubleStar) {
			kwArgs = true
			p.advance()
		} else if p.at(lexer.TokenStar) {
			varArgs = true
			p.advance()
		}
		pName, err := p.expect(lexer.TokenIdent)
		if err != nil {
			return nil, err
		}
		param := &ast.Param{
			Pos:     paramPos,
			Name:    pName.Literal,
			VarArgs: varArgs,
			KwArgs:  kwArgs,
		}
		if p.at(lexer.TokenColon) {
			p.advance()
			te, err := p.parseTypeExpr()
			if err != nil {
				return nil, err
			}
			param.Type = te
		}
		if p.at(lexer.TokenAssign) {
			p.advance()
			defVal, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			param.Default = defVal
		}
		params = append(params, param)
		if p.at(lexer.TokenComma) {
			p.advance()
		} else {
			break
		}
	}

	if _, err := p.expect(lexer.TokenRParen); err != nil {
		return nil, err
	}

	var retType *ast.TypeExpr
	if p.at(lexer.TokenArrow) {
		p.advance()
		retType, err = p.parseTypeExpr()
		if err != nil {
			return nil, err
		}
	}

	if _, err := p.expect(lexer.TokenColon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}

	return &ast.FuncDecl{
		Pos:        tok.Pos,
		Name:       nameTok.Literal,
		Params:     params,
		ReturnType: retType,
		Body:       body,
		Decorators: decorators,
		IsAsync:    isAsync,
	}, nil
}

func (p *Parser) parseTypeExpr() (*ast.TypeExpr, error) {
	first, err := p.parseSingleTypeExpr()
	if err != nil {
		return nil, err
	}
	if !p.at(lexer.TokenPipe) {
		return first, nil
	}
	members := []*ast.TypeExpr{first}
	for p.at(lexer.TokenPipe) {
		p.advance()
		next, err := p.parseSingleTypeExpr()
		if err != nil {
			return nil, err
		}
		members = append(members, next)
	}
	return &ast.TypeExpr{Pos: first.Pos, Union: members}, nil
}

func (p *Parser) parseSingleTypeExpr() (*ast.TypeExpr, error) {
	tok := p.cur()
	var qualifier, name string
	if tok.Type == lexer.TokenIdent {
		name = p.advance().Literal
		if p.at(lexer.TokenDot) {
			p.advance()
			memberTok, err := p.expect(lexer.TokenIdent)
			if err != nil {
				return nil, err
			}
			qualifier = name
			name = memberTok.Literal
		}
	} else if tok.Type == lexer.TokenNone {
		name = p.advance().Literal
	} else {
		return nil, &ParseError{
			Pos:     tok.Pos,
			Message: fmt.Sprintf("expected type name, got %s (%q)", tok.Type.String(), tok.Literal),
		}
	}

	te := &ast.TypeExpr{Pos: tok.Pos, Qualifier: qualifier, Name: name}
	if p.at(lexer.TokenLBracket) {
		p.advance()
		for !p.at(lexer.TokenRBracket) && !p.at(lexer.TokenEOF) {
			arg, err := p.parseTypeExpr()
			if err != nil {
				return nil, err
			}
			te.Args = append(te.Args, arg)
			if p.at(lexer.TokenComma) {
				p.advance()
			} else {
				break
			}
		}
		if _, err := p.expect(lexer.TokenRBracket); err != nil {
			return nil, err
		}
	}
	return te, nil
}

func (p *Parser) parseIf() (*ast.IfStmt, error) {
	tok := p.advance() // if
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(lexer.TokenColon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}

	stmt := &ast.IfStmt{Pos: tok.Pos, Cond: cond, Body: body}
	p.skipNewlines()
	for p.at(lexer.TokenElif) {
		elifTok := p.advance()
		elifCond, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(lexer.TokenColon); err != nil {
			return nil, err
		}
		elifBody, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		stmt.Elifs = append(stmt.Elifs, &ast.ElifBranch{
			Pos:  elifTok.Pos,
			Cond: elifCond,
			Body: elifBody,
		})
		p.skipNewlines()
	}

	if p.at(lexer.TokenElse) {
		p.advance()
		if _, err := p.expect(lexer.TokenColon); err != nil {
			return nil, err
		}
		elseBody, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		stmt.Else = elseBody
	}
	return stmt, nil
}

func (p *Parser) parseFor() (*ast.ForStmt, error) {
	tok := p.advance() // for
	targetTok, err := p.expect(lexer.TokenIdent)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(lexer.TokenIn); err != nil {
		return nil, err
	}
	iter, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(lexer.TokenColon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &ast.ForStmt{
		Pos:    tok.Pos,
		Target: targetTok.Literal,
		Iter:   iter,
		Body:   body,
	}, nil
}

func (p *Parser) parseWhile() (*ast.WhileStmt, error) {
	tok := p.advance() // while
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(lexer.TokenColon); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &ast.WhileStmt{
		Pos:  tok.Pos,
		Cond: cond,
		Body: body,
	}, nil
}

func (p *Parser) parseReturn() (*ast.ReturnStmt, error) {
	tok := p.advance() // return
	var val ast.Expr
	if !p.at(lexer.TokenNewline) && !p.at(lexer.TokenEOF) && !p.at(lexer.TokenDedent) {
		first, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if p.at(lexer.TokenComma) {
			elems := []ast.Expr{first}
			for p.at(lexer.TokenComma) {
				p.advance()
				if p.at(lexer.TokenNewline) || p.at(lexer.TokenEOF) || p.at(lexer.TokenDedent) {
					break
				}
				next, err := p.parseExpr()
				if err != nil {
					return nil, err
				}
				elems = append(elems, next)
			}
			val = &ast.TupleLit{Pos: first.Position(), Elements: elems}
		} else {
			val = first
		}
	}
	if err := p.expectNewlineOrEOF(); err != nil {
		return nil, err
	}
	return &ast.ReturnStmt{Pos: tok.Pos, Value: val}, nil
}

func (p *Parser) parseSimpleStmt() (ast.Stmt, error) {
	startPos := p.cur().Pos

	// Check for annotated variable declaration: ident: Type [= expr]
	if p.at(lexer.TokenIdent) && p.peek(1).Type == lexer.TokenColon {
		idTok := p.advance()
		p.advance() // :
		te, err := p.parseTypeExpr()
		if err != nil {
			return nil, err
		}
		var val ast.Expr
		if p.at(lexer.TokenAssign) {
			p.advance()
			val, err = p.parseExpr()
			if err != nil {
				return nil, err
			}
		}
		if err := p.expectNewlineOrEOF(); err != nil {
			return nil, err
		}
		return &ast.AssignStmt{
			Pos:    startPos,
			Target: &ast.IdentExpr{Pos: idTok.Pos, Name: idTok.Literal},
			Type:   te,
			Op:     "=",
			Value:  val,
		}, nil
	}

	expr, err := p.parseExpr()
	if err != nil {
		return nil, err
	}

	switch p.cur().Type {
	case lexer.TokenAssign, lexer.TokenPlusEq, lexer.TokenMinusEq, lexer.TokenStarEq, lexer.TokenSlashEq:
		opTok := p.advance()
		val, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if err := p.expectNewlineOrEOF(); err != nil {
			return nil, err
		}
		return &ast.AssignStmt{
			Pos:    startPos,
			Target: expr,
			Op:     opTok.Literal,
			Value:  val,
		}, nil
	}

	if err := p.expectNewlineOrEOF(); err != nil {
		return nil, err
	}
	return &ast.ExprStmt{Pos: startPos, Expr: expr}, nil
}

// --- Expressions ---

func (p *Parser) parseExpr() (ast.Expr, error) {
	return p.parseTernary()
}

func (p *Parser) parseTernary() (ast.Expr, error) {
	thenExpr, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.at(lexer.TokenIf) {
		ifTok := p.advance()
		cond, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(lexer.TokenElse); err != nil {
			return nil, err
		}
		elseExpr, err := p.parseTernary()
		if err != nil {
			return nil, err
		}
		return &ast.TernaryExpr{
			Pos:  ifTok.Pos,
			Then: thenExpr,
			Cond: cond,
			Else: elseExpr,
		}, nil
	}
	return thenExpr, nil
}

func (p *Parser) parseOr() (ast.Expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.at(lexer.TokenOr) {
		op := p.advance()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &ast.BinaryExpr{Pos: op.Pos, Op: "or", Left: left, Right: right}
	}
	return left, nil
}

func (p *Parser) parseAnd() (ast.Expr, error) {
	left, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for p.at(lexer.TokenAnd) {
		op := p.advance()
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		left = &ast.BinaryExpr{Pos: op.Pos, Op: "and", Left: left, Right: right}
	}
	return left, nil
}

func (p *Parser) parseNot() (ast.Expr, error) {
	if p.at(lexer.TokenNot) {
		op := p.advance()
		operand, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return &ast.UnaryExpr{Pos: op.Pos, Op: "not", Operand: operand}, nil
	}
	return p.parseComparison()
}

func (p *Parser) parseComparison() (ast.Expr, error) {
	left, err := p.parseAdditive()
	if err != nil {
		return nil, err
	}
	for {
		tok := p.cur()
		var opStr string
		switch tok.Type {
		case lexer.TokenEq, lexer.TokenNotEq, lexer.TokenLt, lexer.TokenLtEq, lexer.TokenGt, lexer.TokenGtEq, lexer.TokenIn:
			p.advance()
			opStr = tok.Literal
		case lexer.TokenNot:
			if p.peek(1).Type == lexer.TokenIn {
				p.advance()
				p.advance()
				opStr = "not in"
			} else {
				return left, nil
			}
		case lexer.TokenIs:
			p.advance()
			if p.at(lexer.TokenNot) {
				p.advance()
				opStr = "is not"
			} else {
				opStr = "is"
			}
		default:
			return left, nil
		}
		right, err := p.parseAdditive()
		if err != nil {
			return nil, err
		}
		left = &ast.BinaryExpr{Pos: tok.Pos, Op: opStr, Left: left, Right: right}
	}
}

func (p *Parser) parseAdditive() (ast.Expr, error) {
	left, err := p.parseMultiplicative()
	if err != nil {
		return nil, err
	}
	for p.at(lexer.TokenPlus) || p.at(lexer.TokenMinus) {
		op := p.advance()
		right, err := p.parseMultiplicative()
		if err != nil {
			return nil, err
		}
		left = &ast.BinaryExpr{Pos: op.Pos, Op: op.Literal, Left: left, Right: right}
	}
	return left, nil
}

func (p *Parser) parseMultiplicative() (ast.Expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.at(lexer.TokenStar) || p.at(lexer.TokenSlash) || p.at(lexer.TokenDoubleSlash) || p.at(lexer.TokenPercent) {
		op := p.advance()
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &ast.BinaryExpr{Pos: op.Pos, Op: op.Literal, Left: left, Right: right}
	}
	return left, nil
}

func (p *Parser) parseUnary() (ast.Expr, error) {
	if p.at(lexer.TokenMinus) || p.at(lexer.TokenPlus) {
		op := p.advance()
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &ast.UnaryExpr{Pos: op.Pos, Op: op.Literal, Operand: operand}, nil
	}
	return p.parsePower()
}

func (p *Parser) parsePower() (ast.Expr, error) {
	base, err := p.parsePostfix()
	if err != nil {
		return nil, err
	}
	if p.at(lexer.TokenDoubleStar) {
		op := p.advance()
		exp, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &ast.BinaryExpr{Pos: op.Pos, Op: "**", Left: base, Right: exp}, nil
	}
	return base, nil
}

func (p *Parser) parsePostfix() (ast.Expr, error) {
	expr, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		switch p.cur().Type {
		case lexer.TokenDot:
			p.advance()
			attr, err := p.expect(lexer.TokenIdent)
			if err != nil {
				return nil, err
			}
			expr = &ast.AttrExpr{Pos: attr.Pos, Object: expr, Attr: attr.Literal}
		case lexer.TokenLBracket:
			tok := p.advance()
			var start, stop, step ast.Expr
			isSlice := false

			if p.at(lexer.TokenColon) {
				isSlice = true
			} else {
				var err error
				start, err = p.parseExpr()
				if err != nil {
					return nil, err
				}
				if p.at(lexer.TokenColon) {
					isSlice = true
				}
			}

			if isSlice {
				p.advance() // first ':'
				if !p.at(lexer.TokenColon) && !p.at(lexer.TokenRBracket) {
					var err error
					stop, err = p.parseExpr()
					if err != nil {
						return nil, err
					}
				}
				if p.at(lexer.TokenColon) {
					p.advance() // second ':'
					if !p.at(lexer.TokenRBracket) {
						var err error
						step, err = p.parseExpr()
						if err != nil {
							return nil, err
						}
					}
				}
				if _, err := p.expect(lexer.TokenRBracket); err != nil {
					return nil, err
				}
				expr = &ast.SliceExpr{Pos: tok.Pos, Object: expr, Start: start, Stop: stop, Step: step}
			} else {
				if _, err := p.expect(lexer.TokenRBracket); err != nil {
					return nil, err
				}
				expr = &ast.IndexExpr{Pos: tok.Pos, Object: expr, Index: start}
			}
		case lexer.TokenLParen:
			callPos := p.advance().Pos
			var args []ast.Expr
			var kwArgs []ast.KeywordArg
			for !p.at(lexer.TokenRParen) && !p.at(lexer.TokenEOF) {
				if p.at(lexer.TokenIdent) && p.peek(1).Type == lexer.TokenAssign {
					kwTok := p.advance()
					p.advance() // =
					val, err := p.parseExpr()
					if err != nil {
						return nil, err
					}
					kwArgs = append(kwArgs, ast.KeywordArg{Pos: kwTok.Pos, Name: kwTok.Literal, Value: val})
				} else {
					arg, err := p.parseExpr()
					if err != nil {
						return nil, err
					}
					args = append(args, arg)
				}
				if p.at(lexer.TokenComma) {
					p.advance()
				} else {
					break
				}
			}
			if _, err := p.expect(lexer.TokenRParen); err != nil {
				return nil, err
			}
			expr = &ast.CallExpr{Pos: callPos, Callee: expr, Args: args, KwArgs: kwArgs}
		default:
			return expr, nil
		}
	}
}

func (p *Parser) parsePrimary() (ast.Expr, error) {
	tok := p.cur()
	switch tok.Type {
	case lexer.TokenIdent:
		p.advance()
		return &ast.IdentExpr{Pos: tok.Pos, Name: tok.Literal}, nil
	case lexer.TokenInt:
		p.advance()
		return &ast.IntLit{Pos: tok.Pos, Value: tok.Literal}, nil
	case lexer.TokenFloat:
		p.advance()
		return &ast.FloatLit{Pos: tok.Pos, Value: tok.Literal}, nil
	case lexer.TokenImag:
		p.advance()
		return &ast.ImagLit{Pos: tok.Pos, Value: tok.Literal}, nil
	case lexer.TokenString:
		p.advance()
		return &ast.StringLit{Pos: tok.Pos, Value: tok.Literal}, nil
	case lexer.TokenTrue:
		p.advance()
		return &ast.BoolLit{Pos: tok.Pos, Value: true}, nil
	case lexer.TokenFalse:
		p.advance()
		return &ast.BoolLit{Pos: tok.Pos, Value: false}, nil
	case lexer.TokenNone:
		p.advance()
		return &ast.NoneLit{Pos: tok.Pos}, nil
	case lexer.TokenLParen:
		return p.parseParenOrTuple()
	case lexer.TokenLBracket:
		return p.parseListLit()
	case lexer.TokenLBrace:
		return p.parseDictOrSetLit()
	case lexer.TokenLambda:
		return nil, &ParseError{Pos: tok.Pos, Message: "lambda expressions are not supported for transpilation"}
	default:
		return nil, &ParseError{
			Pos:     tok.Pos,
			Message: fmt.Sprintf("unexpected token %s (%q) in expression", tok.Type.String(), tok.Literal),
		}
	}
}

func (p *Parser) parseParenOrTuple() (ast.Expr, error) {
	tok := p.advance() // (
	if p.at(lexer.TokenRParen) {
		p.advance()
		return &ast.TupleLit{Pos: tok.Pos}, nil
	}
	first, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if p.at(lexer.TokenComma) {
		elems := []ast.Expr{first}
		for p.at(lexer.TokenComma) {
			p.advance()
			if p.at(lexer.TokenRParen) {
				break
			}
			elem, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			elems = append(elems, elem)
		}
		if _, err := p.expect(lexer.TokenRParen); err != nil {
			return nil, err
		}
		return &ast.TupleLit{Pos: tok.Pos, Elements: elems}, nil
	}
	if _, err := p.expect(lexer.TokenRParen); err != nil {
		return nil, err
	}
	return first, nil
}

func (p *Parser) parseListLit() (ast.Expr, error) {
	tok := p.advance() // [
	if p.at(lexer.TokenRBracket) {
		p.advance()
		return &ast.ListLit{Pos: tok.Pos}, nil
	}
	first, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if p.at(lexer.TokenFor) {
		p.advance() // for
		targetTok, err := p.expect(lexer.TokenIdent)
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(lexer.TokenIn); err != nil {
			return nil, err
		}
		iterExpr, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		var condExpr ast.Expr
		if p.at(lexer.TokenIf) {
			p.advance()
			condExpr, err = p.parseOr()
			if err != nil {
				return nil, err
			}
		}
		if _, err := p.expect(lexer.TokenRBracket); err != nil {
			return nil, err
		}
		return &ast.ListCompExpr{
			Pos:    tok.Pos,
			Elem:   first,
			Target: targetTok.Literal,
			Iter:   iterExpr,
			Cond:   condExpr,
		}, nil
	}

	elems := []ast.Expr{first}
	for p.at(lexer.TokenComma) {
		p.advance()
		if p.at(lexer.TokenRBracket) {
			break
		}
		elem, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		elems = append(elems, elem)
	}
	if _, err := p.expect(lexer.TokenRBracket); err != nil {
		return nil, err
	}
	return &ast.ListLit{Pos: tok.Pos, Elements: elems}, nil
}

func (p *Parser) parseDictOrSetLit() (ast.Expr, error) {
	tok := p.advance() // {
	if p.at(lexer.TokenRBrace) {
		p.advance()
		return &ast.DictLit{Pos: tok.Pos}, nil
	}

	first, err := p.parseExpr()
	if err != nil {
		return nil, err
	}

	// Dict literal: {k: v, ...}
	if p.at(lexer.TokenColon) {
		p.advance()
		firstVal, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		entries := []ast.DictEntry{{Key: first, Value: firstVal}}
		for p.at(lexer.TokenComma) {
			p.advance()
			if p.at(lexer.TokenRBrace) {
				break
			}
			k, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(lexer.TokenColon); err != nil {
				return nil, err
			}
			v, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			entries = append(entries, ast.DictEntry{Key: k, Value: v})
		}
		if _, err := p.expect(lexer.TokenRBrace); err != nil {
			return nil, err
		}
		return &ast.DictLit{Pos: tok.Pos, Entries: entries}, nil
	}

	// Set literal: {a, b, ...}
	elems := []ast.Expr{first}
	for p.at(lexer.TokenComma) {
		p.advance()
		if p.at(lexer.TokenRBrace) {
			break
		}
		elem, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		elems = append(elems, elem)
	}
	if _, err := p.expect(lexer.TokenRBrace); err != nil {
		return nil, err
	}
	return &ast.SetLit{Pos: tok.Pos, Elements: elems}, nil
}
