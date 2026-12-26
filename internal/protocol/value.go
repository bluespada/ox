package protocol

// Value describes one JavaScript value that can cross the QuickJS boundary.
// It is a plain data tree so it serializes to JSON and can be shared by the
// tools schema, declaration rendering, and runtime validation.
//
// Only the fields that belong to Kind are meaningful: Items for array,
// Properties for object, and Values for map. Description, Enum, Default, and
// Format are metadata that do not change conversion.
type Value struct {
	// Kind selects the JavaScript value category. It must be registered in a
	// kind registry before the value validates.
	Kind Kind `json:"kind"`
	// Description documents the value for the model and declaration builder.
	Description string `json:"description,omitempty"`
	// Items is the element type of an array value.
	Items *Value `json:"items,omitempty"`
	// Properties lists the named members of an object value in declaration
	// order.
	Properties []Property `json:"properties,omitempty"`
	// Values is the value type of a map value.
	Values *Value `json:"values,omitempty"`
	// Enum restricts the value to the listed literal values.
	Enum []any `json:"enum,omitempty"`
	// Default is the value assumed when an optional property is omitted.
	Default any `json:"default,omitempty"`
	// Format names a string format such as "date-time" or "path".
	Format string `json:"format,omitempty"`
}

// Property is one named member of an object value or one tool parameter.
// Required distinguishes an omitted optional property from a present one; qjs
// converts both null and undefined to Go nil, so presence cannot be inferred
// from the value itself.
type Property struct {
	// Name is the member name. Tool parameters must be valid JavaScript
	// identifiers; object members may be any non-empty string.
	Name string `json:"name"`
	// Description documents the member for the model.
	Description string `json:"description,omitempty"`
	// Required reports that the member must be present in a valid call.
	Required bool `json:"required,omitempty"`
	// Value is the member's type.
	Value Value `json:"value"`
}
