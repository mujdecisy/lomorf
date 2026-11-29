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

var Version = "0.1.0"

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

	// Flag-driven mode invocation: lomorf -mode check ... / lomorf -mode transpile ...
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
	inPath := fs.String("in", "", "Input Python file or directory")
	outPath := fs.String("out", "", "Output file (single target) or directory (batch/multi-target)")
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
		return execCheck(*inPath, fs.Args(), stdout, stderr)
	case "transpile":
		return execTranspile(*inPath, *outPath, *lang, *pkg, fs.Args(), stdout, stderr)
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
		fmt.Fprintln(stderr, "Usage: lomorf check -in <input.py|dir>")
		fs.PrintDefaults()
	}

	inPath := fs.String("in", "", "Input Python file or directory to check")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	return execCheck(*inPath, fs.Args(), stdout, stderr)
}

func runTranspile(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lomorf transpile", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: lomorf transpile -in <input.py|dir> -out <output-file|dir> -lang <go|ts|all> [-package <name>]")
		fs.PrintDefaults()
	}

	inPath := fs.String("in", "", "Input Python file or directory")
	outPath := fs.String("out", "", "Output file (for single input & single lang) or directory")
	lang := fs.String("lang", "", "Target language: go, ts (or typescript), go,ts, or all")
	pkg := fs.String("package", "", "Output Go package name (optional; defaults to filename)")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	return execTranspile(*inPath, *outPath, *lang, *pkg, fs.Args(), stdout, stderr)
}

func execCheck(inPath string, extraArgs []string, stdout, stderr io.Writer) int {
	files, err := resolveInputFiles(inPath, extraArgs)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(files) == 0 {
		fmt.Fprintln(stderr, "error: no .py input files specified (use -in <file-or-dir>)")
		return 1
	}

	failed := false
	for _, f := range files {
		if _, err := transpiler.CheckFile(f); err != nil {
			fmt.Fprintf(stderr, "FAILED %s:\n%v\n", f, err)
			failed = true
			continue
		}
		fmt.Fprintf(stdout, "OK %s\n", f)
	}
	if failed {
		return 1
	}
	return 0
}

func execTranspile(inPath, outPath, lang, pkg string, extraArgs []string, stdout, stderr io.Writer) int {
	files, err := resolveInputFiles(inPath, extraArgs)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(files) == 0 {
		fmt.Fprintln(stderr, "error: -in is required (path to .py file or directory)")
		return 1
	}
	if strings.TrimSpace(outPath) == "" {
		fmt.Fprintln(stderr, "error: -out is required (output file or directory path)")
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

	// Single input file + single language + file-shaped -out -> write directly to that exact file path
	inIsSingleFile := len(files) == 1 && !isExistingDir(inPath)
	outIsDir := isExistingDir(outPath) || strings.HasSuffix(outPath, string(os.PathSeparator)) || strings.HasSuffix(outPath, "/")

	if inIsSingleFile && singleLang != "" && !outIsDir {
		if _, err := transpiler.TranspileToFile(files[0], outPath, singleLang, pkg); err != nil {
			fmt.Fprintf(stderr, "FAILED %s:\n%v\n", files[0], err)
			return 1
		}
		fmt.Fprintf(stdout, "Transpiled %s -> %s (%s)\n", files[0], outPath, singleLang)
		return 0
	}

	if info, err := os.Stat(outPath); err == nil && !info.IsDir() {
		fmt.Fprintf(stderr, "error: -out %q is an existing file, expected a directory for multiple inputs/targets\n", outPath)
		return 1
	}

	failed := false
	for _, f := range files {
		if _, err := transpiler.TranspileFile(f, outPath, opts); err != nil {
			fmt.Fprintf(stderr, "FAILED %s:\n%v\n", f, err)
			failed = true
			continue
		}
		fmt.Fprintf(stdout, "Transpiled %s -> %s\n", f, outPath)
	}
	if failed {
		return 1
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

func resolveInputFiles(inPath string, extraArgs []string) ([]string, error) {
	var sources []string
	if strings.TrimSpace(inPath) != "" {
		sources = append(sources, inPath)
	}
	sources = append(sources, extraArgs...)

	var files []string
	for _, src := range sources {
		collected, err := collectPythonFiles(src)
		if err != nil {
			return nil, err
		}
		files = append(files, collected...)
	}
	return files, nil
}

func collectPythonFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".py") {
			files = append(files, filepath.Join(path, e.Name()))
		}
	}
	return files, nil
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
	fmt.Fprint(w, `lomorf - Validate and transpile strictly-typed, library-free Python to Go and TypeScript

Usage:
  lomorf check -in <file.py|dir>
  lomorf transpile -in <file.py|dir> -out <file|dir> -lang <go|ts|all> [-package <name>]

  (Also supports -mode flag style:)
  lomorf -mode check -in <file.py|dir>
  lomorf -mode transpile -in <file.py|dir> -out <file|dir> -lang <go|ts|all> [-package <name>]

Modes:
  check       Validate Python syntax, formatting/indentation, no imports/libraries,
              mandatory type annotations, and transpilation safety rules.
  transpile   Run all mandatory checks and transpile Python to Go and/or TypeScript.

Flags:
  -mode       Execution mode when not using subcommand: check | transpile
  -in         Input .py file or directory containing .py files
  -out        Output file path (single file + single lang) or output directory
  -lang       Output language: go | ts | typescript | go,ts | all
  -package    Go package name for generated Go output (defaults to input filename)
  -version    Print version information
`)
}
