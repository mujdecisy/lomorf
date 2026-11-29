export interface Asset {
  id: string;
  parent_id: string;
}

export interface PlantItem {
  id: string;
  parent_id: string;
}

export interface Task {
  id: string;
}

export interface Binding {
  asset_id: string;
  plant_item_id: string;
  task_id: string;
  binding_type: string;
}

export const binding_type_task_to_plant: string = "task-to-plant";
export const binding_type_asset_to_plant: string = "asset-to-plant";
export const binding_type_task_to_asset: string = "task-to-asset";
export const possible_binding_types: string[] = [binding_type_task_to_plant, binding_type_asset_to_plant, binding_type_task_to_asset];

export function queryGetAllTasksUnderPlantItem(all_assets: Asset[], all_plantitems: PlantItem[], all_tasks: Task[], all_bindings: Binding[], target_plant_item_id: string): Task[] {
  if (target_plant_item_id === "") {
    return [];
  }
  let plant_children: Map<string, string[]> = new Map<string, string[]>();
  for (const plant_item of all_plantitems) {
    if (plant_item.parent_id !== "") {
      _dictSetDefault(plant_children, plant_item.parent_id, []).push(plant_item.id);
    }
  }
  let asset_children: Map<string, string[]> = new Map<string, string[]>();
  for (const asset of all_assets) {
    if (asset.parent_id !== "") {
      _dictSetDefault(asset_children, asset.parent_id, []).push(asset.id);
    }
  }
  let plant_to_tasks: Map<string, string[]> = new Map<string, string[]>();
  let plant_to_assets: Map<string, string[]> = new Map<string, string[]>();
  let asset_to_tasks: Map<string, string[]> = new Map<string, string[]>();
  for (const binding of all_bindings) {
    if ((binding.binding_type === binding_type_task_to_plant)) {
      if ((binding.plant_item_id !== "" && binding.task_id !== "")) {
        _dictSetDefault(plant_to_tasks, binding.plant_item_id, []).push(binding.task_id);
      }
    } else if ((binding.binding_type === binding_type_asset_to_plant)) {
      if ((binding.plant_item_id !== "" && binding.asset_id !== "")) {
        _dictSetDefault(plant_to_assets, binding.plant_item_id, []).push(binding.asset_id);
      }
    } else if ((binding.binding_type === binding_type_task_to_asset)) {
      if ((binding.asset_id !== "" && binding.task_id !== "")) {
        _dictSetDefault(asset_to_tasks, binding.asset_id, []).push(binding.task_id);
      }
    }
  }
  let relevant_plant_ids: Set<string> = new Set<string>([target_plant_item_id]);
  let plant_stack: string[] = [target_plant_item_id];
  while (plant_stack.length > 0) {
    let current_plant_id: string = plant_stack.pop()!;
    for (const child_plant_id of (plant_children.get(current_plant_id) ?? [])) {
      if (!relevant_plant_ids.has(child_plant_id)) {
        relevant_plant_ids.add(child_plant_id);
        plant_stack.push(child_plant_id);
      }
    }
  }
  let matching_task_ids: Set<string> = new Set<string>();
  let relevant_asset_ids: Set<string> = new Set<string>();
  let asset_stack: string[] = [];
  for (const plant_id of relevant_plant_ids) {
    for (const _item1 of (plant_to_tasks.get(plant_id) ?? [])) {
      matching_task_ids.add(_item1);
    }
    for (const asset_id of (plant_to_assets.get(plant_id) ?? [])) {
      if (!relevant_asset_ids.has(asset_id)) {
        relevant_asset_ids.add(asset_id);
        asset_stack.push(asset_id);
      }
    }
  }
  while (asset_stack.length > 0) {
    let current_asset_id: string = asset_stack.pop()!;
    for (const child_asset_id of (asset_children.get(current_asset_id) ?? [])) {
      if (!relevant_asset_ids.has(child_asset_id)) {
        relevant_asset_ids.add(child_asset_id);
        asset_stack.push(child_asset_id);
      }
    }
  }
  for (const asset_id of relevant_asset_ids) {
    for (const _item2 of (asset_to_tasks.get(asset_id) ?? [])) {
      matching_task_ids.add(_item2);
    }
  }
  let result: Task[] = [];
  let seen_task_ids: Set<string> = new Set<string>();
  for (const task of all_tasks) {
    if ((matching_task_ids.has(task.id) && !seen_task_ids.has(task.id))) {
      seen_task_ids.add(task.id);
      result.push(task);
    }
  }
  return result;
}

function _dictSetDefault<K, V>(map: Map<K, V>, key: K, defaultValue: V): V {
  let existing = map.get(key);
  if (existing === undefined) {
    existing = defaultValue;
    map.set(key, existing);
  }
  return existing;
}
