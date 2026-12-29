package protocol

import (
	"reflect"
	"strings"
	"sync"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
)

// For validated, unambiguous objects avoid copying the frame into a map of
// RawMessages and then building another copy of the same object. Unusual
// shapes still use exactFields, including duplicates, aliases and extensions.
// No borrowed Result or key from an input is retained in this cache.
type fieldShape struct {
	bit  uint64
	kind reflect.Type
}

var shapes sync.Map // reflect.Type -> map[string]fieldShape
var rawType = reflect.TypeOf(json.RawMessage{})

func fieldsFor(t reflect.Type) map[string]fieldShape {
	if fields, ok := shapes.Load(t); ok {
		return fields.(map[string]fieldShape)
	}
	fields := make(map[string]fieldShape, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			fields[name] = fieldShape{1 << i, f.Type}
		}
	}
	shapes.Store(t, fields)
	return fields
}

func directValue(value ojson.Result, t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == rawType || value.Type == ojson.Null {
		return true
	}
	switch t.Kind() {
	case reflect.Struct:
		if !value.IsObject() || t.NumField() > 64 {
			return false
		}
		fields := fieldsFor(t)
		var seen uint64
		ok := true
		value.ForEach(func(key, child ojson.Result) bool {
			field, known := fields[key.Str]
			ok = known && field.bit&seen == 0 && directValue(child, field.kind)
			seen |= field.bit
			return ok
		})
		return ok
	case reflect.Array, reflect.Slice:
		if !value.IsArray() {
			return false
		}
		ok := true
		value.ForEach(func(_, child ojson.Result) bool {
			ok = directValue(child, t.Elem())
			return ok
		})
		return ok
	default:
		return true
	}
}

func directObject(raw []byte, t reflect.Type) bool {
	// ojson inspects already validated input only. The final typed decoder
	// still owns all returned strings, blobs and RawMessages.
	root := ojson.GetBytesNoCopy(raw, "@this")
	return root.IsObject() && directValue(root, t)
}
