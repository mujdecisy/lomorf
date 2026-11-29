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