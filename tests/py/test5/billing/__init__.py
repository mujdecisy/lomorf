class Item:
    id: str
    price: int

TAX_RATE: int = 20

def validate(item: Item) -> bool:
    return bool(item.id) and item.price > 0

def total_with_tax(item: Item) -> int:
    tax: int = (item.price * TAX_RATE) // 100
    return item.price + tax
