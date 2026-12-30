package sessions

import (
	"path/filepath"
)

// testLogName is the file name the JSONL storage tests open inside a temp dir.
const testLogName = "main.jsonl"

// openTestJSONL opens dir/testLogName for a storage test.
func openTestJSONL(dir string, opts JSONLOptions) (*JSONLStorage, error) {
	return OpenJSONL(filepath.Join(dir, testLogName), opts)
}
