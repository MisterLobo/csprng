package models

import "reflect"

// typeNameOf returns the underlying struct name for a model pointer,
// e.g. reflect.TypeOf((*Booking)(nil)) -> "Booking".
func typeNameOf(model any) string {
	t := reflect.TypeOf(model)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t.Name()
}

// indirectTypeOf returns the reflect.Type underlying a model pointer,
// suitable for Bun's db.Table() lookup which expects the pointer type
// rather than the struct type.
func indirectTypeOf(model any) reflect.Type {
	t := reflect.TypeOf(model)
	if t.Kind() != reflect.Ptr {
		return reflect.PointerTo(t)
	}
	return t
}

// hasFieldNamed walks every field in the model (including embedded
// fields) and returns true if any field's Go name matches the given
// identifier. It is intentionally case-sensitive — `TenantID` and
// `tenant_id` are different identifiers; the bun tag governs the SQL
// name, but a Go field called `TenantID` would map to `tenant_id` by
// default and that is exactly the structural property we want to keep
// out.
func hasFieldNamed(model any, name string) bool {
	t := reflect.TypeOf(model)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Name == name {
			return true
		}
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			if hasFieldNamed(reflect.New(f.Type).Interface(), name) {
				return true
			}
		}
	}
	return false
}
