package test2

type Asset struct {
	Id       string
	Type     string
	ParentId *string
}

const AssetTypeA string = "a"
const AssetTypeB string = "b"
const AssetTypeC string = "c"

func IsAssetBindable(asset Asset) bool {
	if (asset.Type == AssetTypeA) || (asset.Type == AssetTypeC) {
		return true
	}
	return false
}

func FindBindableAncestor(asset Asset, allAssets map[string]Asset) *Asset {
	if asset.ParentId == nil {
		return nil
	}
	parent := allAssets[*asset.ParentId]
	if IsAssetBindable(parent) {
		return _ptr(parent)
	}
	return FindBindableAncestor(parent, allAssets)
}

func _ptr[T any](v T) *T {
	return &v
}
