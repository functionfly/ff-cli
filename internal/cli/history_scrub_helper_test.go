package cli

import "os"

// readFileForTest reads a file for assertions. It is a thin wrapper so
// the test does not need to import os in every file.
func readFileForTest(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
