package checker

import "fmt"

type TypeKind int

const (
	KindUnknown TypeKind = iota
	KindStr
	KindInt
	KindFloat
	KindComplex
	KindBool
	KindNone
	KindList
	KindSet
	KindDict
	KindTuple
	KindClass
	KindOptional
)

type Type struct {
	Kind      TypeKind
	Namespace string  // subfolder namespace for KindClass (empty for root)
	Name      string  // canonical short name for KindClass
	TSName    string  // optional local/qualified TS name override
	ElemType  *Type   // for KindList, KindSet, KindOptional
	ElemTypes []*Type // for KindTuple
	KeyType   *Type   // for KindDict
	ValueType *Type   // for KindDict
}

var (
	TypeUnknown = &Type{Kind: KindUnknown}
	TypeStr     = &Type{Kind: KindStr}
	TypeInt     = &Type{Kind: KindInt}
	TypeFloat   = &Type{Kind: KindFloat}
	TypeComplex = &Type{Kind: KindComplex}
	TypeBool    = &Type{Kind: KindBool}
	TypeNone    = &Type{Kind: KindNone}
)

func ListOf(elem *Type) *Type {
	return &Type{Kind: KindList, ElemType: elem}
}

func SetOf(elem *Type) *Type {
	return &Type{Kind: KindSet, ElemType: elem}
}

func DictOf(key, val *Type) *Type {
	return &Type{Kind: KindDict, KeyType: key, ValueType: val}
}

func ClassType(name string) *Type {
	return &Type{Kind: KindClass, Name: name}
}

func NamespacedClassType(namespace, name string) *Type {
	return &Type{Kind: KindClass, Namespace: namespace, Name: name}
}

func QualifiedClassType(canonicalName, tsName string) *Type {
	return &Type{Kind: KindClass, Name: canonicalName, TSName: tsName}
}

func OptionalOf(elem *Type) *Type {
	return &Type{Kind: KindOptional, ElemType: elem}
}

func TupleOf(elems ...*Type) *Type {
	return &Type{Kind: KindTuple, ElemTypes: elems}
}

func (t *Type) String() string {
	if t == nil {
		return "<nil>"
	}
	switch t.Kind {
	case KindUnknown:
		return "<unknown>"
	case KindStr:
		return "str"
	case KindInt:
		return "int"
	case KindFloat:
		return "float"
	case KindComplex:
		return "complex"
	case KindBool:
		return "bool"
	case KindNone:
		return "None"
	case KindList:
		return fmt.Sprintf("list[%s]", t.ElemType.String())
	case KindSet:
		return fmt.Sprintf("set[%s]", t.ElemType.String())
	case KindDict:
		return fmt.Sprintf("dict[%s, %s]", t.KeyType.String(), t.ValueType.String())
	case KindTuple:
		out := "tuple["
		for i, et := range t.ElemTypes {
			if i > 0 {
				out += ", "
			}
			out += et.String()
		}
		return out + "]"
	case KindClass:
		if t.Namespace != "" {
			return t.Namespace + "." + t.Name
		}
		return t.Name
	case KindOptional:
		return fmt.Sprintf("%s | None", t.ElemType.String())
	default:
		return "<invalid>"
	}
}

func (t *Type) Equals(other *Type) bool {
	if t == nil || other == nil {
		return false
	}
	if t.Kind != other.Kind {
		return false
	}
	switch t.Kind {
	case KindClass:
		return t.Namespace == other.Namespace && t.Name == other.Name
	case KindList, KindSet, KindOptional:
		return t.ElemType.Equals(other.ElemType)
	case KindDict:
		return t.KeyType.Equals(other.KeyType) && t.ValueType.Equals(other.ValueType)
	case KindTuple:
		if len(t.ElemTypes) != len(other.ElemTypes) {
			return false
		}
		for i := range t.ElemTypes {
			if !t.ElemTypes[i].Equals(other.ElemTypes[i]) {
				return false
			}
		}
		return true
	default:
		return true
	}
}

func (t *Type) AssignableTo(target *Type) bool {
	if t == nil || target == nil {
		return false
	}
	if t.Kind == KindUnknown || target.Kind == KindUnknown {
		return true
	}
	if t.Equals(target) {
		return true
	}
	if target.Kind == KindOptional {
		if t.Kind == KindNone {
			return true
		}
		if t.Equals(target.ElemType) {
			return true
		}
	}
	return false
}

func (t *Type) IsHashable() bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case KindStr, KindInt, KindFloat, KindBool:
		return true
	default:
		return false
	}
}

func (t *Type) IsNumeric() bool {
	if t == nil {
		return false
	}
	return t.Kind == KindInt || t.Kind == KindFloat
}

func (t *Type) IsNumberOrComplex() bool {
	if t == nil {
		return false
	}
	return t.Kind == KindInt || t.Kind == KindFloat || t.Kind == KindComplex
}

func (t *Type) IsOrdered() bool {
	if t == nil {
		return false
	}
	return t.Kind == KindInt || t.Kind == KindFloat || t.Kind == KindStr
}

func (t *Type) IsTruthyCompatible() bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case KindBool, KindStr, KindInt, KindFloat, KindList, KindSet, KindDict, KindOptional:
		return true
	default:
		return false
	}
}
