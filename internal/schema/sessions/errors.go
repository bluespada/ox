package sessions

import "fmt"

const (
	msgTrailingJSON           = "trailing JSON data"
	msgDocumentContentVersion = "document content version must be positive"
	msgDocumentBaseMissing    = "document base is missing value"
	msgDocumentBaseNotObject  = "document base value is not an object"
	msgDocumentDeltaOps       = "document delta is missing ops"
	msgUnknownContentKind     = "unknown document content kind %q"
)

func contentError(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}
