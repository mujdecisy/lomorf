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
	Stem      string
	Namespace string
	Path      string
	Checked   *checker.CheckedModule
	Deps      []*loadedModule
}

type moduleLoader struct {
	rootDir  string
	subNsMap map[string][]string // subfolder namespace -> sorted abs paths of .py files in that subfolder
	cache    map[string]*loadedModule
	nsCache  map[string]*loadedPackageNamespace
	stack    []string
}

type loadedPackageNamespace struct {
	Synthetic *checker.CheckedModule
	Modules   []*loadedModule
}

func newModuleLoader(rootDir string, subNsMap map[string][]string) *moduleLoader {
	return &moduleLoader{
		rootDir:  rootDir,
		subNsMap: subNsMap,
		cache:    make(map[string]*loadedModule),
		nsCache:  make(map[string]*loadedPackageNamespace),
	}
}

func (l *moduleLoader) namespaceForPath(absPath string) string {
	dir := filepath.Dir(absPath)
	if dir == l.rootDir {
		return ""
	}
	if filepath.Dir(dir) == l.rootDir {
		return filepath.Base(dir)
	}
	return ""
}

func (l *moduleLoader) loadNamespace(ns string, importPos lexer.Position) (*loadedPackageNamespace, error) {
	if cached, ok := l.nsCache[ns]; ok {
		return cached, nil
	}
	files, ok := l.subNsMap[ns]
	if !ok || len(files) == 0 {
		return nil, nil
	}

	merged := &checker.CheckedModule{
		Namespace:     ns,
		Classes:       make(map[string]*checker.ClassInfo),
		LocalClasses:  make(map[string]*checker.ClassInfo),
		Funcs:         make(map[string]*checker.FuncInfo),
		LocalFuncs:    make(map[string]*checker.FuncInfo),
		Globals:       make(map[string]*checker.Type),
		LocalGlobals:  make(map[string]*checker.Type),
		GlobalOrigins: make(map[string]checker.SymbolRef),
	}

	var ordered []*loadedModule
	seen := make(map[string]bool)

	for _, f := range files {
		lm, err := l.loadFile(f, importPos)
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

		for k, v := range lm.Checked.LocalClasses {
			merged.Classes[k] = v
			merged.LocalClasses[k] = v
		}
		for k, v := range lm.Checked.LocalFuncs {
			merged.Funcs[k] = v
			merged.LocalFuncs[k] = v
		}
		for k, v := range lm.Checked.LocalGlobals {
			merged.Globals[k] = v
			merged.LocalGlobals[k] = v
			merged.GlobalOrigins[k] = checker.SymbolRef{Namespace: ns, Name: k}
		}
	}

	pkg := &loadedPackageNamespace{
		Synthetic: merged,
		Modules:   ordered,
	}
	l.nsCache[ns] = pkg
	return pkg, nil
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
				cycle = append(cycle, l.relDisplay(p))
			}
			cycle = append(cycle, l.relDisplay(absPath))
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

	curDir := filepath.Dir(absPath)
	curNS := l.namespaceForPath(absPath)
	availableImports := make(map[string]*checker.CheckedModule)
	var allDeps []*loadedModule
	seenDeps := make(map[string]bool)

	addDep := func(dm *loadedModule) {
		for _, trans := range dm.Deps {
			if !seenDeps[trans.Path] {
				seenDeps[trans.Path] = true
				allDeps = append(allDeps, trans)
			}
		}
		if !seenDeps[dm.Path] {
			seenDeps[dm.Path] = true
			allDeps = append(allDeps, dm)
		}
	}

	for _, stmt := range mod.Stmts {
		imp, ok := stmt.(*ast.ImportStmt)
		if !ok {
			continue
		}
		candidates := collectImportCandidates(imp)
		for _, cand := range candidates {
			if _, already := availableImports[cand.key]; already {
				continue
			}
			resolvedMod, resolvedDeps, err := l.resolveCandidate(curDir, curNS, absPath, cand)
			if err != nil {
				return nil, err
			}
			if resolvedMod != nil {
				availableImports[cand.key] = resolvedMod
				for _, dm := range resolvedDeps {
					addDep(dm)
				}
			}
		}
	}

	checked, err := checker.CheckModule(mod, curNS, availableImports)
	if err != nil {
		return nil, err
	}

	stem := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	lm := &loadedModule{
		Stem:      stem,
		Namespace: curNS,
		Path:      absPath,
		Checked:   checked,
		Deps:      allDeps,
	}
	l.cache[absPath] = lm
	return lm, nil
}

func (l *moduleLoader) relDisplay(absPath string) string {
	if rel, err := filepath.Rel(l.rootDir, absPath); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return filepath.Base(absPath)
}

type importCandidate struct {
	key  string
	dots int
	name string
	pos  lexer.Position
}

func collectImportCandidates(imp *ast.ImportStmt) []importCandidate {
	var out []importCandidate
	if !imp.IsFrom || imp.Module == "" {
		for _, item := range imp.Items {
			if item.Name != "" && item.Name != "*" {
				out = append(out, importCandidate{
					key:  checker.ImportLookupKey(imp.RelativeDots, item.Name),
					dots: imp.RelativeDots,
					name: item.Name,
					pos:  item.Pos,
				})
			}
		}
		return out
	}
	if imp.Module != "" {
		out = append(out, importCandidate{
			key:  checker.ImportLookupKey(imp.RelativeDots, imp.Module),
			dots: imp.RelativeDots,
			name: imp.Module,
			pos:  imp.Pos,
		})
	}
	return out
}

func (l *moduleLoader) resolveCandidate(curDir, curNS, selfAbsPath string, cand importCandidate) (*checker.CheckedModule, []*loadedModule, error) {
	// Reject any relative import that climbs above rootDir
	if cand.dots > 2 || (cand.dots == 2 && curNS == "") {
		return nil, nil, nil
	}

	loadSingleFile := func(p string) (*checker.CheckedModule, []*loadedModule, error) {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			return nil, nil, nil
		}
		dm, err := l.loadFile(p, cand.pos)
		if err != nil {
			return nil, nil, err
		}
		return dm.Checked, []*loadedModule{dm}, nil
	}

	loadSubfolderNS := func(ns string) (*checker.CheckedModule, []*loadedModule, error) {
		if curNS == ns {
			// Importing own enclosing namespace package as a whole from inside itself is circular
			return nil, nil, nil
		}
		pkg, err := l.loadNamespace(ns, cand.pos)
		if err != nil || pkg == nil {
			return nil, nil, err
		}
		return pkg.Synthetic, pkg.Modules, nil
	}

	switch cand.dots {
	case 0:
		if !strings.Contains(cand.name, ".") {
			// 1. Sibling .py file in current folder
			if cm, deps, err := loadSingleFile(filepath.Join(curDir, cand.name+".py")); cm != nil || err != nil {
				return cm, deps, err
			}
			// 2. Root-level .py file (when importing from inside a subfolder)
			if curDir != l.rootDir {
				if cm, deps, err := loadSingleFile(filepath.Join(l.rootDir, cand.name+".py")); cm != nil || err != nil {
					return cm, deps, err
				}
			}
			// 3. 1-level subfolder namespace `<rootDir>/<name>/`
			return loadSubfolderNS(cand.name)
		}
		// Dotted `ns.module` (only 1-level subfolder `<rootDir>/<ns>/<module>.py`)
		parts := strings.Split(cand.name, ".")
		if len(parts) == 2 {
			if _, ok := l.subNsMap[parts[0]]; ok {
				return loadSingleFile(filepath.Join(l.rootDir, parts[0], parts[1]+".py"))
			}
		}
		return nil, nil, nil

	case 1:
		if strings.Contains(cand.name, ".") {
			if curNS == "" {
				parts := strings.Split(cand.name, ".")
				if len(parts) == 2 {
					if _, ok := l.subNsMap[parts[0]]; ok {
						return loadSingleFile(filepath.Join(l.rootDir, parts[0], parts[1]+".py"))
					}
				}
			}
			return nil, nil, nil
		}
		if cm, deps, err := loadSingleFile(filepath.Join(curDir, cand.name+".py")); cm != nil || err != nil {
			return cm, deps, err
		}
		if curNS == "" {
			return loadSubfolderNS(cand.name)
		}
		return nil, nil, nil

	case 2:
		// curNS != "" guaranteed here; `..` refers to l.rootDir
		if !strings.Contains(cand.name, ".") {
			if cm, deps, err := loadSingleFile(filepath.Join(l.rootDir, cand.name+".py")); cm != nil || err != nil {
				return cm, deps, err
			}
			return loadSubfolderNS(cand.name)
		}
		parts := strings.Split(cand.name, ".")
		if len(parts) == 2 {
			if _, ok := l.subNsMap[parts[0]]; ok {
				return loadSingleFile(filepath.Join(l.rootDir, parts[0], parts[1]+".py"))
			}
		}
		return nil, nil, nil
	}

	return nil, nil, nil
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

func isValidNamespaceIdent(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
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

// CheckDir validates every .py file in inputDir and its 1-level namespace subfolders,
// resolves imports in topological order, and verifies symbol uniqueness per namespace.
func CheckDir(inputDir string) ([]*checker.CheckedModule, error) {
	info, err := os.Stat(inputDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("input %q must be a directory (individual files are not accepted)", inputDir)
	}

	absRoot, err := filepath.Abs(inputDir)
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return nil, err
	}

	var rootPyFiles []string
	subNsMap := make(map[string][]string)
	var subNames []string

	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || name == "__pycache__" {
			continue
		}
		if !e.IsDir() {
			if strings.HasSuffix(name, ".py") {
				rootPyFiles = append(rootPyFiles, filepath.Join(absRoot, name))
			}
			continue
		}

		// 1-level subfolder -> namespace
		subPath := filepath.Join(absRoot, name)
		subEntries, err := os.ReadDir(subPath)
		if err != nil {
			return nil, err
		}
		var nsPyFiles []string
		for _, se := range subEntries {
			sName := se.Name()
			if strings.HasPrefix(sName, ".") || sName == "__pycache__" {
				continue
			}
			if se.IsDir() {
				// Reject deeper nested directories containing .py files
				nestedHasPy, err := dirContainsPyFiles(filepath.Join(subPath, sName))
				if err != nil {
					return nil, err
				}
				if nestedHasPy {
					return nil, &checker.ValidationError{
						Diagnostics: []checker.Diagnostic{
							{
								File:    filepath.Join(inputDir, name, sName),
								Pos:     lexer.Position{Line: 1, Column: 1},
								Code:    checker.ErrUnsupportedConstruct,
								Message: fmt.Sprintf("nested subfolders deeper than 1 level (%s/%s) are not supported; group files under single-level namespace folders", name, sName),
							},
						},
					}
				}
				continue
			}
			if strings.HasSuffix(sName, ".py") {
				nsPyFiles = append(nsPyFiles, filepath.Join(subPath, sName))
			}
		}
		if len(nsPyFiles) > 0 {
			if !isValidNamespaceIdent(name) {
				return nil, fmt.Errorf("subfolder name %q is not a valid namespace identifier", name)
			}
			sort.Strings(nsPyFiles)
			subNsMap[name] = nsPyFiles
			subNames = append(subNames, name)
		}
	}

	sort.Strings(rootPyFiles)
	sort.Strings(subNames)

	var allPyFiles []string
	for _, ns := range subNames {
		allPyFiles = append(allPyFiles, subNsMap[ns]...)
	}
	allPyFiles = append(allPyFiles, rootPyFiles...)

	if len(allPyFiles) == 0 {
		return nil, fmt.Errorf("no .py files found in directory %q", inputDir)
	}

	loader := newModuleLoader(absRoot, subNsMap)
	var ordered []*loadedModule
	seen := make(map[string]bool)

	for _, f := range allPyFiles {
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

	// Ensure symbol uniqueness within each namespace, and ensure root symbols don't collide with subfolder namespace names
	modules := make([]*checker.CheckedModule, len(ordered))
	var diags []checker.Diagnostic
	declaredByNS := make(map[string]map[string]string) // namespace -> symbol -> file

	getNSMap := func(ns string) map[string]string {
		m, ok := declaredByNS[ns]
		if !ok {
			m = make(map[string]string)
			declaredByNS[ns] = m
		}
		return m
	}

	for i, lm := range ordered {
		modules[i] = lm.Checked
		ns := lm.Namespace
		nsMap := getNSMap(ns)
		relFile := loader.relDisplay(lm.Path)

		checkRootNSConflict := func(pos lexer.Position, sym string) {
			if ns == "" {
				if _, isSubNS := subNsMap[sym]; isSubNS {
					diags = append(diags, checker.Diagnostic{
						File:    lm.Checked.Module.Filename,
						Pos:     pos,
						Code:    checker.ErrDuplicateDecl,
						Message: fmt.Sprintf("root symbol %q conflicts with subfolder namespace %q", sym, sym),
					})
				}
			}
		}

		for _, cls := range lm.Checked.ClassOrder {
			checkRootNSConflict(cls.Decl.Pos, cls.Name)
			if prev, dup := nsMap[cls.Name]; dup {
				diags = append(diags, checker.Diagnostic{
					File:    lm.Checked.Module.Filename,
					Pos:     cls.Decl.Pos,
					Code:    checker.ErrDuplicateDecl,
					Message: fmt.Sprintf("class %q conflicts with symbol already declared in %s", cls.Name, prev),
				})
			} else {
				nsMap[cls.Name] = relFile
			}
		}
		for _, stmt := range lm.Checked.Module.Stmts {
			if assign, ok := stmt.(*ast.AssignStmt); ok {
				if id, ok := assign.Target.(*ast.IdentExpr); ok {
					checkRootNSConflict(assign.Pos, id.Name)
					if prev, dup := nsMap[id.Name]; dup {
						diags = append(diags, checker.Diagnostic{
							File:    lm.Checked.Module.Filename,
							Pos:     assign.Pos,
							Code:    checker.ErrDuplicateDecl,
							Message: fmt.Sprintf("variable %q conflicts with symbol already declared in %s", id.Name, prev),
						})
					} else {
						nsMap[id.Name] = relFile
					}
				}
			}
		}
		for _, fn := range lm.Checked.FuncOrder {
			checkRootNSConflict(fn.Decl.Pos, fn.Name)
			if prev, dup := nsMap[fn.Name]; dup {
				diags = append(diags, checker.Diagnostic{
					File:    lm.Checked.Module.Filename,
					Pos:     fn.Decl.Pos,
					Code:    checker.ErrDuplicateDecl,
					Message: fmt.Sprintf("function %q conflicts with symbol already declared in %s", fn.Name, prev),
				})
			} else {
				nsMap[fn.Name] = relFile
			}
		}
	}

	if len(diags) > 0 {
		return nil, &checker.ValidationError{Diagnostics: diags}
	}
	return modules, nil
}

func dirContainsPyFiles(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.IsDir() {
			has, err := dirContainsPyFiles(filepath.Join(dir, e.Name()))
			if err != nil || has {
				return has, err
			}
		} else if strings.HasSuffix(e.Name(), ".py") {
			return true, nil
		}
	}
	return false, nil
}

// TranspileDir validates all .py files in inputDir (including 1-level namespace subfolders)
// and bundles them into ONE Go file and/or ONE TypeScript file.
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
