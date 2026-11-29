class Equipment:
    id: str
    zone_id: str
    parent_id: str | None
    criticality: int

class WorkOrder:
    id: str
    equipment_id: str
    severity: int
    status: str

class PrioritizedOrder:
    order_id: str
    equipment_id: str
    score: int
    escalated: bool

STATUS_OPEN: str = "open"
STATUS_DONE: str = "done"
ESCALATION_THRESHOLD: int = 80
