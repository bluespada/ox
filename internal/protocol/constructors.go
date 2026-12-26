package protocol

// Null returns the JavaScript null value type.
func Null() Value { return Value{Kind: KindNull} }

// Boolean returns the JavaScript boolean value type.
func Boolean() Value { return Value{Kind: KindBoolean} }

// Number returns the JavaScript number value type.
func Number() Value { return Value{Kind: KindNumber} }

// Integer returns a JavaScript number restricted to integers. JavaScript
// numbers are float64, so integers stay exact only within ±2^53.
func Integer() Value { return Value{Kind: KindInteger} }

// String returns the JavaScript string value type.
func String() Value { return Value{Kind: KindString} }

// Any returns the untyped JavaScript value type.
func Any() Value { return Value{Kind: KindAny} }

// Array returns an array value type whose elements have the given type.
func Array(items Value) Value {
	return Value{Kind: KindArray, Items: &items}
}

// Object returns an object value type with the given properties.
func Object(properties ...Property) Value {
	if properties == nil {
		properties = []Property{}
	}
	return Value{Kind: KindObject, Properties: properties}
}

// Map returns an object value type with arbitrary string keys and the given
// value type.
func Map(values Value) Value {
	return Value{Kind: KindMap, Values: &values}
}

// Date returns the JavaScript Date value type, time.Time on the Go side.
func Date() Value { return Value{Kind: KindDate} }

// Bytes returns the ArrayBuffer value type, []byte on the Go side.
func Bytes() Value { return Value{Kind: KindBytes} }

// BigInt returns the JavaScript BigInt value type, *big.Int on the Go side.
func BigInt() Value { return Value{Kind: KindBigInt} }

// Function returns the JavaScript function value type.
func Function() Value { return Value{Kind: KindFunction} }

// Required returns a required property.
func Required(name, description string, value Value) Property {
	return Property{Name: name, Description: description, Required: true, Value: value}
}

// Optional returns an optional property.
func Optional(name, description string, value Value) Property {
	return Property{Name: name, Description: description, Value: value}
}
