# lomorf

Validate and transpile strictly-typed, library-free Python files into **Go** and **TypeScript**.

## Installation

Install directly with Go:

```bash
go install github.com/mujdecisy/lomorf@latest
# or:
go install github.com/mujdecisy/lomorf/cmd/lomorf@latest
```

Or build a standalone executable from source:

```bash
go build -o lomorf .
```

## Usage

`lomorf` supports both subcommand style (`lomorf check ...`, `lomorf transpile ...`) and flag style (`lomorf -mode check ...`, `lomorf -mode transpile ...`).

### 1. Check Mode (Syntax, Formatting & Mandatory Rules)

Validates indentation/syntax, ensures no libraries/imports are used, verifies mandatory type annotations (classes, parameters, returns, globals, locals), and checks all static transpilation rules without writing any files.

```bash
# Check a single file
lomorf check -in tests/py/test.py
lomorf -mode check -in tests/py/test.py

# Check all .py files in a directory
lomorf check -in tests/py
```

### 2. Transpile Mode

Runs all mandatory checks and transpiles to Go and/or TypeScript.

```bash
# Transpile a single file to Go with a custom package name
lomorf transpile -in tests/py/test2.py -out ./out/assets.go -lang go -package assets
lomorf -mode transpile -in tests/py/test2.py -out ./out/assets.go -lang go -package assets

# Transpile a single file to TypeScript
lomorf transpile -in tests/py/test2.py -out ./out/assets.ts -lang ts

# Transpile a directory to both Go and TypeScript
lomorf transpile -in tests/py -out tests/out -lang all
```

### Flags

| Flag | Modes | Description |
| --- | --- | --- |
| `-mode` | flag-style | Execution mode: `check` or `transpile` |
| `-in` | `check`, `transpile` | Input `.py` file or directory containing `.py` files |
| `-out` | `transpile` | Output file path (single file + single lang) or output directory |
| `-lang` | `transpile` | Output language: `go`, `ts`, `typescript`, `go,ts`, or `all` |
| `-package` | `transpile` | Go package name for Go output (optional; defaults to input filename) |
| `-version` | global | Print version and exit |

## Testing

```bash
go test -v ./...
go vet ./...
```
