# lomorf

Validate and transpile a folder of strictly-typed Python files (with optional same-folder sibling imports) into **one single Go file** and/or **one single TypeScript file**.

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

`lomorf` only accepts a **folder** as input (`-in <input-folder>`). All `.py` files in the folder are validated together and bundled into a single `.go` file and/or a single `.ts` file, each prefixed with a generated-by-lomorf do-not-edit header.

Both subcommand style (`lomorf check ...`, `lomorf transpile ...`) and flag style (`lomorf -mode check ...`, `lomorf -mode transpile ...`) are supported.

### 1. Check Mode (Syntax, Formatting & Mandatory Rules)

Validates indentation/syntax, ensures only sibling `.py` files in the same folder are imported (no external/stdlib/parent/subdirectory/wildcard/circular imports), verifies mandatory type annotations (classes, parameters, returns, globals, locals), checks for cross-file symbol collisions, and enforces all static transpilation rules without writing any files.

```bash
lomorf check -in tests/py/test1
lomorf -mode check -in tests/py/test1
```

### 2. Transpile Mode

Runs all mandatory checks and bundles the entire input folder into **one** Go file and/or **one** TypeScript file.

```bash
# Bundle a folder into ONE Go file with a custom package name
lomorf transpile -in tests/py/test2 -out ./out/assets.go -lang go -package assets
lomorf -mode transpile -in tests/py/test2 -out ./out/assets.go -lang go -package assets

# Bundle a folder into ONE TypeScript file
lomorf transpile -in tests/py/test2 -out ./out/assets.ts -lang ts

# Bundle a folder into ONE Go file and ONE TypeScript file
lomorf transpile -in tests/py/test1 -out tests/out/test1 -lang all -package test1
```

### 3. Subfolder Namespaces (Non-OOP Grouping)

Place `.py` files inside 1-level subfolders under your input folder (e.g., `billing/`, `inventory/`) to group structs, constants, and functions into namespaces without OOP classes:

- **Python**: `import billing` → `b: billing.Item = billing.Item()`, `billing.total_with_tax(b)`, `billing.TAX_RATE`
- **Go (single `.go` file)**: `var b pkg.BillingItem = pkg.Billing.Item()`, `pkg.Billing.TotalWithTax(b)`, `pkg.Billing.TAXRATE`
- **TypeScript (single `.ts` file)**: `const b: billing.Item = billing.Item()`, `billing.total_with_tax(b)`, `billing.TAX_RATE`

Different subfolder namespaces can safely declare structs, constants, and functions with the same short names (e.g., `billing.Item` and `inventory.Item`, `billing.validate()` and `inventory.validate()`). See `tests/py/test5/` for a working example.

### Flags

| Flag | Modes | Description |
| --- | --- | --- |
| `-mode` | flag-style | Execution mode: `check` or `transpile` |
| `-in` | `check`, `transpile` | Input folder containing `.py` files (individual files are rejected) |
| `-out` | `transpile` | Output file path (for `-lang go` or `-lang ts`) or output folder/base path (for `-lang all` / `go,ts`) |
| `-lang` | `transpile` | Output language: `go`, `ts`, `typescript`, `go,ts`, or `all` |
| `-package` | `transpile` | Go package name for generated Go output (optional; defaults to input folder name) |
| `-version` | global | Print version and exit |

## Testing

```bash
go test -v ./...
go vet ./...
```
