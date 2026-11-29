package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mujdecisy/lomorf/internal/cli"
)

func TestCLICheckModeFolderOnly(t *testing.T) {
	tmp := t.TempDir()
	validDir := filepath.Join(tmp, "valid_pkg")
	invalidDir := filepath.Join(tmp, "bad_pkg")
	_ = os.MkdirAll(validDir, 0o755)
	_ = os.MkdirAll(invalidDir, 0o755)

	validPy := filepath.Join(validDir, "valid.py")
	if err := os.WriteFile(validPy, []byte("def add(a: int, b: int) -> int:\n    res: int = a + b\n    return res\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invalidDir, "bad.py"), []byte("import os\ndef f() -> int:\n    return 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Individual file input MUST be rejected
	var out, errOut bytes.Buffer
	code := cli.Run([]string{"check", "-in", validPy}, &out, &errOut)
	if code == 0 {
		t.Fatalf("expected non-zero exit when passing a file instead of a folder")
	}
	if !strings.Contains(errOut.String(), "must be a directory") {
		t.Fatalf("expected directory error message, got: %s", errOut.String())
	}

	// Subcommand style on folder: lomorf check -in validDir
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{"check", "-in", validDir}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stderr: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "OK ") {
		t.Fatalf("expected OK output, got %q", out.String())
	}

	// Flag style: lomorf -mode check -in validDir
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{"-mode", "check", "-in", validDir}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0 for -mode check, got %d; stderr: %s", code, errOut.String())
	}

	// Invalid folder fails check mode
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{"check", "-in", invalidDir}, &out, &errOut)
	if code == 0 {
		t.Fatalf("expected non-zero exit code for invalid folder")
	}
	if !strings.Contains(errOut.String(), "NO_IMPORTS") {
		t.Fatalf("expected NO_IMPORTS diagnostic, got: %s", errOut.String())
	}
}

func TestCLITranspileFolderToSingleFile(t *testing.T) {
	tmp := t.TempDir()
	inDir := filepath.Join(tmp, "mathpkg")
	_ = os.MkdirAll(inDir, 0o755)
	if err := os.WriteFile(filepath.Join(inDir, "base.py"), []byte("FACTOR: int = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inDir, "ops.py"), []byte("from base import FACTOR\ndef double(x: int) -> int:\n    res: int = x * FACTOR\n    return res\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Reject individual file as -in
	var out, errOut bytes.Buffer
	code := cli.Run([]string{
		"transpile",
		"-in", filepath.Join(inDir, "ops.py"),
		"-out", filepath.Join(tmp, "out.go"),
		"-lang", "go",
	}, &out, &errOut)
	if code == 0 {
		t.Fatalf("expected transpile to reject individual file input")
	}

	// Go single-file bundle with custom package name
	outGo := filepath.Join(tmp, "custom", "my_math.go")
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{
		"transpile",
		"-in", inDir,
		"-out", outGo,
		"-lang", "go",
		"-package", "custommath",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stderr: %s", code, errOut.String())
	}
	goBytes, err := os.ReadFile(outGo)
	if err != nil {
		t.Fatalf("expected output file %s: %v", outGo, err)
	}
	goStr := string(goBytes)
	if !strings.Contains(goStr, "https://github.com/mujdecisy/lomorf") || !strings.Contains(goStr, "DO NOT EDIT") {
		t.Fatalf("expected disclaimer header in Go output:\n%s", goStr)
	}
	if !strings.Contains(goStr, "package custommath") || !strings.Contains(goStr, "const FACTOR") || !strings.Contains(goStr, "func Double") {
		t.Fatalf("expected bundled Go symbols in single file:\n%s", goStr)
	}

	// TypeScript single-file bundle (-mode flag style)
	outTS := filepath.Join(tmp, "custom", "my_math.ts")
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{
		"-mode", "transpile",
		"-in", inDir,
		"-out", outTS,
		"-lang", "ts",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0 for TS, got %d; stderr: %s", code, errOut.String())
	}
	tsBytes, err := os.ReadFile(outTS)
	if err != nil {
		t.Fatalf("expected output file %s: %v", outTS, err)
	}
	tsStr := string(tsBytes)
	if !strings.Contains(tsStr, "https://github.com/mujdecisy/lomorf") || !strings.Contains(tsStr, "DO NOT EDIT") {
		t.Fatalf("expected disclaimer header in TS output:\n%s", tsStr)
	}
	if !strings.Contains(tsStr, "export const FACTOR") || !strings.Contains(tsStr, "export function double(x: number): number") {
		t.Fatalf("expected bundled TS symbols in single file:\n%s", tsStr)
	}

	// Both languages (`-lang all`) -> exactly ONE .go file and ONE .ts file in outDir
	bothDir := filepath.Join(tmp, "both")
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{
		"transpile",
		"-in", inDir,
		"-out", bothDir,
		"-lang", "all",
		"-package", "mathpkg",
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0 for -lang all, got %d; stderr: %s", code, errOut.String())
	}
	entries, err := os.ReadDir(bothDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected exactly 2 files (1 .go + 1 .ts), got %d", len(entries))
	}
}

func TestCLIValidationErrors(t *testing.T) {
	tmp := t.TempDir()
	inDir := filepath.Join(tmp, "pkg")
	_ = os.MkdirAll(inDir, 0o755)
	inPy := filepath.Join(inDir, "a.py")
	_ = os.WriteFile(inPy, []byte("def f() -> int:\n    return 1\n"), 0o644)

	cases := []struct {
		name string
		args []string
	}{
		{"no_args", []string{}},
		{"unknown_mode", []string{"unknown"}},
		{"missing_mode_flag", []string{"-in", inDir}},
		{"file_not_dir_check", []string{"check", "-in", inPy}},
		{"file_not_dir_transpile", []string{"transpile", "-in", inPy, "-out", filepath.Join(tmp, "out.go"), "-lang", "go"}},
		{"missing_out", []string{"transpile", "-in", inDir, "-lang", "go"}},
		{"missing_lang", []string{"transpile", "-in", inDir, "-out", filepath.Join(tmp, "out.go")}},
		{"bad_lang", []string{"transpile", "-in", inDir, "-out", filepath.Join(tmp, "out.rs"), "-lang", "rust"}},
		{"bad_go_package", []string{"transpile", "-in", inDir, "-out", filepath.Join(tmp, "out.go"), "-lang", "go", "-package", "123bad"}},
		{"keyword_go_package", []string{"transpile", "-in", inDir, "-out", filepath.Join(tmp, "out.go"), "-lang", "go", "-package", "func"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := cli.Run(tc.args, &out, &errOut)
			if code == 0 {
				t.Fatalf("expected non-zero exit code for %v", tc.args)
			}
		})
	}
}
