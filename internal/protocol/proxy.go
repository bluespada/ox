package protocol

// ProxyValue marks a Go value that crosses the QuickJS boundary as an opaque
// pass-through proxy (qjs.Context.NewProxyValue) instead of being converted
// into a JavaScript object.
//
// JavaScript can hold the wrapper and pass it back to Go unchanged, but it
// cannot read fields or call methods through it. Use it for values that direct
// conversion rejects or must not expose, such as unsafe.Pointer, open handles,
// or large structs kept by reference.
type ProxyValue struct {
	// Value is the Go value stored in the runtime registry behind the proxy.
	Value any
}

// Proxy returns the proxy value kind.
func Proxy() Value { return Value{Kind: KindProxy} }
