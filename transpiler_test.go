package main_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mujdecisy/lomorf/internal/checker"
	"github.com/mujdecisy/lomorf/internal/codegen/gogen"
	"github.com/mujdecisy/lomorf/internal/codegen/tsgen"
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

	assertValidationCode(t, "reject_class_init_with_kwargs", `
class Item:
    id: str

def f() -> Item:
    return Item(id="x")
`, checker.ErrInvalidCall)

	assertValidationCode(t, "reject_class_init_with_positional_args", `
class Item:
    id: str

def f() -> Item:
    return Item("x")
`, checker.ErrInvalidCall)
}

func TestEndToEndParityTestPy(t *testing.T) {
	res, err := transpiler.TranspileDir(filepath.Join("tests", "py", "test1"), "", "", transpiler.Options{
		GoPackage: "plantquery",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("failed to transpile tests/py/test1: %v", err)
	}

	// Ensure generated disclaimer header is present and no Python source comments leaked
	if !strings.HasPrefix(res.GoCode, gogen.GeneratedHeader) {
		t.Errorf("generated Go code missing lomorf disclaimer header:\n%s", res.GoCode)
	}
	if !strings.HasPrefix(res.TSCode, tsgen.GeneratedHeader) {
		t.Errorf("generated TS code missing lomorf disclaimer header:\n%s", res.TSCode)
	}
	if strings.Contains(strings.TrimPrefix(res.GoCode, gogen.GeneratedHeader), "//") {
		t.Errorf("generated Go body should not contain source comments:\n%s", res.GoCode)
	}
	if strings.Contains(strings.TrimPrefix(res.TSCode, tsgen.GeneratedHeader), "//") {
		t.Errorf("generated TS body should not contain source comments:\n%s", res.TSCode)
	}

	tmpDir := t.TempDir()

	// 1. Run Python reference implementation
	pyRunner := `
import json, sys
sys.path.insert(0, "tests/py/test1")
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

func TestSameFolderImportsParityAndChecks(t *testing.T) {
	// 1. End-to-end parity with transitive sibling imports: service.py -> helpers.py -> models.py
	srcDir := t.TempDir()

	modelsPy := `
class Node:
    id: str
    parent_id: str | None

ROOT_TAG: str = "root"
`
	helpersPy := `
from models import Node, ROOT_TAG

def is_root(node: Node) -> bool:
    return node.parent_id is None

def make_child(id: str, parent: Node) -> Node:
    pid: str | None = parent.id
    child: Node = Node()
    child.id = id
    child.parent_id = pid
    return child

def root_label() -> str:
    return ROOT_TAG
`
	servicePy := `
from models import Node as TreeNode
import helpers
from .helpers import make_child

def collect_ids(root: TreeNode, child_id: str) -> list[str]:
    child: TreeNode = make_child(child_id, root)
    seen: set[str] = {root.id}
    out: list[str] = [helpers.root_label(), root.id]
    if helpers.is_root(root) and child.id not in seen:
        seen.add(child.id)
        out.append(child.id)
    if child.parent_id is not None:
        out.append(child.parent_id)
    return out
`
	if err := os.WriteFile(filepath.Join(srcDir, "models.py"), []byte(modelsPy), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "helpers.py"), []byte(helpersPy), 0o644); err != nil {
		t.Fatal(err)
	}
	servicePath := filepath.Join(srcDir, "service.py")
	if err := os.WriteFile(servicePath, []byte(servicePy), 0o644); err != nil {
		t.Fatal(err)
	}

	// Passing an individual file to CheckDir must be rejected
	if _, err := transpiler.CheckDir(servicePath); err == nil {
		t.Fatalf("expected CheckDir to reject individual file path")
	}

	// CheckDir on the folder must pass and return all 3 modules in topological order
	mods, err := transpiler.CheckDir(srcDir)
	if err != nil {
		t.Fatalf("CheckDir failed on valid same-folder imports: %v", err)
	}
	if len(mods) != 3 {
		t.Fatalf("expected 3 modules, got %d", len(mods))
	}

	// Transpile entire folder into ONE Go file and ONE TS file
	outBase := t.TempDir()
	goPkgDir := filepath.Join(outBase, "go_e2e", "svc")
	goBundleFile := filepath.Join(goPkgDir, "bundle.go")
	tsOutDir := filepath.Join(outBase, "ts_e2e")
	tsBundleFile := filepath.Join(tsOutDir, "bundle.ts")

	res, err := transpiler.TranspileDir(srcDir, goBundleFile, tsBundleFile, transpiler.Options{
		GoPackage: "svc",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("TranspileDir failed: %v", err)
	}
	if !strings.HasPrefix(res.GoCode, gogen.GeneratedHeader) || !strings.HasPrefix(res.TSCode, tsgen.GeneratedHeader) {
		t.Fatalf("expected generated disclaimer header in both Go and TS bundles")
	}

	// Verify ONLY ONE output file was created per language
	goEntries, _ := os.ReadDir(goPkgDir)
	if len(goEntries) != 1 || goEntries[0].Name() != "bundle.go" {
		t.Fatalf("expected exactly 1 Go output file, got %d", len(goEntries))
	}
	tsEntries, _ := os.ReadDir(tsOutDir)
	if len(tsEntries) != 1 || tsEntries[0].Name() != "bundle.ts" {
		t.Fatalf("expected exactly 1 TS output file, got %d", len(tsEntries))
	}

	if err := os.WriteFile(filepath.Join(outBase, "go_e2e", "go.mod"), []byte("module svc_e2e\n\ngo 1.25.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	goMain := `package main
import (
	"fmt"
	"strings"
	"svc_e2e/svc"
)
func main() {
	root := svc.Node{Id: "n1", ParentId: nil}
	res := svc.CollectIds(root, "n2")
	fmt.Println(strings.Join(res, ","))
}
`
	if err := os.WriteFile(filepath.Join(outBase, "go_e2e", "main.go"), []byte(goMain), 0o644); err != nil {
		t.Fatal(err)
	}
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = filepath.Join(outBase, "go_e2e")
	goOutBytes, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("compiled Go bundle failed: %v\n%s\n%s", err, string(goOutBytes), res.GoCode)
	}
	goOut := strings.TrimSpace(string(goOutBytes))

	tsMain := `import { collect_ids } from "./bundle.ts";
const root = { id: "n1", parent_id: null };
console.log(collect_ids(root, "n2").join(","));
`
	if err := os.WriteFile(filepath.Join(tsOutDir, "main.ts"), []byte(tsMain), 0o644); err != nil {
		t.Fatal(err)
	}
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsOutDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Node TS bundle run failed: %v\n%s\n%s", err, string(tsOutBytes), res.TSCode)
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	expected := "root,n1,n2,n1"
	if goOut != expected {
		t.Errorf("Go output mismatch: got %q, want %q", goOut, expected)
	}
	if tsOut != expected {
		t.Errorf("TS output mismatch: got %q, want %q", tsOut, expected)
	}

	// 2. Negative tests for forbidden import patterns & cross-file collisions
	assertDirCheckCode := func(name string, files map[string]string, checkSubdir string, wantCode checker.ErrorCode) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			for rel, content := range files {
				p := filepath.Join(d, rel)
				_ = os.MkdirAll(filepath.Dir(p), 0o755)
				if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			targetDir := d
			if checkSubdir != "" {
				targetDir = filepath.Join(d, checkSubdir)
			}
			_, err := transpiler.CheckDir(targetDir)
			if err == nil {
				t.Fatalf("expected error %s, got nil", wantCode)
			}
			var ve *checker.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("expected ValidationError, got %T: %v", err, err)
			}
			for _, diag := range ve.Diagnostics {
				if diag.Code == wantCode {
					return
				}
			}
			t.Fatalf("expected code %s, got:\n%s", wantCode, ve.Error())
		})
	}

	assertDirCheckCode("reject_parent_dir_import", map[string]string{
		"models.py":     "X: int = 1\n",
		"sub/client.py": "from ...models import X\ndef f() -> int:\n    return X\n",
	}, "", checker.ErrNoImports)

	assertDirCheckCode("reject_escape_root_from_root", map[string]string{
		"client.py": "from ..outside import X\ndef f() -> int:\n    return X\n",
	}, "", checker.ErrNoImports)

	assertDirCheckCode("reject_deep_nested_subfolder", map[string]string{
		"sub/deep/models.py": "X: int = 1\n",
		"client.py":          "def f() -> int:\n    return 1\n",
	}, "", checker.ErrUnsupportedConstruct)

	assertDirCheckCode("reject_missing_sibling", map[string]string{
		"client.py": "from nonexistent import X\ndef f() -> int:\n    return 1\n",
	}, "", checker.ErrNoImports)

	assertDirCheckCode("reject_missing_symbol_in_sibling", map[string]string{
		"models.py": "X: int = 1\n",
		"client.py": "from models import Y\ndef f() -> int:\n    return 1\n",
	}, "", checker.ErrUndefinedSymbol)

	assertDirCheckCode("reject_wildcard_import", map[string]string{
		"models.py": "X: int = 1\n",
		"client.py": "from models import *\ndef f() -> int:\n    return 1\n",
	}, "", checker.ErrUnsupportedConstruct)

	assertDirCheckCode("reject_circular_import", map[string]string{
		"a.py": "from b import fb\ndef fa() -> int:\n    return fb()\n",
		"b.py": "from a import fa\ndef fb() -> int:\n    return fa()\n",
	}, "", checker.ErrCircularImport)

	assertDirCheckCode("reject_sibling_symbol_collision", map[string]string{
		"models.py": "def helper() -> int:\n    return 1\n",
		"client.py": "import models\ndef helper() -> int:\n    return models.helper()\n",
	}, "", checker.ErrDuplicateDecl)

	assertDirCheckCode("reject_unrelated_files_symbol_collision_in_same_folder", map[string]string{
		"a.py": "class Thing:\n    id: str\n",
		"b.py": "class Thing:\n    name: str\n",
	}, "", checker.ErrDuplicateDecl)
}

func TestEndToEndParityTest4MultiFileFolder(t *testing.T) {
	test4Dir := filepath.Join("tests", "py", "test4")
	res, err := transpiler.TranspileDir(test4Dir, "", "", transpiler.Options{
		GoPackage: "test4",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("failed to transpile tests/py/test4: %v", err)
	}
	if len(res.Modules) != 4 {
		t.Fatalf("expected 4 bundled modules in test4, got %d", len(res.Modules))
	}

	tmpDir := t.TempDir()

	// 1. Go execution
	goDir := filepath.Join(tmpDir, "go_t4")
	_ = os.MkdirAll(filepath.Join(goDir, "test4"), 0o755)
	_ = os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module t4_e2e\n\ngo 1.25.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goDir, "test4", "test4.go"), []byte(res.GoCode), 0o644)
	goMain := `package main
import (
	"encoding/json"
	"fmt"
	"t4_e2e/test4"
)
func sp(s string) *string { return &s }
type outItem struct {
	OrderId     string ` + "`json:\"order_id\"`" + `
	EquipmentId string ` + "`json:\"equipment_id\"`" + `
	Score       int    ` + "`json:\"score\"`" + `
	Escalated   bool   ` + "`json:\"escalated\"`" + `
}
func main() {
	equipment := []test4.Equipment{
		{Id: "eq_root", ZoneId: "z1", ParentId: nil, Criticality: 4},
		{Id: "eq_pump", ZoneId: "z1", ParentId: sp("eq_root"), Criticality: 8},
		{Id: "eq_motor", ZoneId: "z1", ParentId: sp("eq_pump"), Criticality: 10},
		{Id: "eq_other", ZoneId: "z2", ParentId: nil, Criticality: 10},
	}
	orders := []test4.WorkOrder{
		{Id: "wo1", EquipmentId: "eq_root", Severity: 3, Status: test4.STATUSOPEN},
		{Id: "wo2", EquipmentId: "eq_pump", Severity: 4, Status: test4.STATUSOPEN},
		{Id: "wo3", EquipmentId: "eq_motor", Severity: 5, Status: test4.STATUSOPEN},
		{Id: "wo4", EquipmentId: "eq_motor", Severity: 9, Status: test4.STATUSDONE},
		{Id: "wo5", EquipmentId: "eq_other", Severity: 9, Status: test4.STATUSOPEN},
	}
	planned := test4.PlanZoneWorkOrders("eq_root", equipment, orders)
	out := make([]outItem, len(planned))
	for i, p := range planned {
		out[i] = outItem{OrderId: p.OrderId, EquipmentId: p.EquipmentId, Score: p.Score, Escalated: p.Escalated}
	}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
}
`
	_ = os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644)
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOutBytes, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go test4 run failed: %v\n%s", err, string(goOutBytes))
	}
	goOut := strings.TrimSpace(string(goOutBytes))

	// 2. TypeScript execution
	tsDir := filepath.Join(tmpDir, "ts_t4")
	_ = os.MkdirAll(tsDir, 0o755)
	_ = os.WriteFile(filepath.Join(tsDir, "test4.ts"), []byte(res.TSCode), 0o644)
	tsMain := `import { plan_zone_work_orders, STATUS_OPEN, STATUS_DONE } from "./test4.ts";
const equipment = [
  { id: "eq_root", zone_id: "z1", parent_id: null, criticality: 4 },
  { id: "eq_pump", zone_id: "z1", parent_id: "eq_root", criticality: 8 },
  { id: "eq_motor", zone_id: "z1", parent_id: "eq_pump", criticality: 10 },
  { id: "eq_other", zone_id: "z2", parent_id: null, criticality: 10 },
];
const orders = [
  { id: "wo1", equipment_id: "eq_root", severity: 3, status: STATUS_OPEN },
  { id: "wo2", equipment_id: "eq_pump", severity: 4, status: STATUS_OPEN },
  { id: "wo3", equipment_id: "eq_motor", severity: 5, status: STATUS_OPEN },
  { id: "wo4", equipment_id: "eq_motor", severity: 9, status: STATUS_DONE },
  { id: "wo5", equipment_id: "eq_other", severity: 9, status: STATUS_OPEN },
];
console.log(JSON.stringify(plan_zone_work_orders("eq_root", equipment, orders)));
`
	_ = os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644)
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("TS test4 run failed: %v\n%s", err, string(tsOutBytes))
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	want := `[{"order_id":"wo1","equipment_id":"eq_root","score":50,"escalated":false},{"order_id":"wo2","equipment_id":"eq_pump","score":84,"escalated":true},{"order_id":"wo3","equipment_id":"eq_motor","score":108,"escalated":true}]`
	if goOut != want {
		t.Errorf("Go test4 mismatch:\n  got:  %s\n  want: %s", goOut, want)
	}
	if tsOut != want {
		t.Errorf("TS test4 mismatch:\n  got:  %s\n  want: %s", tsOut, want)
	}
}

func TestSubfolderNamespacesParity(t *testing.T) {
	test5Dir := filepath.Join("tests", "py", "test5")
	res, err := transpiler.TranspileDir(test5Dir, "", "", transpiler.Options{
		GoPackage: "test5",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("failed to transpile tests/py/test5: %v", err)
	}

	tmpDir := t.TempDir()

	// 1. Python 3 native execution
	pyRunner := `
import sys
sys.path.insert(0, "tests/py/test5")
import billing, inventory, checkout

b = billing.Item()
b.id = "sku1"
b.price = 100
inv = inventory.Item()
inv.id = "sku1"
inv.quantity = 4
r1 = checkout.process_order("sku1", 100, 5)
print(f"{billing.total_with_tax(b)},{inventory.needs_restock(inv)},{billing.TAX_RATE},{r1[0]},{r1[1]}")
`
	pyCmd := exec.Command("python3", "-B", "-c", pyRunner)
	pyOutBytes, err := pyCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Python test5 run failed: %v\n%s", err, string(pyOutBytes))
	}
	pyOut := strings.ToLower(strings.TrimSpace(string(pyOutBytes)))

	// 2. Go execution (calling both top-level ProcessOrder and namespaced Billing.* / Inventory.*)
	goDir := filepath.Join(tmpDir, "go_t5")
	_ = os.MkdirAll(filepath.Join(goDir, "test5"), 0o755)
	_ = os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module t5_e2e\n\ngo 1.25.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goDir, "test5", "test5.go"), []byte(res.GoCode), 0o644)
	goMain := `package main
import (
	"fmt"
	"t5_e2e/test5"
)
func main() {
	var b test5.BillingItem = test5.Billing.Item()
	b.Id = "sku1"
	b.Price = 100
	var inv test5.InventoryItem = test5.Inventory.Item()
	inv.Id = "sku1"
	inv.Quantity = 4
	tot, restock := test5.ProcessOrder("sku1", 100, 5)
	fmt.Printf("%d,%v,%d,%d,%v\n", test5.Billing.TotalWithTax(b), test5.Inventory.NeedsRestock(inv), test5.Billing.TAXRATE, tot, restock)
}
`
	_ = os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644)
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOutBytes, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go test5 run failed: %v\n%s\n%s", err, string(goOutBytes), res.GoCode)
	}
	goOut := strings.TrimSpace(string(goOutBytes))

	// 3. TypeScript execution in Node 24 (using billing.Item & inventory.Item types + runtime namespaces)
	tsDir := filepath.Join(tmpDir, "ts_t5")
	_ = os.MkdirAll(tsDir, 0o755)
	_ = os.WriteFile(filepath.Join(tsDir, "test5.ts"), []byte(res.TSCode), 0o644)
	tsMain := `import { billing, inventory, process_order } from "./test5.ts";
const b: billing.Item = billing.Item();
b.id = "sku1";
b.price = 100;
const inv: inventory.Item = inventory.Item();
inv.id = "sku1";
inv.quantity = 4;
const [tot, restock] = process_order("sku1", 100, 5);
console.log([billing.total_with_tax(b), inventory.needs_restock(inv), billing.TAX_RATE, tot, restock].join(","));
`
	_ = os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644)
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("TS test5 run failed: %v\n%s\n%s", err, string(tsOutBytes), res.TSCode)
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	want := "120,true,20,120,true"
	if pyOut != want || goOut != want || tsOut != want {
		t.Fatalf("3-way parity mismatch (want %q):\n  py: %s\n  go: %s\n  ts: %s", want, pyOut, goOut, tsOut)
	}
}

func TestWhileNarrowingAndOptionalEqualityParity(t *testing.T) {
	src := `
class Asset:
    id_: str
    parent_asset_id: str | None

def find_parent(all_assets: list[Asset], asset_id: str) -> Asset | None:
    by_id: dict[str, Asset] = {}
    for a in all_assets:
        by_id[a.id_] = a
    if asset_id not in by_id:
        return None
    cur: Asset = by_id[asset_id]
    if cur.parent_asset_id is not None and cur.parent_asset_id in by_id:
        return by_id[cur.parent_asset_id]
    return None

def get_ancestor_family(all_assets: list[Asset], asset_id: str) -> list[Asset]:
    family: list[Asset] = []
    current_id: str = asset_id
    current_asset: Asset | None = find_parent(all_assets, current_id)
    while current_asset is not None:
        family.append(current_asset)
        current_id = current_asset.id_
        current_asset = find_parent(all_assets, current_id)
    return family

def get_direct_children(all_assets: list[Asset], asset_id: str) -> list[Asset]:
    out: list[Asset] = []
    for asset in all_assets:
        if asset.parent_asset_id == asset_id:
            out.append(asset)
    return out

def count_non_matching_parent(all_assets: list[Asset], asset_id: str) -> int:
    n: int = 0
    for asset in all_assets:
        if asset.parent_asset_id != asset_id:
            n += 1
    return n

def same_parent(a: Asset, b: Asset) -> bool:
    return a.parent_asset_id == b.parent_asset_id
`
	res, err := transpiler.TranspileSource("narrow.py", src, transpiler.Options{
		GoPackage: "narrow",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("transpile narrow.py failed: %v", err)
	}

	// Negative test: using current_asset after reassignment inside while without re-checking must fail
	assertValidationCode(t, "reject_use_after_reassign_in_while", `
class Asset:
    id_: str

def next_asset() -> Asset | None:
    return None

def bad() -> str:
    cur: Asset | None = next_asset()
    while cur is not None:
        cur = next_asset()
        return cur.id_
    return ""
`, checker.ErrUnknownField)

	tmpDir := t.TempDir()

	// 1. Go execution
	goDir := filepath.Join(tmpDir, "go_narrow")
	_ = os.MkdirAll(filepath.Join(goDir, "narrow"), 0o755)
	_ = os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module narrow_e2e\n\ngo 1.25.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goDir, "narrow", "narrow.go"), []byte(res.GoCode), 0o644)
	goMain := `package main
import (
	"fmt"
	"strings"
	"narrow_e2e/narrow"
)
func sp(s string) *string { return &s }
func main() {
	// Deliberately use two distinct *string pointers holding "a1" to test value equality
	a1 := narrow.Asset{Id: "a1", ParentAssetId: nil}
	a2 := narrow.Asset{Id: "a2", ParentAssetId: sp("a1")}
	a3 := narrow.Asset{Id: "a3", ParentAssetId: sp("a2")}
	a4 := narrow.Asset{Id: "a4", ParentAssetId: sp("a1")}
	all := []narrow.Asset{a1, a2, a3, a4}

	fam := narrow.GetAncestorFamily(all, "a3")
	var famIds []string
	for _, a := range fam {
		famIds = append(famIds, a.Id)
	}
	kids := narrow.GetDirectChildren(all, "a1")
	var kidIds []string
	for _, a := range kids {
		kidIds = append(kidIds, a.Id)
	}
	nonMatch := narrow.CountNonMatchingParent(all, "a1")
	sameP := narrow.SameParent(a2, a4)
	diffP := narrow.SameParent(a1, a2)
	fmt.Printf("%s|%s|%d|%v|%v\n", strings.Join(famIds, ","), strings.Join(kidIds, ","), nonMatch, sameP, diffP)
}
`
	_ = os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644)
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOutBytes, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go narrow run failed: %v\n%s\n%s", err, string(goOutBytes), res.GoCode)
	}
	goOut := strings.TrimSpace(string(goOutBytes))

	// 2. TypeScript execution
	tsDir := filepath.Join(tmpDir, "ts_narrow")
	_ = os.MkdirAll(tsDir, 0o755)
	_ = os.WriteFile(filepath.Join(tsDir, "narrow.ts"), []byte(res.TSCode), 0o644)
	tsMain := `import { get_ancestor_family, get_direct_children, count_non_matching_parent, same_parent } from "./narrow.ts";
const a1 = { id_: "a1", parent_asset_id: null };
const a2 = { id_: "a2", parent_asset_id: "a1" };
const a3 = { id_: "a3", parent_asset_id: "a2" };
const a4 = { id_: "a4", parent_asset_id: "a1" };
const all = [a1, a2, a3, a4];
const fam = get_ancestor_family(all, "a3").map((a) => a.id_).join(",");
const kids = get_direct_children(all, "a1").map((a) => a.id_).join(",");
const nonMatch = count_non_matching_parent(all, "a1");
const sameP = same_parent(a2, a4);
const diffP = same_parent(a1, a2);
console.log([fam, kids, nonMatch, sameP, diffP].join("|"));
`
	_ = os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644)
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("TS narrow run failed: %v\n%s\n%s", err, string(tsOutBytes), res.TSCode)
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	want := "a2,a1|a2,a4|2|true|false"
	if goOut != want || tsOut != want {
		t.Fatalf("parity mismatch (want %q):\n  go: %s\n  ts: %s", want, goOut, tsOut)
	}
}

func TestEndToEndParityTest6OptionalGuardAndNilInit(t *testing.T) {
	inDir := filepath.Join("tests", "py", "test6")
	res, err := transpiler.TranspileDir(inDir, "", "", transpiler.Options{
		GoPackage: "test6",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("TranspileDir(test6) failed: %v", err)
	}

	tmpDir := t.TempDir()

	// 1. Go execution
	goDir := filepath.Join(tmpDir, "go_t6")
	_ = os.MkdirAll(filepath.Join(goDir, "test6"), 0o755)
	_ = os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module t6_e2e\n\ngo 1.25.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goDir, "test6", "test6.go"), []byte(res.GoCode), 0o644)
	goMain := `package main
import (
	"fmt"
	"t6_e2e/test6"
)
func sp(s string) *string { return &s }
func show(p *string) string {
	if p == nil {
		return "NONE"
	}
	return *p
}
func main() {
	r1 := test6.Bar(nil)
	f2 := test6.Foo{A: 1, B: nil}
	r2 := test6.Bar(&f2)
	f3 := test6.Foo{A: 2, B: sp("hello")}
	r3 := test6.Bar(&f3)
	fmt.Printf("%s|%s|%s\n", show(r1), show(r2), show(r3))
}
`
	_ = os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644)
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOutBytes, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go test6 run failed: %v\n%s\n%s", err, string(goOutBytes), res.GoCode)
	}
	goOut := strings.TrimSpace(string(goOutBytes))

	// 2. TypeScript execution
	tsDir := filepath.Join(tmpDir, "ts_t6")
	_ = os.MkdirAll(tsDir, 0o755)
	_ = os.WriteFile(filepath.Join(tsDir, "test6.ts"), []byte(res.TSCode), 0o644)
	tsMain := `import { bar } from "./test6.ts";
const show = (p: string | null) => (p === null ? "NONE" : p);
const r1 = bar(null);
const r2 = bar({ a: 1, b: null });
const r3 = bar({ a: 2, b: "hello" });
console.log([show(r1), show(r2), show(r3)].join("|"));
`
	_ = os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644)
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("TS test6 run failed: %v\n%s\n%s", err, string(tsOutBytes), res.TSCode)
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	// 3. Python execution
	pyRunner := `import sys
sys.path.insert(0, "tests/py/test6")
import test as m
def show(p):
    return "NONE" if p is None else p
r1 = m.bar(None)
f2 = m.foo()
f2.a = 1
f2.b = None
r2 = m.bar(f2)
f3 = m.foo()
f3.a = 2
f3.b = "hello"
r3 = m.bar(f3)
print("|".join([show(r1), show(r2), show(r3)]))
`
	pyCmd := exec.Command("python3", "-c", pyRunner)
	pyOutBytes, err := pyCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Python test6 run failed: %v\n%s", err, string(pyOutBytes))
	}
	pyOut := strings.TrimSpace(string(pyOutBytes))

	want := "NONE|NONE|hello"
	if goOut != want || tsOut != want || pyOut != want {
		t.Fatalf("test6 parity mismatch (want %q):\n  go: %s\n  ts: %s\n  py: %s", want, goOut, tsOut, pyOut)
	}
}
