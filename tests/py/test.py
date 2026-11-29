class Asset:
    id: str
    parent_id: str

class PlantItem:
    id: str
    parent_id: str

class Task:
    id: str

class Binding:
    asset_id: str
    plant_item_id: str
    task_id: str
    binding_type: str

binding_type_task_to_plant: str = "task-to-plant"
binding_type_asset_to_plant: str = "asset-to-plant"
binding_type_task_to_asset: str = "task-to-asset"

possible_binding_types: list[str] = [
    binding_type_task_to_plant,
    binding_type_asset_to_plant,
    binding_type_task_to_asset,
]

def queryGetAllTasksUnderPlantItem(all_assets: list[Asset], all_plantitems: list[PlantItem], all_tasks: list[Task], all_bindings: list[Binding], target_plant_item_id: str) -> list[Task]:
    if not target_plant_item_id:
        return []

    # Build parent -> children adjacency maps for hierarchical traversal
    plant_children: dict[str, list[str]] = {}
    for plant_item in all_plantitems:
        if plant_item.parent_id:
            plant_children.setdefault(plant_item.parent_id, []).append(plant_item.id)

    asset_children: dict[str, list[str]] = {}
    for asset in all_assets:
        if asset.parent_id:
            asset_children.setdefault(asset.parent_id, []).append(asset.id)

    # Index bindings by type for O(1) lookup
    plant_to_tasks: dict[str, list[str]] = {}
    plant_to_assets: dict[str, list[str]] = {}
    asset_to_tasks: dict[str, list[str]] = {}

    for binding in all_bindings:
        if binding.binding_type == binding_type_task_to_plant:
            if binding.plant_item_id and binding.task_id:
                plant_to_tasks.setdefault(binding.plant_item_id, []).append(binding.task_id)
        elif binding.binding_type == binding_type_asset_to_plant:
            if binding.plant_item_id and binding.asset_id:
                plant_to_assets.setdefault(binding.plant_item_id, []).append(binding.asset_id)
        elif binding.binding_type == binding_type_task_to_asset:
            if binding.asset_id and binding.task_id:
                asset_to_tasks.setdefault(binding.asset_id, []).append(binding.task_id)

    # 1. Collect target plant item and all descendant plant items (iterative DFS handles cycles & deep trees)
    relevant_plant_ids: set[str] = {target_plant_item_id}
    plant_stack: list[str] = [target_plant_item_id]
    while plant_stack:
        current_plant_id: str = plant_stack.pop()
        for child_plant_id in plant_children.get(current_plant_id, ()):
            if child_plant_id not in relevant_plant_ids:
                relevant_plant_ids.add(child_plant_id)
                plant_stack.append(child_plant_id)

    # 2. Collect tasks directly bound to any relevant plant item, and root assets bound to them
    matching_task_ids: set[str] = set()
    relevant_asset_ids: set[str] = set()
    asset_stack: list[str] = []

    for plant_id in relevant_plant_ids:
        matching_task_ids.update(plant_to_tasks.get(plant_id, ()))
        for asset_id in plant_to_assets.get(plant_id, ()):
            if asset_id not in relevant_asset_ids:
                relevant_asset_ids.add(asset_id)
                asset_stack.append(asset_id)

    # 3. Expand to all descendant assets of the bound assets
    while asset_stack:
        current_asset_id: str = asset_stack.pop()
        for child_asset_id in asset_children.get(current_asset_id, ()):
            if child_asset_id not in relevant_asset_ids:
                relevant_asset_ids.add(child_asset_id)
                asset_stack.append(child_asset_id)

    # 4. Collect tasks bound to any relevant asset
    for asset_id in relevant_asset_ids:
        matching_task_ids.update(asset_to_tasks.get(asset_id, ()))

    # 5. Return matching Task objects (deduplicated, preserving input order)
    result: list[Task] = []
    seen_task_ids: set[str] = set()
    for task in all_tasks:
        if task.id in matching_task_ids and task.id not in seen_task_ids:
            seen_task_ids.add(task.id)
            result.append(task)

    return result
