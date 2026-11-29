from models import Equipment

def build_equipment_map(all_equipment: list[Equipment]) -> dict[str, Equipment]:
    eq_map: dict[str, Equipment] = {}
    for eq in all_equipment:
        eq_map[eq.id] = eq
    return eq_map

def collect_subtree_ids(root_id: str, all_equipment: list[Equipment]) -> set[str]:
    if not root_id:
        return set()

    children: dict[str, list[str]] = {}
    for eq in all_equipment:
        if eq.parent_id is not None:
            children.setdefault(eq.parent_id, []).append(eq.id)

    visited: set[str] = {root_id}
    stack: list[str] = [root_id]
    while stack:
        current: str = stack.pop()
        for child_id in children.get(current, ()):
            if child_id not in visited:
                visited.add(child_id)
                stack.append(child_id)
    return visited

def count_ancestors(eq_id: str, eq_map: dict[str, Equipment]) -> int:
    depth: int = 0
    seen: set[str] = {eq_id}
    current_id: str = eq_id
    while current_id in eq_map:
        cur: Equipment = eq_map[current_id]
        if cur.parent_id is None:
            break
        if cur.parent_id in seen:
            break
        seen.add(cur.parent_id)
        depth += 1
        current_id = cur.parent_id
    return depth
