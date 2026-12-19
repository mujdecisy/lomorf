# lomorf:bind go="*github.com/mujdecisy/lomorf/tests/out/test7/pb:Asset" ts="./asset_pb.ts:Asset"
class Asset:
    id: str
    type_: str  # lomorf:bind go="Type" ts="type"
    parent_id: str | None  # lomorf:bind ts="parentId"

class BindCheck:
    asset_id: str
    bindable: bool
    ancestor_id: str | None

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

def evaluateAsset(asset: Asset, all_assets: dict[str, Asset]) -> BindCheck:
    res: BindCheck = BindCheck()
    res.asset_id = asset.id
    res.bindable = isAssetBindable(asset)
    anc: Asset | None = findBindableAncestor(asset, all_assets)
    if anc is None:
        res.ancestor_id = None
    else:
        res.ancestor_id = anc.id
    return res
