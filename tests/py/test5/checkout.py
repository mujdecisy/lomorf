import billing
import inventory

def process_order(sku: str, price: int, qty: int) -> tuple[int, bool]:
    b_item: billing.Item = billing.Item()
    b_item.id = sku
    b_item.price = price

    inv_item: inventory.Item = inventory.Item()
    inv_item.id = sku
    inv_item.quantity = qty

    if not billing.validate(b_item) or not inventory.validate(inv_item):
        return 0, False

    if inv_item.quantity == 0:
        return 0, True

    inv_item.quantity -= 1
    total: int = billing.total_with_tax(b_item)
    restock: bool = inventory.needs_restock(inv_item)
    return total, restock
