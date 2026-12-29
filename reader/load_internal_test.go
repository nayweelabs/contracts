package reader

import (
	"errors"
	"io/fs"
	"testing"

	"go.naywee.com/contracts/v2"
)

// Load compiles each schema file's root, as the main compiler does, so the reader holds every schema a root needs; a fragment root needs no case of its own, as compiling a part compiles its whole file.
func TestLoadCompilesWhatTheMainCompilerCompiles(t *testing.T) {
	var files []string
	for _, pattern := range []string{"*/*/*.schema.json", "*/config/*/*.schema.json"} {
		found, err := fs.Glob(contracts.FS, pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	if len(files) == 0 {
		t.Fatal("no schemas")
	}
	for _, file := range files {
		var invalid *contracts.Invalid
		if err := contracts.Validate(file, []byte(`{}`)); err != nil && !errors.As(err, &invalid) {
			t.Errorf("%s: the main compiler: %v", file, err)
			continue
		}
		s, err := Load(file)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		if _, err := s.compile(s.root); err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
}
