export interface Asset {
  id: string;
  type_: string;
  parent_id: string | null;
}

export const asset_type_a: string = "a";
export const asset_type_b: string = "b";
export const asset_type_c: string = "c";

export function isAssetBindable(asset: Asset): boolean {
  if (((asset.type_ === asset_type_a) || (asset.type_ === asset_type_c))) {
    return true;
  }
  return false;
}

export function findBindableAncestor(asset: Asset, all_assets: Map<string, Asset>): Asset | null {
  if ((asset.parent_id === null)) {
    return null;
  }
  let parent: Asset = all_assets.get(asset.parent_id)!;
  if (isAssetBindable(parent)) {
    return parent;
  }
  return findBindableAncestor(parent, all_assets);
}
