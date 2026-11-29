package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/mujdecisy/lomorf/internal/transpiler"
)

var Version = "0.1.1"

var goKeywords = map[string]bool{
	"break": true, "default": true, "func": true, "interface": true, "select": true,
	"case": true, "defer": true, "go": true, "map": true, "struct": true,
	"chan": true, "else": true, "goto": true, "package": true, "switch": true,
	"const": true, "fallthrough": true, "if": true, "range": true, "type": true,
	"continue": true, "for": true, "import": true, "return": true, "var": true,
}

func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 1
	}

	switch args[0] {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "-version", "--version", "version":
		fmt.Fprintf(stdout, "lomorf v%s\n", Version)
		return 0
	case "check":
		return runCheck(args[1:], stdout, stderr)
	case "transpile":
		return runTranspile(args[1:], stdout, stderr)
	}

	if strings.HasPrefix(args[0], "-") {
		return runFlagMode(args, stdout, stderr)
	}

	fmt.Fprintf(stderr, "unknown mode %q (expected 'check' or 'transpile')\n\n", args[0])
	printUsage(stderr)
	return 1
}

func runFlagMode(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lomorf", flag.ContinueOnError)
	fs.SetOutput(stderr)

	mode := fs.String("mode", "", "Execution mode: check or transpile")
	inDir := fs.String("in", "", "Input folder containing .py files")
	outPath := fs.String("out", "", "Output file (for single lang) or output folder (for -lang all/go,ts)")
	lang := fs.String("lang", "", "Output language: go, ts, typescript, go,ts, or all")
	pkg := fs.String("package", "", "Output Go package name (for go target)")
	showVer := fs.Bool("version", false, "Print version and exit")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVer {
		fmt.Fprintf(stdout, "lomorf v%s\n", Version)
		return 0
	}

	switch strings.ToLower(strings.TrimSpace(*mode)) {
	case "check":
		return execCheck(*inDir, fs.Args(), stdout, stderr)
	case "transpile":
		return execTranspile(*inDir, *outPath, *lang, *pkg, fs.Args(), stdout, stderr)
	case "":
		fmt.Fprintln(stderr, "error: -mode is required (supported: check, transpile)")
		printUsage(stderr)
		return 1
	default:
		fmt.Fprintf(stderr, "error: unknown -mode %q (supported: check, transpile)\n", *mode)
		return 1
	}
}

func runCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lomorf check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: lomorf check -in <input-folder>")
		fs.PrintDefaults()
	}

	inDir := fs.String("in", "", "Input folder containing .py files to check")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	return execCheck(*inDir, fs.Args(), stdout, stderr)
}

func runTranspile(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lomorf transpile", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: lomorf transpile -in <input-folder> -out <output-file|dir> -lang <go|ts|all> [-package <name>]")
		fs.PrintDefaults()
	}

	inDir := fs.String("in", "", "Input folder containing .py files")
	outPath := fs.String("out", "", "Output file path (single lang) or output folder (-lang all)")
	lang := fs.String("lang", "", "Target language: go, ts (or typescript), go,ts, or all")
	pkg := fs.String("package", "", "Output Go package name (optional; defaults to input folder name)")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	return execTranspile(*inDir, *outPath, *lang, *pkg, fs.Args(), stdout, stderr)
}

func resolveInputDir(inDir string, extraArgs []string) (string, error) {
	dir := strings.TrimSpace(inDir)
	if dir == "" && len(extraArgs) == 1 {
		dir = strings.TrimSpace(extraArgs[0])
	} else if len(extraArgs) > 0 {
		return "", fmt.Errorf("unexpected positional arguments %v (pass a single folder via -in <dir>)", extraArgs)
	}
	if dir == "" {
		return "", fmt.Errorf("-in is required (must be a folder containing .py files)")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("input %q must be a directory (individual files are not accepted)", dir)
	}
	return dir, nil
}

func execCheck(inDir string, extraArgs []string, stdout, stderr io.Writer) int {
	dir, err := resolveInputDir(inDir, extraArgs)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	modules, err := transpiler.CheckDir(dir)
	if err != nil {
		fmt.Fprintf(stderr, "FAILED %s:\n%v\n", dir, err)
		return 1
	}
	fmt.Fprintf(stdout, "OK %s (%d file(s))\n", dir, len(modules))
	return 0
}

func execTranspile(inDir, outPath, lang, pkg string, extraArgs []string, stdout, stderr io.Writer) int {
	dir, err := resolveInputDir(inDir, extraArgs)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if strings.TrimSpace(outPath) == "" {
		fmt.Fprintln(stderr, "error: -out is required (output file or folder path)")
		return 1
	}
	if strings.TrimSpace(lang) == "" {
		fmt.Fprintln(stderr, "error: -lang is required (supported: go, ts, typescript, go,ts, all)")
		return 1
	}

	opts, singleLang, err := parseLang(lang, pkg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if pkg != "" && !isValidGoIdentifier(pkg) {
		fmt.Fprintf(stderr, "error: invalid Go package name %q\n", pkg)
		return 1
	}

	pkgName := pkg
	if pkgName == "" {
		pkgName = transpiler.DeriveGoPackageName(dir)
	}
	opts.GoPackage = pkgName

	dirStem := transpiler.DeriveGoPackageName(dir)
	var outGoFile, outTSFile string

	outIsDir := isExistingDir(outPath) || strings.HasSuffix(outPath, string(os.PathSeparator)) || strings.HasSuffix(outPath, "/")

	switch singleLang {
	case "go":
		if outIsDir {
			outGoFile = filepath.Join(outPath, pkgName+".go")
		} else {
			outGoFile = outPath
		}
	case "ts":
		if outIsDir {
			outTSFile = filepath.Join(outPath, dirStem+".ts")
		} else {
			outTSFile = outPath
		}
	default:
		// Both Go and TypeScript: produce ONE .go file and ONE .ts file
		ext := strings.ToLower(filepath.Ext(outPath))
		if ext == ".go" || ext == ".ts" {
			base := strings.TrimSuffix(outPath, filepath.Ext(outPath))
			outGoFile = base + ".go"
			outTSFile = base + ".ts"
		} else {
			if info, err := os.Stat(outPath); err == nil && !info.IsDir() {
				fmt.Fprintf(stderr, "error: -out %q is an existing file; pass a folder or base path when transpiling both Go and TypeScript\n", outPath)
				return 1
			}
			outGoFile = filepath.Join(outPath, pkgName+".go")
			outTSFile = filepath.Join(outPath, dirStem+".ts")
		}
	}

	if _, err := transpiler.TranspileDir(dir, outGoFile, outTSFile, opts); err != nil {
		fmt.Fprintf(stderr, "FAILED %s:\n%v\n", dir, err)
		return 1
	}

	if outGoFile != "" {
		fmt.Fprintf(stdout, "Transpiled %s -> %s (go)\n", dir, outGoFile)
	}
	if outTSFile != "" {
		fmt.Fprintf(stdout, "Transpiled %s -> %s (ts)\n", dir, outTSFile)
	}
	return 0
}

func parseLang(lang string, pkg string) (transpiler.Options, string, error) {
	opts := transpiler.Options{GoPackage: pkg}
	norm := strings.TrimSpace(strings.ToLower(lang))
	if norm == "all" {
		opts.EmitGo = true
		opts.EmitTS = true
		return opts, "", nil
	}

	for _, part := range strings.Split(norm, ",") {
		switch strings.TrimSpace(part) {
		case "go":
			opts.EmitGo = true
		case "ts", "typescript":
			opts.EmitTS = true
		case "":
		default:
			return opts, "", fmt.Errorf("unknown output language %q (supported: go, ts, typescript, go,ts, all)", part)
		}
	}
	if !opts.EmitGo && !opts.EmitTS {
		return opts, "", fmt.Errorf("at least one output language must be specified (go, ts, or all)")
	}
	if opts.EmitGo && !opts.EmitTS {
		return opts, "go", nil
	}
	if opts.EmitTS && !opts.EmitGo {
		return opts, "ts", nil
	}
	return opts, "", nil
}

func isExistingDir(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isValidGoIdentifier(name string) bool {
	if name == "" || goKeywords[name] {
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

func printUsage(w io.Writer) {
	fmt.Fprint(w, `lomorf - Validate and transpile a folder of strictly-typed Python files into a single Go and/or TypeScript file

Usage:
  lomorf check -in <input-folder>
  lomorf transpile -in <input-folder> -out <output-file|dir> -lang <go|ts|all> [-package <name>]

  (Also supports -mode flag style:)
  lomorf -mode check -in <input-folder>
  lomorf -mode transpile -in <input-folder> -out <output-file|dir> -lang <go|ts|all> [-package <name>]

Modes:
  check       Validate all .py files in the input folder (syntax, indentation, same-folder-only
              imports, mandatory types, cross-file symbol collisions, and safety rules).
  transpile   Validate all .py files in the input folder and bundle them into ONE Go file
              and/or ONE TypeScript file.

Flags:
  -mode       Execution mode when not using subcommand: check | transpile
  -in         Input folder containing .py files (individual files are not accepted)
  -out        Output file path (single lang) or output folder/base path (-lang all / go,ts)
  -lang       Output language: go | ts | typescript | go,ts | all
  -package    Go package name for generated Go output (defaults to input folder name)
  -version    Print version information
`)
}
