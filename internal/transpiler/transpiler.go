package transpiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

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
	Filename string
	GoCode   string
	TSCode   string
	Checked  *checker.CheckedModule
}

func DefaultOptions() Options {
	return Options{
		EmitGo: true,
		EmitTS: true,
	}
}

// CheckSource validates Python source syntax, formatting/indentation, and all mandatory transpilation rules.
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

// CheckFile reads and validates a Python file without emitting any transpiled output.
func CheckFile(inputPath string) (*checker.CheckedModule, error) {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", inputPath, err)
	}
	return CheckSource(inputPath, string(data))
}

func TranspileSource(filename string, src string, opts Options) (*Result, error) {
	checked, err := CheckSource(filename, src)
	if err != nil {
		return nil, err
	}

	res := &Result{
		Filename: filename,
		Checked:  checked,
	}

	if opts.EmitGo {
		pkg := opts.GoPackage
		if pkg == "" {
			pkg = deriveGoPackageName(filename)
		}
		goCode, err := gogen.Generate(checked, pkg)
		if err != nil {
			return nil, fmt.Errorf("go codegen for %s: %w", filename, err)
		}
		res.GoCode = goCode
	}

	if opts.EmitTS {
		tsCode, err := tsgen.Generate(checked)
		if err != nil {
			return nil, fmt.Errorf("typescript codegen for %s: %w", filename, err)
		}
		res.TSCode = tsCode
	}

	return res, nil
}

// TranspileToFile transpiles a single Python input file to an explicit output file path for one language ("go" or "ts").
func TranspileToFile(inputPath string, outFile string, lang string, goPkg string) (*Result, error) {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", inputPath, err)
	}

	normLang := strings.TrimSpace(strings.ToLower(lang))
	opts := Options{GoPackage: goPkg}
	switch normLang {
	case "go":
		opts.EmitGo = true
	case "ts", "typescript":
		opts.EmitTS = true
	default:
		return nil, fmt.Errorf("unsupported target language %q (supported: go, ts)", lang)
	}

	res, err := TranspileSource(inputPath, string(data), opts)
	if err != nil {
		return nil, err
	}

	if outFile != "" {
		if dir := filepath.Dir(outFile); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
		}
		content := res.GoCode
		if opts.EmitTS {
			content = res.TSCode
		}
		if err := os.WriteFile(outFile, []byte(content), 0o644); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// TranspileFile transpiles a Python input file into an output directory structure (<outDir>/go/<pkg>/<stem>.go and/or <outDir>/ts/<stem>.ts).
func TranspileFile(inputPath string, outDir string, opts Options) (*Result, error) {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", inputPath, err)
	}

	res, err := TranspileSource(inputPath, string(data), opts)
	if err != nil {
		return nil, err
	}

	if outDir != "" {
		stem := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
		if opts.EmitGo {
			goFileStem := stem
			if strings.HasSuffix(goFileStem, "_test") {
				goFileStem += "_gen"
			}
			pkgDir := opts.GoPackage
			if pkgDir == "" {
				pkgDir = deriveGoPackageName(inputPath)
			}
			goDir := filepath.Join(outDir, "go", pkgDir)
			if err := os.MkdirAll(goDir, 0o755); err != nil {
				return nil, err
			}
			goOutPath := filepath.Join(goDir, goFileStem+".go")
			if err := os.WriteFile(goOutPath, []byte(res.GoCode), 0o644); err != nil {
				return nil, err
			}
		}
		if opts.EmitTS {
			tsDir := filepath.Join(outDir, "ts")
			if err := os.MkdirAll(tsDir, 0o755); err != nil {
				return nil, err
			}
			tsOutPath := filepath.Join(tsDir, stem+".ts")
			if err := os.WriteFile(tsOutPath, []byte(res.TSCode), 0o644); err != nil {
				return nil, err
			}
		}
	}

	return res, nil
}

func deriveGoPackageName(filename string) string {
	base := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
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
