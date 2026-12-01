package protocolfs

import (
	"errors"
	"os"
	"testing"
)

func TestNormalizeVirtualPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "space root", input: "space-a", want: "/space-a"},
		{name: "nested path", input: "/space-a/folder/file.txt", want: "/space-a/folder/file.txt"},
		{name: "windows separators", input: `\\space-a\\folder\\file.txt`, want: "/space-a/folder/file.txt"},
		{name: "clean traversal", input: "space-a/../space-b", want: "/space-b"},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := NormalizePath(tt.input)
			if got != tt.want {
				t.Fatalf("NormalizePath(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestSplitVirtualPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		input       string
		wantSpace   string
		wantRelPath string
		wantErr     error
	}{
		{name: "space root", input: "/space-a", wantSpace: "space-a", wantRelPath: ""},
		{name: "space child", input: "/space-a/folder/file.txt", wantSpace: "space-a", wantRelPath: "folder/file.txt"},
		{name: "reject slash root", input: "/", wantErr: os.ErrPermission},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spaceName, relPath, err := SplitPath(tt.input)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("SplitPath(%q) error = %v, want %v", tt.input, err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("SplitPath(%q) unexpected error: %v", tt.input, err)
			}
			if spaceName != tt.wantSpace || relPath != tt.wantRelPath {
				t.Fatalf("SplitPath(%q) = (%q, %q), want (%q, %q)", tt.input, spaceName, relPath, tt.wantSpace, tt.wantRelPath)
			}
		})
	}
}

func TestResolveSpacePath(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name  string
		valid bool
	}{{".", true}, {"ordinary.txt", true}, {"..notes", true}, {"../outside", false}, {".cohesion_trash", false}, {".cohesion-upload-tmp", false}} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Resolve(dir, tc.name)
			if (err == nil) != tc.valid {
				t.Fatalf("Resolve(%q) returned %v", tc.name, err)
			}
			if p != nil {
				p.Dir.Close()
			}
		})
	}
}
