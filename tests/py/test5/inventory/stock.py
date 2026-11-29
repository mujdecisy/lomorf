class Item:
    id: str
    quantity: int

MIN_STOCK: int = 5

def validate(item: Item) -> bool:
    return bool(item.id) and item.quantity >= 0

def needs_restock(item: Item) -> bool:
    return item.quantity < MIN_STOCK
