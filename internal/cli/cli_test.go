package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mujdecisy/lomorf/internal/cli"
)

func TestCLICheckMode(t *testing.T) {
	tmp := t.TempDir()
	validPy := filepath.Join(tmp, "valid.py")
	if err := os.WriteFile(validPy, []byte("def add(a: int, b: int) -> int:\n    res: int = a + b\n    return res\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	invalidPy := filepath.Join(tmp, "bad.py")
	if err := os.WriteFile(invalidPy, []byte("import os\ndef f() -> int:\n    return 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Subcommand style: lomorf check -in valid.py
	var out, errOut bytes.Buffer
	code := cli.Run([]string{"check", "-in", validPy}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stderr: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "OK ") {
		t.Fatalf("expected OK output, got %q", out.String())
	}

	// Flag style: lomorf -mode check -in valid.py
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{"-mode", "check", "-in", validPy}, &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0 for -mode check, got %d; stderr: %s", code, errOut.String())
	}

	// Invalid file fails check mode
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{"check", "-in", invalidPy}, &out, &errOut)
	if code == 0 {
		t.Fatalf("expected non-zero exit code for invalid file")
	}
	if !strings.Contains(errOut.String(), "NO_IMPORTS") {
		t.Fatalf("expected NO_IMPORTS diagnostic, got: %s", errOut.String())
	}
}

func TestCLITranspileSingleFileAndPackage(t *testing.T) {
	tmp := t.TempDir()
	inPy := filepath.Join(tmp, "math_ops.py")
	src := "def double(x: int) -> int:\n    res: int = x * 2\n    return res\n"
	if err := os.WriteFile(inPy, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	// Go output to explicit file with custom package name (subcommand style)
	outGo := filepath.Join(tmp, "custom", "my_math.go")
	var out, errOut bytes.Buffer
	code := cli.Run([]string{
		"transpile",
		"-in", inPy,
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
	if !strings.Contains(string(goBytes), "package custommath") {
		t.Fatalf("expected 'package custommath' in output:\n%s", string(goBytes))
	}

	// TypeScript output to explicit file (-mode flag style)
	outTS := filepath.Join(tmp, "custom", "my_math.ts")
	out.Reset()
	errOut.Reset()
	code = cli.Run([]string{
		"-mode", "transpile",
		"-in", inPy,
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
	if !strings.Contains(string(tsBytes), "export function double(x: number): number") {
		t.Fatalf("unexpected TS output:\n%s", string(tsBytes))
	}
}

func TestCLIValidationErrors(t *testing.T) {
	tmp := t.TempDir()
	inPy := filepath.Join(tmp, "a.py")
	_ = os.WriteFile(inPy, []byte("def f() -> int:\n    return 1\n"), 0o644)

	cases := []struct {
		name string
		args []string
	}{
		{"no_args", []string{}},
		{"unknown_mode", []string{"unknown"}},
		{"missing_mode_flag", []string{"-in", inPy}},
		{"missing_out", []string{"transpile", "-in", inPy, "-lang", "go"}},
		{"missing_lang", []string{"transpile", "-in", inPy, "-out", filepath.Join(tmp, "out.go")}},
		{"bad_lang", []string{"transpile", "-in", inPy, "-out", filepath.Join(tmp, "out.rs"), "-lang", "rust"}},
		{"bad_go_package", []string{"transpile", "-in", inPy, "-out", filepath.Join(tmp, "out.go"), "-lang", "go", "-package", "123bad"}},
		{"keyword_go_package", []string{"transpile", "-in", inPy, "-out", filepath.Join(tmp, "out.go"), "-lang", "go", "-package", "func"}},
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
