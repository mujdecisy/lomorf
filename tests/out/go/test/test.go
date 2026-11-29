package test

type Asset struct {
	Id       string
	ParentId string
}

type PlantItem struct {
	Id       string
	ParentId string
}

type Task struct {
	Id string
}

type Binding struct {
	AssetId     string
	PlantItemId string
	TaskId      string
	BindingType string
}

const BindingTypeTaskToPlant string = "task-to-plant"
const BindingTypeAssetToPlant string = "asset-to-plant"
const BindingTypeTaskToAsset string = "task-to-asset"

var PossibleBindingTypes = []string{BindingTypeTaskToPlant, BindingTypeAssetToPlant, BindingTypeTaskToAsset}

func QueryGetAllTasksUnderPlantItem(allAssets []Asset, allPlantitems []PlantItem, allTasks []Task, allBindings []Binding, targetPlantItemId string) []Task {
	if targetPlantItemId == "" {
		return []Task{}
	}
	plantChildren := make(map[string][]string)
	for _, plantItem := range allPlantitems {
		if plantItem.ParentId != "" {
			plantChildren[plantItem.ParentId] = append(plantChildren[plantItem.ParentId], plantItem.Id)
		}
	}
	assetChildren := make(map[string][]string)
	for _, asset := range allAssets {
		if asset.ParentId != "" {
			assetChildren[asset.ParentId] = append(assetChildren[asset.ParentId], asset.Id)
		}
	}
	plantToTasks := make(map[string][]string)
	plantToAssets := make(map[string][]string)
	assetToTasks := make(map[string][]string)
	for _, binding := range allBindings {
		if binding.BindingType == BindingTypeTaskToPlant {
			if binding.PlantItemId != "" && binding.TaskId != "" {
				plantToTasks[binding.PlantItemId] = append(plantToTasks[binding.PlantItemId], binding.TaskId)
			}
		} else if binding.BindingType == BindingTypeAssetToPlant {
			if binding.PlantItemId != "" && binding.AssetId != "" {
				plantToAssets[binding.PlantItemId] = append(plantToAssets[binding.PlantItemId], binding.AssetId)
			}
		} else if binding.BindingType == BindingTypeTaskToAsset {
			if binding.AssetId != "" && binding.TaskId != "" {
				assetToTasks[binding.AssetId] = append(assetToTasks[binding.AssetId], binding.TaskId)
			}
		}
	}
	relevantPlantIds := map[string]struct{}{targetPlantItemId: {}}
	plantStack := []string{targetPlantItemId}
	for len(plantStack) > 0 {
		currentPlantId := _slicePop(&plantStack)
		for _, childPlantId := range plantChildren[currentPlantId] {
			if !_setHas(relevantPlantIds, childPlantId) {
				relevantPlantIds[childPlantId] = struct{}{}
				plantStack = append(plantStack, childPlantId)
			}
		}
	}
	matchingTaskIds := make(map[string]struct{})
	relevantAssetIds := make(map[string]struct{})
	assetStack := []string{}
	for plantId := range relevantPlantIds {
		for _, _item1 := range plantToTasks[plantId] {
			matchingTaskIds[_item1] = struct{}{}
		}
		for _, assetId := range plantToAssets[plantId] {
			if !_setHas(relevantAssetIds, assetId) {
				relevantAssetIds[assetId] = struct{}{}
				assetStack = append(assetStack, assetId)
			}
		}
	}
	for len(assetStack) > 0 {
		currentAssetId := _slicePop(&assetStack)
		for _, childAssetId := range assetChildren[currentAssetId] {
			if !_setHas(relevantAssetIds, childAssetId) {
				relevantAssetIds[childAssetId] = struct{}{}
				assetStack = append(assetStack, childAssetId)
			}
		}
	}
	for assetId := range relevantAssetIds {
		for _, _item2 := range assetToTasks[assetId] {
			matchingTaskIds[_item2] = struct{}{}
		}
	}
	result := []Task{}
	seenTaskIds := make(map[string]struct{})
	for _, task := range allTasks {
		if _setHas(matchingTaskIds, task.Id) && !_setHas(seenTaskIds, task.Id) {
			seenTaskIds[task.Id] = struct{}{}
			result = append(result, task)
		}
	}
	return result
}

func _setHas[T comparable](s map[T]struct{}, v T) bool {
	_, ok := s[v]
	return ok
}

func _slicePop[T any](s *[]T) T {
	last := (*s)[len(*s)-1]
	*s = (*s)[:len(*s)-1]
	return last
}
