from models import Equipment, WorkOrder, PrioritizedOrder
from graph import build_equipment_map, collect_subtree_ids, count_ancestors
import rules

def plan_zone_work_orders(
    root_equipment_id: str,
    all_equipment: list[Equipment],
    all_orders: list[WorkOrder],
) -> list[PrioritizedOrder]:
    eq_map: dict[str, Equipment] = build_equipment_map(all_equipment)
    if root_equipment_id not in eq_map:
        return []

    subtree_ids: set[str] = collect_subtree_ids(root_equipment_id, all_equipment)
    planned: list[PrioritizedOrder] = []

    for order in all_orders:
        if not rules.is_actionable(order):
            continue
        if order.equipment_id not in subtree_ids:
            continue
        if order.equipment_id not in eq_map:
            continue

        eq: Equipment = eq_map[order.equipment_id]
        depth: int = count_ancestors(eq.id, eq_map)
        score: int = rules.compute_priority_score(order, eq, depth)
        escalated: bool = rules.should_escalate(score)
        item: PrioritizedOrder = PrioritizedOrder()
        item.order_id = order.id
        item.equipment_id = order.equipment_id
        item.score = score
        item.escalated = escalated
        planned.append(item)

    return planned
