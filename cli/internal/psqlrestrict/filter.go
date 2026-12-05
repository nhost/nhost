package psqlrestrict

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func Strip(contents []byte) []byte {
	filtered := make([]byte, 0, len(contents))
	for len(contents) > 0 {
		lineEnd := bytes.IndexByte(contents, '\n')

		var line []byte
		if lineEnd == -1 {
			line, contents = contents, nil
		} else {
			line, contents = contents[:lineEnd+1], contents[lineEnd+1:]
		}

		command := bytes.TrimSuffix(line, []byte("\n"))
		command = bytes.TrimSuffix(command, []byte("\r"))
		if bytes.HasPrefix(command, []byte(`\restrict `)) ||
			bytes.HasPrefix(command, []byte(`\unrestrict `)) {
			continue
		}

		filtered = append(filtered, line...)
	}

	return filtered
}

func FilterSQLFiles(root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".sql" {
			return nil
		}

		contents, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read SQL file %q: %w", path, err)
		}

		filtered := Strip(contents)
		if bytes.Equal(contents, filtered) {
			return nil
		}

		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("stat SQL file %q: %w", path, err)
		}
		if err := os.WriteFile(path, filtered, info.Mode().Perm()); err != nil {
			return fmt.Errorf("write filtered SQL file %q: %w", path, err)
		}

		return nil
	})
}
