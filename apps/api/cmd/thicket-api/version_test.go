package main

import (
	"os"
	"strings"
	"testing"
)

// Released images must report their tag: the Dockerfile stamps main.version
// from the VERSION build argument and the release workflow passes it.
func TestReleaseBuildSetsVersion(t *testing.T) {
	for path, want := range map[string][]string{
		"../../Dockerfile":                           {"ARG VERSION=dev", "-X main.version=${VERSION}"},
		"../../../../.github/workflows/release.yaml": {"VERSION=${{ steps.meta.outputs.version }}"},
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(data), w) {
				t.Errorf("%s lacks %q", path, w)
			}
		}
	}
}
