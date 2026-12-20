package main_test

import (
	"encoding/json"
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
	"github.com/mujdecisy/lomorf/tests/out/test7"
	"github.com/mujdecisy/lomorf/tests/out/test7/pb"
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

func TestExternalTypeBindingValidation(t *testing.T) {
	assertValidationCode(t, "empty_bind", `
# lomorf:bind
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "unknown_bind_key", `
# lomorf:bind rust="crate::Asset"
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "duplicate_bind_key_same_line", `
# lomorf:bind go="example.com/pb:Asset" go="example.com/pb2:Asset"
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "duplicate_bind_key_multi_line", `
# lomorf:bind go="example.com/pb:Asset"
# lomorf:bind go="example.com/pb2:Asset"
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "malformed_missing_eq", `
# lomorf:bind go "example.com/pb:Asset"
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "malformed_unterminated_quote", `
# lomorf:bind go="example.com/pb:Asset
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "misplaced_before_def", `
# lomorf:bind go="example.com/pb:Asset"
def f() -> int:
    return 1
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "misplaced_inside_func", `
def f() -> int:
    # lomorf:bind go="example.com/pb:Asset"
    return 1
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "misplaced_in_class_before_pass", `
class Asset:
    # lomorf:bind go="ID"
    pass
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "misplaced_in_class_before_def", `
class Asset:
    # lomorf:bind go="ID"
    def m() -> None:
        pass
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "misplaced_in_class_at_end", `
class Asset:
    id: str
    # lomorf:bind go="ID"
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "unexported_external_go_type", `
# lomorf:bind go="example.com/pb:asset"
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "unexported_external_go_field", `
# lomorf:bind go="example.com/pb:Asset"
class Asset:
    id: str  # lomorf:bind go="id"
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "invalid_go_multiple_colons", `
# lomorf:bind go="example.com:8080/pb:Asset"
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "invalid_ts_multiple_colons", `
# lomorf:bind ts="./gen:pb:Asset"
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "invalid_go_ident", `
# lomorf:bind go=":123Bad"
class Asset:
    id: str
`, checker.ErrInvalidBinding)

	assertValidationCode(t, "invalid_ts_ident", `
# lomorf:bind ts=":class"
class Asset:
    id: str
`, checker.ErrInvalidBinding)
}

func TestExternalTypeBindingCodegen(t *testing.T) {
	t.Run("pointer_go_and_ts_with_field_overrides", func(t *testing.T) {
		src := `
# lomorf:bind go="*github.com/org/repo/gen/assetpb:Asset"
# lomorf:bind ts="./gen/asset_pb:Asset"
class Asset:
    id: str
    type_: str  # lomorf:bind go="Type" ts="type"
    # lomorf:bind ts="parentId"
    parent_id: str | None

def make_asset(id: str, kind: str) -> Asset:
    a: Asset = Asset()
    a.id = id
    a.type_ = kind
    a.parent_id = None
    return a

def maybe_get(a: Asset | None) -> Asset | None:
    if a is None:
        return None
    if a.parent_id is not None:
        return a
    return a

def same_asset(a: Asset, b: Asset | None) -> bool:
    return a == b
`
		res, err := transpiler.TranspileSource("assets.py", src, transpiler.Options{
			GoPackage: "assets",
			EmitGo:    true,
			EmitTS:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Go assertions
		if strings.Contains(res.GoCode, "type Asset struct") {
			t.Errorf("Go output should not emit Asset struct:\n%s", res.GoCode)
		}
		if !strings.Contains(res.GoCode, `assetpb "github.com/org/repo/gen/assetpb"`) {
			t.Errorf("Go output missing external import:\n%s", res.GoCode)
		}
		if strings.Contains(res.GoCode, "**assetpb.Asset") {
			t.Errorf("Go output should not double-pointer Asset | None:\n%s", res.GoCode)
		}
		if strings.Contains(res.GoCode, "_ptr(") {
			t.Errorf("Go output should not wrap pointer-bound Asset in _ptr:\n%s", res.GoCode)
		}
		if strings.Contains(res.GoCode, "_optEq") || strings.Contains(res.GoCode, "_optPtrEq") {
			t.Errorf("Go output should compare pointer-bound Asset directly with ==:\n%s", res.GoCode)
		}
		if !strings.Contains(res.GoCode, "a := &assetpb.Asset{}") {
			t.Errorf("Go output should instantiate pointer-bound Asset with &assetpb.Asset{}:\n%s", res.GoCode)
		}
		if !strings.Contains(res.GoCode, "a.Type = kind") {
			t.Errorf("Go output should apply go field override:\n%s", res.GoCode)
		}

		// TS assertions
		if strings.Contains(res.TSCode, "export interface Asset") {
			t.Errorf("TS output should not emit Asset interface:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, `import type { Asset } from "./gen/asset_pb";`) {
			t.Errorf("TS output missing import type:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, "a.type = kind;") {
			t.Errorf("TS output should apply inline ts field override:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, "a.parentId = null;") {
			t.Errorf("TS output should apply line-above ts field override:\n%s", res.TSCode)
		}
	})

	t.Run("value_go_and_default_names", func(t *testing.T) {
		src := `
# lomorf:bind go="example.com/pb" ts="./pb"
class line_item:
    sku: str

def make_item(sku: str) -> line_item:
    item: line_item = line_item()
    item.sku = sku
    return item
`
		res, err := transpiler.TranspileSource("items.py", src, transpiler.Options{
			GoPackage: "items",
			EmitGo:    true,
			EmitTS:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(res.GoCode, `pb "example.com/pb"`) || !strings.Contains(res.GoCode, "pb.LineItem{}") {
			t.Errorf("expected default Go value binding pb.LineItem, got:\n%s", res.GoCode)
		}
		if !strings.Contains(res.TSCode, `import type { line_item } from "./pb";`) {
			t.Errorf("expected default TS binding line_item, got:\n%s", res.TSCode)
		}
	})

	t.Run("partial_bindings", func(t *testing.T) {
		src := `
# lomorf:bind go="example.com/goonly:GoOnly"
class GoOnly:
    name: str

# lomorf:bind ts="./tsonly:TsOnly"
class TsOnly:
    code: int

def use_both(g: GoOnly, t: TsOnly) -> str:
    return g.name
`
		res, err := transpiler.TranspileSource("partial.py", src, transpiler.Options{
			GoPackage: "partial",
			EmitGo:    true,
			EmitTS:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(res.GoCode, "type GoOnly struct") {
			t.Errorf("GoOnly struct should not be emitted in Go:\n%s", res.GoCode)
		}
		if !strings.Contains(res.GoCode, "type TsOnly struct") {
			t.Errorf("TsOnly struct should be emitted in Go:\n%s", res.GoCode)
		}
		if !strings.Contains(res.TSCode, "export interface GoOnly") {
			t.Errorf("GoOnly interface should be emitted in TS:\n%s", res.TSCode)
		}
		if strings.Contains(res.TSCode, "export interface TsOnly") {
			t.Errorf("TsOnly interface should not be emitted in TS:\n%s", res.TSCode)
		}
	})

	t.Run("same_package_go_and_ambient_ts", func(t *testing.T) {
		src := `
# lomorf:bind go="*:LocalAsset" ts=":AmbientAsset"
class Asset:
    id: str

def get_id(a: Asset) -> str:
    return a.id
`
		res, err := transpiler.TranspileSource("local.py", src, transpiler.Options{
			GoPackage: "local",
			EmitGo:    true,
			EmitTS:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(res.GoCode, "import (") || strings.Contains(res.GoCode, "type LocalAsset") {
			t.Errorf("same-package Go binding should not emit import or struct:\n%s", res.GoCode)
		}
		if !strings.Contains(res.GoCode, "func GetId(a *LocalAsset) string") {
			t.Errorf("expected *LocalAsset parameter in Go:\n%s", res.GoCode)
		}
		if strings.Contains(res.TSCode, "import type") || strings.Contains(res.TSCode, "export interface") {
			t.Errorf("ambient TS binding should not emit import or interface:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, "export function get_id(a: AmbientAsset): string") {
			t.Errorf("expected AmbientAsset parameter in TS:\n%s", res.TSCode)
		}
	})

	t.Run("unused_bound_class_no_imports", func(t *testing.T) {
		src := `
# lomorf:bind go="*example.com/unused:Unused" ts="./unused:Unused"
class Unused:
    id: str

def add(a: int, b: int) -> int:
    return a + b
`
		res, err := transpiler.TranspileSource("unused.py", src, transpiler.Options{
			GoPackage: "unused",
			EmitGo:    true,
			EmitTS:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(res.GoCode, "example.com/unused") {
			t.Errorf("unused bound class should not emit Go import:\n%s", res.GoCode)
		}
		if strings.Contains(res.TSCode, "./unused") {
			t.Errorf("unused bound class should not emit TS import:\n%s", res.TSCode)
		}
	})

	t.Run("import_alias_disambiguation", func(t *testing.T) {
		src := `
# lomorf:bind go="example.com/a/pb:Item" ts="./a:Item"
class ItemA:
    id: str

# lomorf:bind go="example.com/b/pb:Item" ts="./b:Item"
class ItemB:
    id: str

# lomorf:bind ts="./a:Extra"
class Extra:
    id: str

class Item:
    id: str

def combine(pb: str, a: ItemA, b: ItemB, e: Extra, local: Item) -> str:
    return pb + a.id + b.id + e.id + local.id
`
		res, err := transpiler.TranspileSource("alias.py", src, transpiler.Options{
			GoPackage: "alias",
			EmitGo:    true,
			EmitTS:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(res.GoCode, `pb2 "example.com/a/pb"`) || !strings.Contains(res.GoCode, `pb3 "example.com/b/pb"`) {
			t.Errorf("expected Go import alias disambiguation avoiding param 'pb':\n%s", res.GoCode)
		}
		if !strings.Contains(res.TSCode, `import type { Item as Item_2, Extra } from "./a";`) {
			t.Errorf("expected grouped TS import with alias avoiding local class Item:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, `import type { Item as Item_3 } from "./b";`) {
			t.Errorf("expected disambiguated second TS import:\n%s", res.TSCode)
		}
	})

	t.Run("multifile_and_subfolder_namespace", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "billing"), 0o755); err != nil {
			t.Fatal(err)
		}
		modelsPy := `
# lomorf:bind go="*example.com/pb:Asset" ts="./pb:Asset"
class Asset:
    id: str
`
		billingPy := `
# lomorf:bind go="*example.com/billingpb:Item" ts="./billing_pb:Item"
class Item:
    sku: str
`
		mainPy := `
from models import Asset
import billing

def check(a: Asset) -> billing.Item:
    it: billing.Item = billing.Item()
    it.sku = a.id
    return it
`
		if err := os.WriteFile(filepath.Join(dir, "models.py"), []byte(modelsPy), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "billing", "models.py"), []byte(billingPy), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte(mainPy), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := transpiler.TranspileDir(dir, "", "", transpiler.Options{
			GoPackage: "multi",
			EmitGo:    true,
			EmitTS:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(res.GoCode, "func (_ns_billing) Item() *billingpb.Item") {
			t.Errorf("expected namespaced Go constructor returning *billingpb.Item:\n%s", res.GoCode)
		}
		if !strings.Contains(res.GoCode, "func Check(a *pb.Asset) *billingpb.Item") {
			t.Errorf("expected imported Asset binding in Go signature:\n%s", res.GoCode)
		}
		if strings.Contains(res.TSCode, "export namespace billing") {
			t.Errorf("bound-only namespace should not emit empty TS namespace block:\n%s", res.TSCode)
		}
		if strings.Contains(res.TSCode, "_ns_billing_Item") {
			t.Errorf("TS-bound namespaced class should not emit factory function:\n%s", res.TSCode)
		}
		if strings.Contains(res.TSCode, "export const billing") {
			t.Errorf("bound-only namespace should not emit empty TS runtime namespace object:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, `import type { Item } from "./billing_pb";`) {
			t.Errorf("expected TS import type for referenced bound Item:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, `let it: Item = { sku: "" };`) {
			t.Errorf("expected inline zero object literal for instantiated namespaced TS-bound Item:\n%s", res.TSCode)
		}
	})

	t.Run("namespaced_bound_types_omit_ts_factories", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "graph"), 0o755); err != nil {
			t.Fatal(err)
		}
		messagesPy := `
# lomorf:bind go="*example.com/pb:Node" ts="./pb:Node"
class Node:
    pass

# lomorf:bind go="*example.com/pb:Binding" ts="./pb:Binding"
class Binding:
    id: str

# lomorf:bind go="*example.com/pb:UnusedMsg" ts="./pb:UnusedMsg"
class UnusedMsg:
    pass

# lomorf:bind go="*example.com/pb:GoOnly"
class GoOnly:
    label: str

class Summary:
    count: int
`
		logicPy := `
from messages import Node, Binding, GoOnly, Summary

MAX_DEPTH: int = 10

def summarize(n: Node, b: Binding, g: GoOnly) -> Summary:
    s: Summary = Summary()
    if b.id != "" and g.label != "":
        s.count = 1
    else:
        s.count = 0
    return s
`
		if err := os.WriteFile(filepath.Join(dir, "graph", "messages.py"), []byte(messagesPy), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "graph", "logic.py"), []byte(logicPy), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := transpiler.TranspileDir(dir, "", "", transpiler.Options{
			GoPackage: "graphpkg",
			EmitGo:    true,
			EmitTS:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if !strings.Contains(res.TSCode, `import type { Node, Binding } from "./pb";`) {
			t.Errorf("expected import type for Node and Binding:\n%s", res.TSCode)
		}
		if strings.Contains(res.TSCode, "UnusedMsg") {
			t.Errorf("unused TS-bound namespaced class should not appear in TS output:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, "export namespace graph {") {
			t.Errorf("expected export namespace graph block:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, "export interface GoOnly {") {
			t.Errorf("expected GoOnly interface in graph namespace:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, "export interface Summary {") {
			t.Errorf("expected Summary interface in graph namespace:\n%s", res.TSCode)
		}
		if strings.Contains(res.TSCode, "export interface Node") || strings.Contains(res.TSCode, "export interface Binding") {
			t.Errorf("TS-bound classes should not emit interfaces:\n%s", res.TSCode)
		}
		if strings.Contains(res.TSCode, "_ns_graph_Node") || strings.Contains(res.TSCode, "_ns_graph_Binding") || strings.Contains(res.TSCode, "_ns_graph_UnusedMsg") {
			t.Errorf("TS-bound namespaced classes should not emit factory functions:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, "function _ns_graph_GoOnly(): graph.GoOnly {") {
			t.Errorf("expected factory function for GoOnly:\n%s", res.TSCode)
		}
		if !strings.Contains(res.TSCode, "function _ns_graph_Summary(): graph.Summary {") {
			t.Errorf("expected factory function for Summary:\n%s", res.TSCode)
		}
		constIdx := strings.Index(res.TSCode, "export const graph = {")
		if constIdx == -1 {
			t.Fatalf("expected export const graph runtime object:\n%s", res.TSCode)
		}
		constBlock := res.TSCode[constIdx:]
		for _, want := range []string{
			"GoOnly: _ns_graph_GoOnly,",
			"Summary: _ns_graph_Summary,",
			"MAX_DEPTH: _ns_graph_MAX_DEPTH,",
			"summarize: _ns_graph_summarize,",
		} {
			if !strings.Contains(constBlock, want) {
				t.Errorf("expected %q in export const graph block:\n%s", want, constBlock)
			}
		}
		for _, forbid := range []string{"Node:", "Binding:", "UnusedMsg:"} {
			if strings.Contains(constBlock, forbid) {
				t.Errorf("did not expect %q in export const graph block:\n%s", forbid, constBlock)
			}
		}
	})
}

func TestExternalTypeBindingE2E(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Transpile Python source with proto-like pointer Go binding + camelCase TS binding
	pyDir := filepath.Join(tmpDir, "py")
	if err := os.MkdirAll(pyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pySrc := `# lomorf:bind go="*e2e/pb:Asset" ts="./asset_pb:Asset"
class Asset:
    id: str
    type_: str  # lomorf:bind go="Type" ts="type"
    # lomorf:bind ts="parentId"
    parent_id: str | None

def is_bindable(asset: Asset) -> bool:
    return asset.type_ == "a" or asset.type_ == "c"

def find_bindable_ancestor(asset: Asset, all_assets: dict[str, Asset]) -> Asset | None:
    if asset.parent_id is None:
        return None
    parent: Asset = all_assets[asset.parent_id]
    if is_bindable(parent):
        return parent
    return find_bindable_ancestor(parent, all_assets)

def make_root(id: str) -> Asset:
    a: Asset = Asset()
    a.id = id
    a.type_ = "a"
    a.parent_id = None
    return a
`
	if err := os.WriteFile(filepath.Join(pyDir, "logic.py"), []byte(pySrc), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := transpiler.TranspileDir(pyDir, "", "", transpiler.Options{
		GoPackage: "logic",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("failed to transpile bound source: %v", err)
	}

	// 2. Python direct execution (confirms # lomorf:bind stays 100% runnable)
	pyRunner := `import json, sys
sys.path.insert(0, ` + `"` + pyDir + `"` + `)
import logic

def make(id, t, pid):
    a = logic.Asset()
    a.id = id
    a.type_ = t
    a.parent_id = pid
    return a

assets = {
    "root": make("root", "a", None),
    "mid": make("mid", "b", "root"),
    "leaf": make("leaf", "b", "mid"),
}
anc = logic.find_bindable_ancestor(assets["leaf"], assets)
made = logic.make_root("gen")
print(json.dumps({"ancestor": anc.id if anc is not None else None, "made_id": made.id, "made_type": made.type_}))
`
	pyCmd := exec.Command("python3", "-c", pyRunner)
	pyOutBytes, err := pyCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python run failed: %v\n%s", err, string(pyOutBytes))
	}
	pyOut := strings.TrimSpace(strings.ReplaceAll(string(pyOutBytes), ": ", ":"))
	pyOut = strings.ReplaceAll(pyOut, ", ", ",")

	// 3. Go E2E with simulated protobuf struct containing sync.Mutex (must not copy by value!)
	goDir := filepath.Join(tmpDir, "go_e2e")
	if err := os.MkdirAll(filepath.Join(goDir, "pb"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(goDir, "logic"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module e2e\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pbSrc := `package pb

import "sync"

type Asset struct {
	mu       sync.Mutex
	unknown  []byte
	Id       string
	Type     string
	ParentId *string
}
`
	if err := os.WriteFile(filepath.Join(goDir, "pb", "asset.pb.go"), []byte(pbSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "logic", "logic.go"), []byte(res.GoCode), 0o644); err != nil {
		t.Fatal(err)
	}
	goMain := `package main

import (
	"encoding/json"
	"fmt"

	"e2e/logic"
	"e2e/pb"
)

func strPtr(s string) *string { return &s }

func main() {
	assets := map[string]*pb.Asset{
		"root": {Id: "root", Type: "a", ParentId: nil},
		"mid":  {Id: "mid", Type: "b", ParentId: strPtr("root")},
		"leaf": {Id: "leaf", Type: "b", ParentId: strPtr("mid")},
	}
	anc := logic.FindBindableAncestor(assets["leaf"], assets)
	var ancId any
	if anc != nil {
		ancId = anc.Id
	}
	made := logic.MakeRoot("gen")
	out := map[string]any{"ancestor": ancId, "made_id": made.Id, "made_type": made.Type}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
}
`
	if err := os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goMain), 0o644); err != nil {
		t.Fatal(err)
	}
	vetCmd := exec.Command("go", "vet", "./...")
	vetCmd.Dir = goDir
	if vetOut, err := vetCmd.CombinedOutput(); err != nil {
		t.Fatalf("go vet failed on proto-bound generated code: %v\n%s\nCode:\n%s", err, string(vetOut), res.GoCode)
	}
	goCmd := exec.Command("go", "run", ".")
	goCmd.Dir = goDir
	goOutBytes, err := goCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run failed on proto-bound generated code: %v\n%s\nCode:\n%s", err, string(goOutBytes), res.GoCode)
	}
	goOut := strings.TrimSpace(string(goOutBytes))

	// 4. TypeScript E2E with simulated proto interface
	tsDir := filepath.Join(tmpDir, "ts_e2e")
	if err := os.MkdirAll(tsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	assetPBSrc := `export interface Asset {
  id: string;
  type: string;
  parentId: string | null;
}
`
	if err := os.WriteFile(filepath.Join(tsDir, "asset_pb.ts"), []byte(assetPBSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tsDir, "logic.ts"), []byte(res.TSCode), 0o644); err != nil {
		t.Fatal(err)
	}
	tsMain := `import { find_bindable_ancestor, make_root } from "./logic.ts";
import type { Asset } from "./asset_pb.ts";

const assets = new Map<string, Asset>([
  ["root", { id: "root", type: "a", parentId: null }],
  ["mid", { id: "mid", type: "b", parentId: "root" }],
  ["leaf", { id: "leaf", type: "b", parentId: "mid" }],
]);
const anc = find_bindable_ancestor(assets.get("leaf")!, assets);
const made = make_root("gen");
console.log(JSON.stringify({ ancestor: anc !== null ? anc.id : null, made_id: made.id, made_type: made.type }));
`
	if err := os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644); err != nil {
		t.Fatal(err)
	}
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node run failed on bound TS code: %v\n%s\nCode:\n%s", err, string(tsOutBytes), res.TSCode)
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	want := `{"ancestor":"root","made_id":"gen","made_type":"a"}`
	if pyOut != want || goOut != want || tsOut != want {
		t.Fatalf("external binding parity mismatch (want %s):\n  py: %s\n  go: %s\n  ts: %s", want, pyOut, goOut, tsOut)
	}

	// 5. Same-package Go binding E2E
	samePkgPyDir := filepath.Join(tmpDir, "same_py")
	if err := os.MkdirAll(samePkgPyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	samePkgPy := `# lomorf:bind go=":ExistingAsset"
class Asset:
    id: str

def get_asset_id(a: Asset) -> str:
    return a.id
`
	if err := os.WriteFile(filepath.Join(samePkgPyDir, "same.py"), []byte(samePkgPy), 0o644); err != nil {
		t.Fatal(err)
	}
	sameRes, err := transpiler.TranspileDir(samePkgPyDir, "", "", transpiler.Options{
		GoPackage: "samepkg",
		EmitGo:    true,
		EmitTS:    false,
	})
	if err != nil {
		t.Fatalf("failed to transpile same-package binding: %v", err)
	}
	sameGoDir := filepath.Join(tmpDir, "same_go")
	if err := os.MkdirAll(filepath.Join(sameGoDir, "samepkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sameGoDir, "go.mod"), []byte("module samee2e\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sameGoDir, "samepkg", "existing.go"), []byte("package samepkg\n\ntype ExistingAsset struct {\n\tId string\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sameGoDir, "samepkg", "gen.go"), []byte(sameRes.GoCode), 0o644); err != nil {
		t.Fatal(err)
	}
	sameMain := `package main

import (
	"fmt"
	"samee2e/samepkg"
)

func main() {
	fmt.Println(samepkg.GetAssetId(samepkg.ExistingAsset{Id: "ok"}))
}
`
	if err := os.WriteFile(filepath.Join(sameGoDir, "main.go"), []byte(sameMain), 0o644); err != nil {
		t.Fatal(err)
	}
	sameCmd := exec.Command("go", "run", ".")
	sameCmd.Dir = sameGoDir
	sameOut, err := sameCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("same-package Go binding run failed: %v\n%s\nCode:\n%s", err, string(sameOut), sameRes.GoCode)
	}
	if strings.TrimSpace(string(sameOut)) != "ok" {
		t.Fatalf("same-package Go binding got %q, want \"ok\"", string(sameOut))
	}

	// 6. Namespaced bound protobuf-style types E2E (opaque pass & partial-field stubs with extra required TS fields)
	nsPyDir := filepath.Join(tmpDir, "ns_py")
	if err := os.MkdirAll(filepath.Join(nsPyDir, "graph"), 0o755); err != nil {
		t.Fatal(err)
	}
	nsMessagesPy := `# lomorf:bind go="*nse2e/pb:Node" ts="./pb.ts:Node"
class Node:
    pass

# lomorf:bind go="*nse2e/pb:Binding" ts="./pb.ts:Binding"
class Binding:
    id: str

class Summary:
    binding_id: str
    has_node: bool
`
	nsLogicPy := `from messages import Node, Binding, Summary

def build_summary(node: Node, binding: Binding) -> Summary:
    s: Summary = Summary()
    s.binding_id = binding.id
    s.has_node = True
    return s
`
	if err := os.WriteFile(filepath.Join(nsPyDir, "graph", "messages.py"), []byte(nsMessagesPy), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nsPyDir, "graph", "logic.py"), []byte(nsLogicPy), 0o644); err != nil {
		t.Fatal(err)
	}
	nsRes, err := transpiler.TranspileDir(nsPyDir, "", "", transpiler.Options{
		GoPackage: "nslogic",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("failed to transpile namespaced bound source: %v", err)
	}
	if strings.Contains(nsRes.TSCode, "_ns_graph_Node") || strings.Contains(nsRes.TSCode, "_ns_graph_Binding") {
		t.Fatalf("namespaced bound TS code should not emit bound factories:\n%s", nsRes.TSCode)
	}

	nsPyRunner := `import json, sys
sys.path.insert(0, ` + `"` + filepath.Join(nsPyDir, "graph") + `"` + `)
import messages, logic

n = messages.Node()
b = messages.Binding()
b.id = "b-42"
s = logic.build_summary(n, b)
print(json.dumps({"binding_id": s.binding_id, "has_node": s.has_node}))
`
	nsPyCmd := exec.Command("python3", "-c", nsPyRunner)
	nsPyOutBytes, err := nsPyCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("namespaced python run failed: %v\n%s", err, string(nsPyOutBytes))
	}
	nsPyOut := strings.TrimSpace(strings.ReplaceAll(string(nsPyOutBytes), ": ", ":"))
	nsPyOut = strings.ReplaceAll(nsPyOut, ", ", ",")

	nsGoDir := filepath.Join(tmpDir, "ns_go")
	if err := os.MkdirAll(filepath.Join(nsGoDir, "pb"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(nsGoDir, "nslogic"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nsGoDir, "go.mod"), []byte("module nse2e\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nsGoPb := `package pb

type Node struct {
	TypeName string
}

type Binding struct {
	TypeName     string
	RequiredMeta int
	Id           string
}
`
	if err := os.WriteFile(filepath.Join(nsGoDir, "pb", "pb.go"), []byte(nsGoPb), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nsGoDir, "nslogic", "nslogic.go"), []byte(nsRes.GoCode), 0o644); err != nil {
		t.Fatal(err)
	}
	nsGoMain := `package main

import (
	"encoding/json"
	"fmt"

	"nse2e/nslogic"
	"nse2e/pb"
)

func main() {
	s := nslogic.Graph.BuildSummary(&pb.Node{TypeName: "Node"}, &pb.Binding{TypeName: "Binding", RequiredMeta: 7, Id: "b-42"})
	b, _ := json.Marshal(map[string]any{"binding_id": s.BindingId, "has_node": s.HasNode})
	fmt.Println(string(b))
}
`
	if err := os.WriteFile(filepath.Join(nsGoDir, "main.go"), []byte(nsGoMain), 0o644); err != nil {
		t.Fatal(err)
	}
	nsVetCmd := exec.Command("go", "vet", "./...")
	nsVetCmd.Dir = nsGoDir
	if vetOut, err := nsVetCmd.CombinedOutput(); err != nil {
		t.Fatalf("go vet failed on namespaced bound code: %v\n%s\nCode:\n%s", err, string(vetOut), nsRes.GoCode)
	}
	nsGoCmd := exec.Command("go", "run", ".")
	nsGoCmd.Dir = nsGoDir
	nsGoOutBytes, err := nsGoCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run failed on namespaced bound code: %v\n%s\nCode:\n%s", err, string(nsGoOutBytes), nsRes.GoCode)
	}
	nsGoOut := strings.TrimSpace(string(nsGoOutBytes))

	nsTSDir := filepath.Join(tmpDir, "ns_ts")
	if err := os.MkdirAll(nsTSDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nsTSPb := `export interface Node {
  $typeName: string;
  requiredMeta: number;
}

export interface Binding {
  $typeName: string;
  requiredMeta: number;
  id: string;
}
`
	if err := os.WriteFile(filepath.Join(nsTSDir, "pb.ts"), []byte(nsTSPb), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nsTSDir, "nslogic.ts"), []byte(nsRes.TSCode), 0o644); err != nil {
		t.Fatal(err)
	}
	nsTSMain := `import { graph } from "./nslogic.ts";
import type { Node, Binding } from "./pb.ts";

const node: Node = { $typeName: "Node", requiredMeta: 1 };
const binding: Binding = { $typeName: "Binding", requiredMeta: 7, id: "b-42" };
const summary = graph.build_summary(node, binding);
console.log(JSON.stringify({ binding_id: summary.binding_id, has_node: summary.has_node }));
`
	if err := os.WriteFile(filepath.Join(nsTSDir, "main.ts"), []byte(nsTSMain), 0o644); err != nil {
		t.Fatal(err)
	}
	nsNodeCmd := exec.Command("node", "main.ts")
	nsNodeCmd.Dir = nsTSDir
	nsTSOutBytes, err := nsNodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node run failed on namespaced bound TS code: %v\n%s\nCode:\n%s", err, string(nsTSOutBytes), nsRes.TSCode)
	}
	nsTSOut := strings.TrimSpace(string(nsTSOutBytes))

	nsWant := `{"binding_id":"b-42","has_node":true}`
	if nsPyOut != nsWant || nsGoOut != nsWant || nsTSOut != nsWant {
		t.Fatalf("namespaced bound parity mismatch (want %s):\n  py: %s\n  go: %s\n  ts: %s", nsWant, nsPyOut, nsGoOut, nsTSOut)
	}
}

func TestEndToEndParityTest7(t *testing.T) {
	res, err := transpiler.TranspileDir(filepath.Join("tests", "py", "test7"), "", "", transpiler.Options{
		GoPackage: "test7",
		EmitGo:    true,
		EmitTS:    true,
	})
	if err != nil {
		t.Fatalf("failed to transpile tests/py/test7: %v", err)
	}

	wantGoBytes, err := os.ReadFile(filepath.Join("tests", "out", "test7", "test7.go"))
	if err != nil {
		t.Fatalf("failed to read tests/out/test7/test7.go: %v", err)
	}
	if res.GoCode != string(wantGoBytes) {
		t.Errorf("tests/out/test7/test7.go is out of date with tests/py/test7:\n--- got ---\n%s\n--- want ---\n%s", res.GoCode, string(wantGoBytes))
	}

	wantTSBytes, err := os.ReadFile(filepath.Join("tests", "out", "test7", "test7.ts"))
	if err != nil {
		t.Fatalf("failed to read tests/out/test7/test7.ts: %v", err)
	}
	if res.TSCode != string(wantTSBytes) {
		t.Errorf("tests/out/test7/test7.ts is out of date with tests/py/test7:\n--- got ---\n%s\n--- want ---\n%s", res.TSCode, string(wantTSBytes))
	}

	// 1. Go execution directly against generated tests/out/test7 package + proto-like pb package
	strPtr := func(s string) *string { return &s }
	allAssets := map[string]*pb.Asset{
		"root": {Id: "root", Type: test7.AssetTypeA, ParentId: nil},
		"mid":  {Id: "mid", Type: test7.AssetTypeB, ParentId: strPtr("root")},
		"leaf": {Id: "leaf", Type: test7.AssetTypeC, ParentId: strPtr("mid")},
		"free": {Id: "free", Type: test7.AssetTypeB, ParentId: nil},
	}
	type checkJSON struct {
		AssetID    string  `json:"asset_id"`
		Bindable   bool    `json:"bindable"`
		AncestorID *string `json:"ancestor_id"`
	}
	goResults := []checkJSON{}
	for _, id := range []string{"root", "mid", "leaf", "free"} {
		r := test7.EvaluateAsset(allAssets[id], allAssets)
		goResults = append(goResults, checkJSON{
			AssetID:    r.AssetId,
			Bindable:   r.Bindable,
			AncestorID: r.AncestorId,
		})
	}
	goBytes, err := json.Marshal(goResults)
	if err != nil {
		t.Fatal(err)
	}
	goOut := string(goBytes)

	// 2. TypeScript execution directly against generated tests/out/test7/test7.ts + ./asset_pb.ts
	tsDir := t.TempDir()
	absOutDir, err := filepath.Abs(filepath.Join("tests", "out", "test7", "test7.ts"))
	if err != nil {
		t.Fatal(err)
	}
	tsMain := `import { evaluateAsset, asset_type_a, asset_type_b, asset_type_c } from "` + absOutDir + `";
import type { Asset } from "` + filepath.Join(filepath.Dir(absOutDir), "asset_pb.ts") + `";

const assets = new Map<string, Asset>([
  ["root", { id: "root", type: asset_type_a, parentId: null }],
  ["mid", { id: "mid", type: asset_type_b, parentId: "root" }],
  ["leaf", { id: "leaf", type: asset_type_c, parentId: "mid" }],
  ["free", { id: "free", type: asset_type_b, parentId: null }],
]);
const results = ["root", "mid", "leaf", "free"].map((id) => evaluateAsset(assets.get(id)!, assets));
console.log(JSON.stringify(results));
`
	if err := os.WriteFile(filepath.Join(tsDir, "main.ts"), []byte(tsMain), 0o644); err != nil {
		t.Fatal(err)
	}
	nodeCmd := exec.Command("node", "main.ts")
	nodeCmd.Dir = tsDir
	tsOutBytes, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node run failed on tests/out/test7/test7.ts: %v\n%s", err, string(tsOutBytes))
	}
	tsOut := strings.TrimSpace(string(tsOutBytes))

	// 3. Python execution directly against tests/py/test7/test7.py
	pyRunner := `import json, sys
sys.path.insert(0, "tests/py/test7")
import test7

def make(id, t, pid):
    a = test7.Asset()
    a.id = id
    a.type_ = t
    a.parent_id = pid
    return a

assets = {
    "root": make("root", test7.asset_type_a, None),
    "mid": make("mid", test7.asset_type_b, "root"),
    "leaf": make("leaf", test7.asset_type_c, "mid"),
    "free": make("free", test7.asset_type_b, None),
}
results = []
for id in ["root", "mid", "leaf", "free"]:
    r = test7.evaluateAsset(assets[id], assets)
    results.append({"asset_id": r.asset_id, "bindable": r.bindable, "ancestor_id": r.ancestor_id})
print(json.dumps(results))
`
	pyCmd := exec.Command("python3", "-c", pyRunner)
	pyOutBytes, err := pyCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python run failed on tests/py/test7/test7.py: %v\n%s", err, string(pyOutBytes))
	}
	pyOut := strings.TrimSpace(strings.ReplaceAll(string(pyOutBytes), ": ", ":"))
	pyOut = strings.ReplaceAll(pyOut, ", ", ",")

	want := `[{"asset_id":"root","bindable":true,"ancestor_id":null},{"asset_id":"mid","bindable":false,"ancestor_id":"root"},{"asset_id":"leaf","bindable":true,"ancestor_id":"root"},{"asset_id":"free","bindable":false,"ancestor_id":null}]`
	if goOut != want || tsOut != want || pyOut != want {
		t.Fatalf("test7 parity mismatch (want %s):\n  go: %s\n  ts: %s\n  py: %s", want, goOut, tsOut, pyOut)
	}
}
