package pb

import "sync"

// Asset simulates a protoc-gen-go generated struct (non-copyable mutex + uncomparable slice).
type Asset struct {
	mu            sync.Mutex
	unknownFields []byte
	Id            string
	Type          string
	ParentId      *string
}
