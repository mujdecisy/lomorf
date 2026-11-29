from models import Equipment as Equip, WorkOrder, STATUS_OPEN, ESCALATION_THRESHOLD

def is_actionable(order: WorkOrder) -> bool:
    return order.status == STATUS_OPEN

def compute_priority_score(order: WorkOrder, eq: Equip, depth: int) -> int:
    base: int = order.severity * 10 + eq.criticality * 5
    bonus: int = depth * 4
    return base + bonus

def should_escalate(score: int) -> bool:
    return score >= ESCALATION_THRESHOLD
