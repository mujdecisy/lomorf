package main_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mujdecisy/lomorf/internal/checker"
	"github.com/mujdecisy/lomorf/internal/transpiler"
)

func assertValidationCode(t *testing.T, name string, src string, wantCode checker.ErrorCode) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		_, err := transpiler.TranspileSource(name+".py", src, transpiler.DefaultOptions())
		if err == nil {
			t.Fatalf("expected validation error %s, but transpilation succeeded", wantCode)
		}
		var ve *checker.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *checker.ValidationError, got %T: %v", err, err)
		}
		for _, d := range ve.Diagnostics {
			if d.Code == wantCode {
				return
			}
		}
		t.Fatalf("expected error code %s, got diagnostics:\n%s", wantCode, ve.Error())
	})
}

func TestMandatoryTranspilationChecks(t *testing.T) {
	assertValidationCode(t, "reject_import", `
import os

def f() -> int:
    return 1
`, checker.ErrNoImports)

	assertValidationCode(t, "reject_from_import", `
from collections import deque

def f() -> int:
    return 1
`, checker.ErrNoImports)

	assertValidationCode(t, "reject_nested_import", `
def f() -> int:
    import json
    return 1
`, checker.ErrNoImports)

	assertValidationCode(t, "reject_dunder_import", `
def f() -> int:
    x = __import__("os")
    return 1
`, checker.ErrForbiddenBuiltin)

	assertValidationCode(t, "reject_eval", `
def f() -> int:
    eval("1 + 1")
    return 1
`, checker.ErrForbiddenBuiltin)

	assertValidationCode(t, "reject_untyped_field", `
class A:
    x = 1
`, checker.ErrMissingTypeAnnot)

	assertValidationCode(t, "reject_untyped_param", `
def f(x) -> int:
    return 1
`, checker.ErrMissingTypeAnnot)

	assertValidationCode(t, "reject_missing_return_type", `
def f(x: int):
    return x
`, checker.ErrMissingTypeAnnot)

	assertValidationCode(t, "reject_untyped_empty_list", `
def f() -> int:
    xs = []
    return len(xs)
`, checker.ErrMissingTypeAnnot)

	assertValidationCode(t, "reject_untyped_empty_dict", `
def f() -> int:
    d = {}
    return len(d)
`, checker.ErrMissingTypeAnnot)

	assertValidationCode(t, "reject_untyped_empty_set", `
def f() -> int:
    s = set()
    return len(s)
`, checker.ErrMissingTypeAnnot)

	assertValidationCode(t, "reject_unknown_type", `
def f(x: UnknownThing) -> int:
    return 1
`, checker.ErrUnknownType)

	assertValidationCode(t, "reject_invalid_type_args", `
def f(x: list[str, int]) -> int:
    return 1
`, checker.ErrInvalidTypeArgs)

	assertValidationCode(t, "reject_unhashable_dict_key", `
def f() -> int:
    d: dict[list[str], int] = {}
    return len(d)
`, checker.ErrUnhashableType)

	assertValidationCode(t, "reject_unhashable_set_elem", `
def f() -> int:
    s: set[list[str]] = set()
    return len(s)
`, checker.ErrUnhashableType)

	assertValidationCode(t, "reject_type_reassignment", `
def f() -> int:
    x: int = 1
    x = "hello"
    return 1
`, checker.ErrTypeReassignment)

	assertValidationCode(t, "reject_heterogeneous_list", `
def f() -> int:
    xs = [1, "two"]
    return len(xs)
`, checker.ErrTypeMismatch)

	assertValidationCode(t, "reject_return_type_mismatch", `
def f() -> str:
    return 42
`, checker.ErrTypeMismatch)

	assertValidationCode(t, "reject_missing_return", `
def f(x: int) -> int:
    if x > 0:
        return x
`, checker.ErrMissingReturn)

	assertValidationCode(t, "reject_break_outside_loop", `
def f() -> None:
    break
`, checker.ErrInvalidControlFlow)

	assertValidationCode(t, "reject_duplicate_class", `
class A:
    id: str

class A:
    id: str
`, checker.ErrDuplicateDecl)

	assertValidationCode(t, "reject_unknown_field", `
class A:
    id: str

def f(a: A) -> str:
    return a.missing
`, checker.ErrUnknownField)

	assertValidationCode(t, "reject_try_except", `
def f() -> int:
    try:
        return 1
    except Exception:
        return 0
`, checker.ErrUnsupportedConstruct)

	assertValidationCode(t, "reject_async_def", `
async def f() -> int:
    return 1
`, checker.ErrUnsupportedConstruct)

	assertValidationCode(t, "reject_inheritance", `
class Base:
    id: str

class Child(Base):
    name: str
`, checker.ErrUnsupportedConstruct)

	assertValidationCode(t, "reject_non_optional_union", `
def f(x: int | str) -> int:
    return 1
`, checker.ErrUnsupportedConstruct)

	assertValidationCode(t, "reject_is_none_on_non_optional", `
def f(x: str) -> bool:
    return x is None
`, checker.ErrTypeMismatch)

	assertValidationCode(t, "reject_ternary", `
def f(n: int) -> int:
    return 1 if n == 0 else n
`, checker.ErrUnsupportedConstruct)

	assertValidationCode(t, "reject_stepped_slice", `
def f(xs: list[int]) -> list[int]:
    return xs[0::2]
`, checker.ErrUnsupportedConstruct)

	assertValidationCode(t, "reject_untyped_top_level_var", `
x = 10
`, checker.ErrMissingTypeAnnot)

	assertValidationCode(t, "reject_untyped_local_var", `
def f() -> int:
    x = 10
    return x
`, checker.ErrMissingTypeAnnot)
}

func TestEndToEndParityTestPy(t *testing.T) {
	res, err := transpiler.TranspileFile(filepath.Join("tests", "py", "test.py"), "", transpiler.Options{
		GoPackage: "plantquery",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("failed to transpile tests/py/test.py: %v", err)
	}

	// Ensure no comments were emitted in transpiled Go or TS output
	if strings.Contains(res.GoCode, "//") {
		t.Errorf("generated Go code should not contain comments:\n%s", res.GoCode)
	}
	if strings.Contains(res.TSCode, "//") {
		t.Errorf("generated TS code should not contain comments:\n%s", res.TSCode)
	}

	tmpDir := t.TempDir()

	// 1. Run Python reference implementation
	pyRunner := `
import json, sys
sys.path.insert(0, "tests/py")
import test

def make(cls, **kw):
    o = cls()
    for k, v in kw.items():
        setattr(o, k, v)
    return o

plants = [
    make(test.PlantItem, id="p0", parent_id=""),
    make(test.PlantItem, id="p1", parent_id="p0"),
    make(test.PlantItem, id="p2", parent_id="p1"),
    make(test.PlantItem, id="p3", parent_id="p2"),
    make(test.PlantItem, id="p_sib", parent_id="p0"),
    make(test.PlantItem, id="p_c1", parent_id="p2"),
    make(test.PlantItem, id="p_c2", parent_id="p_c1"),
    make(test.PlantItem, id="p_c1", parent_id="p_c2"),
]
assets = [
    make(test.Asset, id="a0", parent_id=""),
    make(test.Asset, id="a1", parent_id="a0"),
    make(test.Asset, id="a2", parent_id="a1"),
    make(test.Asset, id="a3", parent_id="a2"),
    make(test.Asset, id="a_c1", parent_id="a2"),
    make(test.Asset, id="a_c2", parent_id="a_c1"),
    make(test.Asset, id="a_c1", parent_id="a_c2"),
    make(test.Asset, id="a_other", parent_id=""),
]
tasks = [make(test.Task, id=tid) for tid in [
    "t_p0", "t_p1", "t_p3", "t_psib", "t_pc2",
    "t_a0", "t_a1", "t_a3", "t_ac2", "t_aother", "t_dup",
]]
bindings = [
    make(test.Binding, asset_id="", plant_item_id="p0", task_id="t_p0", binding_type=test.binding_type_task_to_plant),
    make(test.Binding, asset_id="", plant_item_id="p1", task_id="t_p1", binding_type=test.binding_type_task_to_plant),
    make(test.Binding, asset_id="", plant_item_id="p3", task_id="t_p3", binding_type=test.binding_type_task_to_plant),
    make(test.Binding, asset_id="", plant_item_id="p_sib", task_id="t_psib", binding_type=test.binding_type_task_to_plant),
    make(test.Binding, asset_id="", plant_item_id="p_c2", task_id="t_pc2", binding_type=test.binding_type_task_to_plant),
    make(test.Binding, asset_id="a1", plant_item_id="p2", task_id="", binding_type=test.binding_type_asset_to_plant),
    make(test.Binding, asset_id="a_other", plant_item_id="p_sib", task_id="", binding_type=test.binding_type_asset_to_plant),
    make(test.Binding, asset_id="a0", plant_item_id="", task_id="t_a0", binding_type=test.binding_type_task_to_asset),
    make(test.Binding, asset_id="a1", plant_item_id="", task_id="t_a1", binding_type=test.binding_type_task_to_asset),
    make(test.Binding, asset_id="a3", plant_item_id="", task_id="t_a3", binding_type=test.binding_type_task_to_asset),
    make(test.Binding, asset_id="a_c2", plant_item_id="", task_id="t_ac2", binding_type=test.binding_type_task_to_asset),
    make(test.Binding, asset_id="a_other", plant_item_id="", task_id="t_aother", binding_type=test.binding_type_task_to_asset),
    make(test.Binding, asset_id="", plant_item_id="p1", task_id="t_dup", binding_type=test.binding_type_task_to_plant),
    make(test.Binding, asset_id="a3", plant_item_id="", task_id="t_dup", binding_type=test.binding_type_task_to_asset),
]
out = {
    "p1": [x.id for x in test.queryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "p1")],
    "empty": [x.id for x in test.queryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "")],
    "missing": [x.id for x in test.queryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "nonexistent")],
}
print(json.dumps(out))
`
	pyCmd := exec.Command("python3", "-B", "-c", pyRunner)
	pyOutBytes, err := pyCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python3 run failed: %v\n%s", err, string(pyOutBytes))
	}
	pyOut := strings.TrimSpace(string(pyOutBytes))

	// 2. Compile and run generated Go code
	goDir := filepath.Join(tmpDir, "go_e2e")
	if err := os.MkdirAll(goDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module e2e\n\ngo 1.25.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(goDir, "plantquery"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "plantquery", "query.go"), []byte(res.GoCode), 0o644); err != nil {
		t.Fatal(err)
	}
	goMain := `package main

import (
	"encoding/json"
	"fmt"

	pq "e2e/plantquery"
)

func ids(tasks []pq.Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.Id
	}
	return out
}

func main() {
	plants := []pq.PlantItem{
		{Id: "p0", ParentId: ""},
		{Id: "p1", ParentId: "p0"},
		{Id: "p2", ParentId: "p1"},
		{Id: "p3", ParentId: "p2"},
		{Id: "p_sib", ParentId: "p0"},
		{Id: "p_c1", ParentId: "p2"},
		{Id: "p_c2", ParentId: "p_c1"},
		{Id: "p_c1", ParentId: "p_c2"},
	}
	assets := []pq.Asset{
		{Id: "a0", ParentId: ""},
		{Id: "a1", ParentId: "a0"},
		{Id: "a2", ParentId: "a1"},
		{Id: "a3", ParentId: "a2"},
		{Id: "a_c1", ParentId: "a2"},
		{Id: "a_c2", ParentId: "a_c1"},
		{Id: "a_c1", ParentId: "a_c2"},
		{Id: "a_other", ParentId: ""},
	}
	taskNames := []string{"t_p0", "t_p1", "t_p3", "t_psib", "t_pc2", "t_a0", "t_a1", "t_a3", "t_ac2", "t_aother", "t_dup"}
	tasks := make([]pq.Task, len(taskNames))
	for i, n := range taskNames {
		tasks[i] = pq.Task{Id: n}
	}
	bindings := []pq.Binding{
		{PlantItemId: "p0", TaskId: "t_p0", BindingType: pq.BindingTypeTaskToPlant},
		{PlantItemId: "p1", TaskId: "t_p1", BindingType: pq.BindingTypeTaskToPlant},
		{PlantItemId: "p3", TaskId: "t_p3", BindingType: pq.BindingTypeTaskToPlant},
		{PlantItemId: "p_sib", TaskId: "t_psib", BindingType: pq.BindingTypeTaskToPlant},
		{PlantItemId: "p_c2", TaskId: "t_pc2", BindingType: pq.BindingTypeTaskToPlant},
		{AssetId: "a1", PlantItemId: "p2", BindingType: pq.BindingTypeAssetToPlant},
		{AssetId: "a_other", PlantItemId: "p_sib", BindingType: pq.BindingTypeAssetToPlant},
		{AssetId: "a0", TaskId: "t_a0", BindingType: pq.BindingTypeTaskToAsset},
		{AssetId: "a1", TaskId: "t_a1", BindingType: pq.BindingTypeTaskToAsset},
		{AssetId: "a3", TaskId: "t_a3", BindingType: pq.BindingTypeTaskToAsset},
		{AssetId: "a_c2", TaskId: "t_ac2", BindingType: pq.BindingTypeTaskToAsset},
		{AssetId: "a_other", TaskId: "t_aother", BindingType: pq.BindingTypeTaskToAsset},
		{PlantItemId: "p1", TaskId: "t_dup", BindingType: pq.BindingTypeTaskToPlant},
		{AssetId: "a3", TaskId: "t_dup", BindingType: pq.BindingTypeTaskToAsset},
	}
	out := map[string][]string{
		"p1":      ids(pq.QueryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "p1")),
		"empty":   ids(pq.QueryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "")),
		"missing": ids(pq.QueryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "nonexistent")),
	}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
}
`
	if err := os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644); err != nil {
		t.Fatal(err)
	}
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOutBytes, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("generated Go code failed to compile/run: %v\n%s\nCode:\n%s", err, string(goOutBytes), res.GoCode)
	}
	goOut := strings.TrimSpace(string(goOutBytes))

	// 3. Execute generated TypeScript code with Node 24 native TypeScript support
	tsDir := filepath.Join(tmpDir, "ts_e2e")
	if err := os.MkdirAll(tsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tsDir, "query.ts"), []byte(res.TSCode), 0o644); err != nil {
		t.Fatal(err)
	}
	tsMain := `import {
  queryGetAllTasksUnderPlantItem,
  binding_type_task_to_plant,
  binding_type_asset_to_plant,
  binding_type_task_to_asset,
} from "./query.ts";

const plants = [
  { id: "p0", parent_id: "" },
  { id: "p1", parent_id: "p0" },
  { id: "p2", parent_id: "p1" },
  { id: "p3", parent_id: "p2" },
  { id: "p_sib", parent_id: "p0" },
  { id: "p_c1", parent_id: "p2" },
  { id: "p_c2", parent_id: "p_c1" },
  { id: "p_c1", parent_id: "p_c2" },
];
const assets = [
  { id: "a0", parent_id: "" },
  { id: "a1", parent_id: "a0" },
  { id: "a2", parent_id: "a1" },
  { id: "a3", parent_id: "a2" },
  { id: "a_c1", parent_id: "a2" },
  { id: "a_c2", parent_id: "a_c1" },
  { id: "a_c1", parent_id: "a_c2" },
  { id: "a_other", parent_id: "" },
];
const tasks = ["t_p0", "t_p1", "t_p3", "t_psib", "t_pc2", "t_a0", "t_a1", "t_a3", "t_ac2", "t_aother", "t_dup"].map((id) => ({ id }));
const bindings = [
  { asset_id: "", plant_item_id: "p0", task_id: "t_p0", binding_type: binding_type_task_to_plant },
  { asset_id: "", plant_item_id: "p1", task_id: "t_p1", binding_type: binding_type_task_to_plant },
  { asset_id: "", plant_item_id: "p3", task_id: "t_p3", binding_type: binding_type_task_to_plant },
  { asset_id: "", plant_item_id: "p_sib", task_id: "t_psib", binding_type: binding_type_task_to_plant },
  { asset_id: "", plant_item_id: "p_c2", task_id: "t_pc2", binding_type: binding_type_task_to_plant },
  { asset_id: "a1", plant_item_id: "p2", task_id: "", binding_type: binding_type_asset_to_plant },
  { asset_id: "a_other", plant_item_id: "p_sib", task_id: "", binding_type: binding_type_asset_to_plant },
  { asset_id: "a0", plant_item_id: "", task_id: "t_a0", binding_type: binding_type_task_to_asset },
  { asset_id: "a1", plant_item_id: "", task_id: "t_a1", binding_type: binding_type_task_to_asset },
  { asset_id: "a3", plant_item_id: "", task_id: "t_a3", binding_type: binding_type_task_to_asset },
  { asset_id: "a_c2", plant_item_id: "", task_id: "t_ac2", binding_type: binding_type_task_to_asset },
  { asset_id: "a_other", plant_item_id: "", task_id: "t_aother", binding_type: binding_type_task_to_asset },
  { asset_id: "", plant_item_id: "p1", task_id: "t_dup", binding_type: binding_type_task_to_plant },
  { asset_id: "a3", plant_item_id: "", task_id: "t_dup", binding_type: binding_type_task_to_asset },
];
const out = {
  empty: queryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "").map((t) => t.id),
  missing: queryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "nonexistent").map((t) => t.id),
  p1: queryGetAllTasksUnderPlantItem(assets, plants, tasks, bindings, "p1").map((t) => t.id),
};
console.log(JSON.stringify(out));
`
	if err := os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644); err != nil {
		t.Fatal(err)
	}
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("generated TS code failed to run in Node: %v\n%s\nCode:\n%s", err, string(tsOutBytes), res.TSCode)
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	// Normalize JSON spacing (Python json.dumps adds spaces, Go/JS do not)
	normPy := strings.ReplaceAll(pyOut, ": ", ":")
	normPy = strings.ReplaceAll(normPy, ", ", ",")
	expected := `{"empty":[],"missing":[],"p1":["t_p1","t_p3","t_pc2","t_a1","t_a3","t_ac2","t_dup"]}`

	if goOut != expected {
		t.Errorf("Go output mismatch:\n  got:  %s\n  want: %s", goOut, expected)
	}
	if tsOut != expected {
		t.Errorf("TS output mismatch:\n  got:  %s\n  want: %s", tsOut, expected)
	}
	if !strings.Contains(normPy, `"p1":["t_p1","t_p3","t_pc2","t_a1","t_a3","t_ac2","t_dup"]`) {
		t.Errorf("Python reference output unexpected: %s", pyOut)
	}
}

func TestAdditionalLanguageConstructsParity(t *testing.T) {
	src := `
class Item:
    name: str
    score: int

def summarize(items: list[Item], min_score: int) -> int:
    total: int = 0
    for i in range(len(items)):
        item: Item = items[i]
        if item.score >= min_score:
            label: str = "high"
        else:
            label = "low"
        if label == "high" and item.name.startswith("ok_"):
            total += item.score
    return total
`
	res, err := transpiler.TranspileSource("extra.py", src, transpiler.Options{
		GoPackage: "extra",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("transpile failed: %v", err)
	}

	tmpDir := t.TempDir()

	// Compile and run Go
	goDir := filepath.Join(tmpDir, "go_extra")
	_ = os.MkdirAll(filepath.Join(goDir, "extra"), 0o755)
	_ = os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module extra_e2e\n\ngo 1.25.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goDir, "extra", "extra.go"), []byte(res.GoCode), 0o644)
	goMain := `package main
import (
	"fmt"
	"extra_e2e/extra"
)
func main() {
	items := []extra.Item{
		{Name: "ok_a", Score: 10},
		{Name: "no_b", Score: 20},
		{Name: "ok_c", Score: 3},
		{Name: "ok_d", Score: 7},
	}
	fmt.Println(extra.Summarize(items, 5))
}
`
	_ = os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644)
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOut, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go extra failed: %v\n%s\n%s", err, string(goOut), res.GoCode)
	}
	if strings.TrimSpace(string(goOut)) != "17" {
		t.Fatalf("expected Go result 17, got %q", string(goOut))
	}

	// Run TS
	tsDir := filepath.Join(tmpDir, "ts_extra")
	_ = os.MkdirAll(tsDir, 0o755)
	_ = os.WriteFile(filepath.Join(tsDir, "extra.ts"), []byte(res.TSCode), 0o644)
	tsMain := `import { summarize } from "./extra.ts";
const items = [
  { name: "ok_a", score: 10 },
  { name: "no_b", score: 20 },
  { name: "ok_c", score: 3 },
  { name: "ok_d", score: 7 },
];
console.log(summarize(items, 5));
`
	_ = os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644)
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOut, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("TS extra failed: %v\n%s\n%s", err, string(tsOut), res.TSCode)
	}
	if strings.TrimSpace(string(tsOut)) != "17" {
		t.Fatalf("expected TS result 17, got %q", string(tsOut))
	}
}

func TestOptionalAndRecursionParity(t *testing.T) {
	src := `
class Asset:
    id: str
    type_: str
    parent_id: str | None

asset_type_a: str = "a"
asset_type_b: str = "b"
asset_type_c: str = "c"

def isAssetBindable(asset: Asset) -> bool:
    if asset.type_ == asset_type_a or asset.type_ == asset_type_c:
        return True
    return False

def findBindableAncestor(asset: Asset, all_assets: dict[str, Asset]) -> Asset | None:
    if asset.parent_id is None:
        return None
    parent: Asset = all_assets[asset.parent_id]
    if isAssetBindable(parent):
        return parent
    return findBindableAncestor(parent, all_assets)
`
	res, err := transpiler.TranspileSource("opt.py", src, transpiler.Options{
		GoPackage: "opt",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("transpile optional failed: %v", err)
	}

	tmpDir := t.TempDir()

	// Compile & run Go
	goDir := filepath.Join(tmpDir, "go_opt")
	_ = os.MkdirAll(filepath.Join(goDir, "opt"), 0o755)
	_ = os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module opt_e2e\n\ngo 1.25.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goDir, "opt", "opt.go"), []byte(res.GoCode), 0o644)
	goMain := `package main
import (
	"fmt"
	"opt_e2e/opt"
)
func strPtr(s string) *string { return &s }
func main() {
	root := opt.Asset{Id: "a1", Type: opt.AssetTypeA, ParentId: nil}
	mid := opt.Asset{Id: "a2", Type: opt.AssetTypeB, ParentId: strPtr("a1")}
	leaf := opt.Asset{Id: "a3", Type: opt.AssetTypeB, ParentId: strPtr("a2")}
	m := map[string]opt.Asset{"a1": root, "a2": mid, "a3": leaf}
	got := opt.FindBindableAncestor(leaf, m)
	none := opt.FindBindableAncestor(root, m)
	fmt.Printf("%s,%v\n", got.Id, none == nil)
}
`
	_ = os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644)
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOut, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go optional run failed: %v\n%s\n%s", err, string(goOut), res.GoCode)
	}
	if strings.TrimSpace(string(goOut)) != "a1,true" {
		t.Fatalf("expected Go output a1,true, got %q", string(goOut))
	}

	// Run TS
	tsDir := filepath.Join(tmpDir, "ts_opt")
	_ = os.MkdirAll(tsDir, 0o755)
	_ = os.WriteFile(filepath.Join(tsDir, "opt.ts"), []byte(res.TSCode), 0o644)
	tsMain := `import { findBindableAncestor, asset_type_a, asset_type_b } from "./opt.ts";
const root = { id: "a1", type_: asset_type_a, parent_id: null };
const mid = { id: "a2", type_: asset_type_b, parent_id: "a1" };
const leaf = { id: "a3", type_: asset_type_b, parent_id: "a2" };
const m = new Map([["a1", root], ["a2", mid], ["a3", leaf]]);
const got = findBindableAncestor(leaf, m);
const none = findBindableAncestor(root, m);
console.log(got!.id + "," + (none === null));
`
	_ = os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644)
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOut, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("TS optional run failed: %v\n%s\n%s", err, string(tsOut), res.TSCode)
	}
	if strings.TrimSpace(string(tsOut)) != "a1,true" {
		t.Fatalf("expected TS output a1,true, got %q", string(tsOut))
	}
}

func TestComplexAndFFTParity(t *testing.T) {
	src := `
PI: float = 3.141592653589793
TWO_PI: float = 6.283185307179586

def _cos(x: float) -> float:
    x = x % TWO_PI
    if x > PI:
        x -= TWO_PI
    term: float = 1.0
    total: float = 1.0
    x2: float = x * x
    for i in range(1, 10):
        term *= -x2 / ((2 * i - 1) * (2 * i))
        total += term
    return total

def _sin(x: float) -> float:
    return _cos(x - (PI / 2.0))

def _sqrt(x: float) -> float:
    if x <= 0.0:
        return 0.0
    guess: float = x
    for _ in range(25):
        guess = 0.5 * (guess + x / guess)
    return guess

def _next_power_of_2(n: int) -> int:
    if n == 0:
        return 1
    return 2 ** (n - 1).bit_length()

def _take_strided(x: list[complex], start: int, step: int) -> list[complex]:
    out: list[complex] = []
    i: int = start
    while i < len(x):
        out.append(x[i])
        i += step
    return out

def _fft_recursive(x: list[complex]) -> list[complex]:
    n: int = len(x)
    if n <= 1:
        return x
    even: list[complex] = _fft_recursive(_take_strided(x, 0, 2))
    odd: list[complex] = _fft_recursive(_take_strided(x, 1, 2))
    combined: list[complex] = [0j] * n
    half_n: int = n // 2
    for k in range(half_n):
        angle: float = -TWO_PI * k / n
        twiddle: complex = complex(_cos(angle), _sin(angle)) * odd[k]
        combined[k] = even[k] + twiddle
        combined[k + half_n] = even[k] - twiddle
    return combined

def compute_fft_zero_import(signal: list[float], duration_sec: float) -> tuple[list[float], list[float]]:
    orig_n: int = len(signal)
    if orig_n == 0 or duration_sec <= 0:
        return [], []
    fs: float = orig_n / duration_sec
    mean_val: float = sum(signal) / orig_n
    signal_ac: list[float] = [val - mean_val for val in signal]
    windowed: list[float]
    if orig_n > 1:
        windowed = [signal_ac[i] * (0.5 * (1.0 - _cos(TWO_PI * i / (orig_n - 1)))) for i in range(orig_n)]
    else:
        windowed = signal_ac
    acf: float = 2.0
    padded_n: int = _next_power_of_2(orig_n)
    padded_signal: list[float] = windowed + [0.0] * (padded_n - orig_n)
    padded_complex: list[complex] = [complex(v, 0.0) for v in padded_signal]
    fft_complex: list[complex] = _fft_recursive(padded_complex)
    half_n: int = padded_n // 2
    freqs: list[float] = []
    amplitudes: list[float] = []
    for k in range(half_n + 1):
        freq: float = (k * fs) / padded_n
        c: complex = fft_complex[k]
        mag: float = _sqrt(c.real * c.real + c.imag * c.imag)
        amp: float = (2.0 * acf / orig_n) * mag
        if k == 0 or k == half_n:
            amp /= 2.0
        freqs.append(freq)
        amplitudes.append(amp)
    return freqs, amplitudes
`
	res, err := transpiler.TranspileSource("fft.py", src, transpiler.Options{
		GoPackage: "fft",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("transpile fft failed: %v", err)
	}

	tmpDir := t.TempDir()

	// Compile & run Go
	goDir := filepath.Join(tmpDir, "go_fft")
	_ = os.MkdirAll(filepath.Join(goDir, "fft"), 0o755)
	_ = os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module fft_e2e\n\ngo 1.25.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goDir, "fft", "fft.go"), []byte(res.GoCode), 0o644)
	goMain := `package main
import (
	"fmt"
	"fft_e2e/fft"
)
func main() {
	freqs, amps := fft.ComputeFftZeroImport([]float64{0, 1, 0, -1, 0, 1, 0, -1}, 1.0)
	for i := range freqs {
		fmt.Printf("%.3f:%.3f;", freqs[i], amps[i])
	}
	fmt.Println()
}
`
	_ = os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644)
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOutBytes, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go fft run failed: %v\n%s\n%s", err, string(goOutBytes), res.GoCode)
	}
	goOut := strings.TrimSpace(string(goOutBytes))

	// Run TS
	tsDir := filepath.Join(tmpDir, "ts_fft")
	_ = os.MkdirAll(tsDir, 0o755)
	_ = os.WriteFile(filepath.Join(tsDir, "fft.ts"), []byte(res.TSCode), 0o644)
	tsMain := `import { compute_fft_zero_import } from "./fft.ts";
const [freqs, amps] = compute_fft_zero_import([0, 1, 0, -1, 0, 1, 0, -1], 1.0);
let out = "";
for (let i = 0; i < freqs.length; i++) {
  out += freqs[i].toFixed(3) + ":" + amps[i].toFixed(3) + ";";
}
console.log(out);
`
	_ = os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644)
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("TS fft run failed: %v\n%s\n%s", err, string(tsOutBytes), res.TSCode)
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	if goOut != tsOut || goOut == "" {
		t.Fatalf("Go and TS FFT outputs differ:\n  Go: %s\n  TS: %s", goOut, tsOut)
	}
}
