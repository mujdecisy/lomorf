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

### 4. External Type Bindings (`# lomorf:bind`)

Bind a Python `class` to an already-existing Go struct (e.g., generated from Protobuf) and/or TypeScript type using `# lomorf:bind` comment directives. The Python file remains valid and runnable on its own.

```python
# lomorf:bind go="*github.com/org/repo/gen/assetpb:Asset" ts="./gen/asset_pb:Asset"
class Asset:
    id: str
    type_: str  # lomorf:bind go="Type" ts="type"
    # lomorf:bind ts="parentId"
    parent_id: str | None
```

- **Go spec (`go="[ * ][ import/path ][ :TypeName ]"`)**:
  - Prefix with `*` for pointer types (recommended for `protoc-gen-go` structs so both `Asset` and `Asset | None` map to `*assetpb.Asset` with direct `nil`/`==` comparisons and `&assetpb.Asset{}` instantiation).
  - Omit `:TypeName` to default to the PascalCase Python class name.
  - Use an empty import path with a colon for same-package types (e.g., `go=":Asset"` or `go="*:Asset"` — no `import` is emitted).
- **TypeScript spec (`ts="[ module/path ][ :TypeName ]"`)**:
  - Emits `import type { ... } from "module/path";` (grouped and alias-disambiguated automatically).
  - Omit `:TypeName` to default to the Python class name.
  - Use an empty module path with a colon for ambient/same-file types (e.g., `ts=":Asset"` — no `import type` is emitted).
  - Externally bound TypeScript types omit generated interfaces and namespace factory functions/exports (emitting only `import type` when referenced).
- **Partial bindings**: Specify only `go` or only `ts`; the omitted language generates the struct/interface normally.
- **Unbound classes**: Classes without `# lomorf:bind` continue to be generated as Go structs and TypeScript interfaces.
- **Field overrides**: Place `# lomorf:bind go="FieldName" ts="fieldName"` inline or on the line(s) above a field to override its emitted Go/TypeScript property name.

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
