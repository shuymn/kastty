package editor

import (
	"fmt"
	"os"
	"strings"
)

func Resolve(getenv func(string) string) (string, bool) {
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v, true
		}
	}
	return "", false
}

func Argv(command, path string) []string {
	return []string{"/bin/sh", "-c", command + ` "$@"`, "kastty-editor", path}
}

func WriteTemp(dir, content string) (string, error) {
	f, err := os.CreateTemp(dir, "kastty-editor-*.txt")
	if err != nil {
		return "", fmt.Errorf("create editor file: %w", err)
	}
	_, err = f.WriteString(content)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("write editor file: %w", err)
	}
	return f.Name(), nil
}
