package transpiler

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/mujdecisy/lomorf/internal/ast"
	"github.com/mujdecisy/lomorf/internal/checker"
	"github.com/mujdecisy/lomorf/internal/codegen/gogen"
	"github.com/mujdecisy/lomorf/internal/codegen/tsgen"
	"github.com/mujdecisy/lomorf/internal/lexer"
	"github.com/mujdecisy/lomorf/internal/parser"
)

type Options struct {
	GoPackage string
	EmitGo    bool
	EmitTS    bool
}

type Result struct {
	InputDir string
	GoCode   string
	TSCode   string
	Modules  []*checker.CheckedModule
}

func DefaultOptions() Options {
	return Options{
		EmitGo: true,
		EmitTS: true,
	}
}

type loadedModule struct {
	Stem    string
	Path    string
	Checked *checker.CheckedModule
	Deps    []*loadedModule
}

type moduleLoader struct {
	cache map[string]*loadedModule
	stack []string
}

func newModuleLoader() *moduleLoader {
	return &moduleLoader{
		cache: make(map[string]*loadedModule),
	}
}

func (l *moduleLoader) loadFile(inputPath string, importPos lexer.Position) (*loadedModule, error) {
	absPath, err := filepath.Abs(inputPath)
	if err != nil {
		return nil, fmt.Errorf("resolve path %s: %w", inputPath, err)
	}

	for i, active := range l.stack {
		if active == absPath {
			var cycle []string
			for _, p := range l.stack[i:] {
				cycle = append(cycle, filepath.Base(p))
			}
			cycle = append(cycle, filepath.Base(absPath))
			return nil, &checker.ValidationError{
				Diagnostics: []checker.Diagnostic{
					{
						File:    inputPath,
						Pos:     importPos,
						Code:    checker.ErrCircularImport,
						Message: fmt.Sprintf("circular import detected: %s", strings.Join(cycle, " -> ")),
					},
				},
			}
		}
	}

	if cached, ok := l.cache[absPath]; ok {
		return cached, nil
	}

	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", inputPath, err)
	}

	tokens, err := lexer.Tokenize(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", inputPath, err)
	}

	mod, err := parser.Parse(inputPath, tokens)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", inputPath, err)
	}

	l.stack = append(l.stack, absPath)
	defer func() {
		l.stack = l.stack[:len(l.stack)-1]
	}()

	dir := filepath.Dir(absPath)
	siblingMap := make(map[string]*checker.CheckedModule)
	var allDeps []*loadedModule
	seenDeps := make(map[string]bool)

	for _, stmt := range mod.Stmts {
		imp, ok := stmt.(*ast.ImportStmt)
		if !ok {
			continue
		}
		if imp.RelativeDots > 1 {
			continue
		}
		candidates := collectLocalImportCandidates(imp)
		for _, cand := range candidates {
			if _, already := siblingMap[cand.name]; already {
				continue
			}
			siblingPath := filepath.Join(dir, cand.name+".py")
			info, statErr := os.Stat(siblingPath)
			if statErr != nil || info.IsDir() {
				continue
			}
			depMod, err := l.loadFile(siblingPath, cand.pos)
			if err != nil {
				return nil, err
			}
			siblingMap[cand.name] = depMod.Checked
			for _, trans := range depMod.Deps {
				if !seenDeps[trans.Path] {
					seenDeps[trans.Path] = true
					allDeps = append(allDeps, trans)
				}
			}
			if !seenDeps[depMod.Path] {
				seenDeps[depMod.Path] = true
				allDeps = append(allDeps, depMod)
			}
		}
	}

	checked, err := checker.CheckWithImports(mod, siblingMap)
	if err != nil {
		return nil, err
	}

	stem := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	lm := &loadedModule{
		Stem:    stem,
		Path:    absPath,
		Checked: checked,
		Deps:    allDeps,
	}
	l.cache[absPath] = lm
	return lm, nil
}

type importCandidate struct {
	name string
	pos  lexer.Position
}

func collectLocalImportCandidates(imp *ast.ImportStmt) []importCandidate {
	var out []importCandidate
	if !imp.IsFrom || (imp.RelativeDots == 1 && imp.Module == "") {
		for _, item := range imp.Items {
			if item.Name != "" && item.Name != "*" && !strings.Contains(item.Name, ".") {
				out = append(out, importCandidate{name: item.Name, pos: item.Pos})
			}
		}
		return out
	}
	if imp.Module != "" && !strings.Contains(imp.Module, ".") {
		out = append(out, importCandidate{name: imp.Module, pos: imp.Pos})
	}
	return out
}

// CheckSource validates standalone Python source syntax, formatting/indentation, and all mandatory transpilation rules.
func CheckSource(filename string, src string) (*checker.CheckedModule, error) {
	tokens, err := lexer.Tokenize(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}

	mod, err := parser.Parse(filename, tokens)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}

	checked, err := checker.Check(mod)
	if err != nil {
		return nil, err
	}
	return checked, nil
}

// TranspileSource transpiles standalone Python source into Go and/or TypeScript strings.
func TranspileSource(filename string, src string, opts Options) (*Result, error) {
	checked, err := CheckSource(filename, src)
	if err != nil {
		return nil, err
	}

	res := &Result{
		InputDir: filepath.Dir(filename),
		Modules:  []*checker.CheckedModule{checked},
	}

	if opts.EmitGo {
		pkg := opts.GoPackage
		if pkg == "" {
			pkg = DeriveGoPackageName(filename)
		}
		goCode, err := gogen.GenerateBundle(res.Modules, pkg)
		if err != nil {
			return nil, fmt.Errorf("go codegen for %s: %w", filename, err)
		}
		res.GoCode = goCode
	}

	if opts.EmitTS {
		tsCode, err := tsgen.GenerateBundle(res.Modules)
		if err != nil {
			return nil, fmt.Errorf("typescript codegen for %s: %w", filename, err)
		}
		res.TSCode = tsCode
	}

	return res, nil
}

// CheckDir validates every .py file in a directory (rejecting non-directory paths),
// resolves same-folder sibling imports in topological order, and verifies there are no cross-file symbol collisions.
func CheckDir(inputDir string) ([]*checker.CheckedModule, error) {
	info, err := os.Stat(inputDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("input %q must be a directory (individual files are not accepted)", inputDir)
	}

	entries, err := os.ReadDir(inputDir)
	if err != nil {
		return nil, err
	}
	var pyFiles []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".py") {
			pyFiles = append(pyFiles, filepath.Join(inputDir, e.Name()))
		}
	}
	sort.Strings(pyFiles)
	if len(pyFiles) == 0 {
		return nil, fmt.Errorf("no .py files found in directory %q", inputDir)
	}

	loader := newModuleLoader()
	var ordered []*loadedModule
	seen := make(map[string]bool)

	for _, f := range pyFiles {
		lm, err := loader.loadFile(f, lexer.Position{Line: 1, Column: 1})
		if err != nil {
			return nil, err
		}
		for _, dep := range lm.Deps {
			if !seen[dep.Path] {
				seen[dep.Path] = true
				ordered = append(ordered, dep)
			}
		}
		if !seen[lm.Path] {
			seen[lm.Path] = true
			ordered = append(ordered, lm)
		}
	}

	// Ensure no duplicate top-level symbols across all files in the bundle
	modules := make([]*checker.CheckedModule, len(ordered))
	var diags []checker.Diagnostic
	declaredBy := make(map[string]string)

	for i, lm := range ordered {
		modules[i] = lm.Checked
		base := filepath.Base(lm.Path)

		for _, cls := range lm.Checked.ClassOrder {
			if prev, dup := declaredBy[cls.Name]; dup {
				diags = append(diags, checker.Diagnostic{
					File:    lm.Checked.Module.Filename,
					Pos:     cls.Decl.Pos,
					Code:    checker.ErrDuplicateDecl,
					Message: fmt.Sprintf("class %q conflicts with symbol already declared in %s", cls.Name, prev),
				})
			} else {
				declaredBy[cls.Name] = base
			}
		}
		for _, stmt := range lm.Checked.Module.Stmts {
			if assign, ok := stmt.(*ast.AssignStmt); ok {
				if id, ok := assign.Target.(*ast.IdentExpr); ok {
					if prev, dup := declaredBy[id.Name]; dup {
						diags = append(diags, checker.Diagnostic{
							File:    lm.Checked.Module.Filename,
							Pos:     assign.Pos,
							Code:    checker.ErrDuplicateDecl,
							Message: fmt.Sprintf("variable %q conflicts with symbol already declared in %s", id.Name, prev),
						})
					} else {
						declaredBy[id.Name] = base
					}
				}
			}
		}
		for _, fn := range lm.Checked.FuncOrder {
			if prev, dup := declaredBy[fn.Name]; dup {
				diags = append(diags, checker.Diagnostic{
					File:    lm.Checked.Module.Filename,
					Pos:     fn.Decl.Pos,
					Code:    checker.ErrDuplicateDecl,
					Message: fmt.Sprintf("function %q conflicts with symbol already declared in %s", fn.Name, prev),
				})
			} else {
				declaredBy[fn.Name] = base
			}
		}
	}

	if len(diags) > 0 {
		return nil, &checker.ValidationError{Diagnostics: diags}
	}
	return modules, nil
}

// TranspileDir validates all .py files in inputDir and bundles them into ONE Go file and/or ONE TypeScript file.
func TranspileDir(inputDir string, outGoFile string, outTSFile string, opts Options) (*Result, error) {
	modules, err := CheckDir(inputDir)
	if err != nil {
		return nil, err
	}

	res := &Result{
		InputDir: inputDir,
		Modules:  modules,
	}

	if opts.EmitGo {
		pkg := opts.GoPackage
		if pkg == "" {
			pkg = DeriveGoPackageName(inputDir)
		}
		goCode, err := gogen.GenerateBundle(modules, pkg)
		if err != nil {
			return nil, fmt.Errorf("go codegen for %s: %w", inputDir, err)
		}
		res.GoCode = goCode

		if outGoFile != "" {
			if dir := filepath.Dir(outGoFile); dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return nil, err
				}
			}
			if err := os.WriteFile(outGoFile, []byte(res.GoCode), 0o644); err != nil {
				return nil, err
			}
		}
	}

	if opts.EmitTS {
		tsCode, err := tsgen.GenerateBundle(modules)
		if err != nil {
			return nil, fmt.Errorf("typescript codegen for %s: %w", inputDir, err)
		}
		res.TSCode = tsCode

		if outTSFile != "" {
			if dir := filepath.Dir(outTSFile); dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return nil, err
				}
			}
			if err := os.WriteFile(outTSFile, []byte(res.TSCode), 0o644); err != nil {
				return nil, err
			}
		}
	}

	return res, nil
}

func DeriveGoPackageName(path string) string {
	clean := filepath.Clean(path)
	base := filepath.Base(clean)
	ext := filepath.Ext(base)
	if ext == ".py" {
		base = strings.TrimSuffix(base, ext)
	}
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		if unicode.IsLetter(r) || (unicode.IsDigit(r) && b.Len() > 0) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "transpiled"
	}
	return b.String()
}
