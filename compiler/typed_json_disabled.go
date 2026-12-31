//go:build !nutria_experimental_typed_json

package compiler

const typedJSONEnabled = false

type typedJSONSerialProofs struct{}

func (*typedJSONSerialProofs) markTypedJSONSerial(uintptr)  {}
func (*typedJSONSerialProofs) typedJSONSerial(uintptr) bool { return false }

type inputFailure struct{ code, message string }

func registerTypedJSON(mod *module) *module         { return mod }
func registerTypedJSONResult(mod *module) *module   { return mod }
func typedJSONType(any) string                      { return "" }
func typedJSONRetain(*replStateMeter, any)          {}
func typedJSONFailureHasDetails(*inputFailure) bool { return false }
func typedJSONNative(string) bool                   { return false }

const typedJSONDocs = ""
const typedResultDocs = ""
