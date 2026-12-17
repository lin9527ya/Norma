package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRootedFileToolsRejectSymlinkEscape(t *testing.T) {
	data := t.TempDir()
	outsideDir := t.TempDir()
	secret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOP SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(data, "link.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	oldGuard := pathGuard.Load()
	oldResolver := pathRootResolver.Load()
	t.Cleanup(func() {
		pathGuard.Store(oldGuard)
		pathRootResolver.Store(oldResolver)
	})
	SetPathGuard(nil)
	SetPathRootResolver(func(abs string) (string, string, error) {
		rel, err := filepath.Rel(data, abs)
		if err != nil || strings.HasPrefix(rel, "..") {
			return "", "", os.ErrPermission
		}
		return data, rel, nil
	})
	tc := &ToolContext{WorkingDir: data}
	in, _ := json.Marshal(map[string]string{"file_path": "link.txt"})
	if res, err := NewRead().Call(context.Background(), in, tc); err != nil {
		t.Fatal(err)
	} else if txt := res.Flatten(); strings.Contains(txt, "TOP SECRET") {
		t.Fatalf("Read followed symlink outside root: %q", txt)
	}
	writeIn, _ := json.Marshal(map[string]string{"file_path": "link.txt", "content": "OVERWRITTEN"})
	_, _ = NewWrite().Call(context.Background(), writeIn, tc)
	if got, _ := os.ReadFile(secret); string(got) != "TOP SECRET" {
		t.Fatalf("Write escaped root through symlink: %q", got)
	}
	// Normal in-root write/read still works.
	okIn, _ := json.Marshal(map[string]string{"file_path": "sub/ok.txt", "content": "hello"})
	if _, err := NewWrite().Call(context.Background(), okIn, tc); err != nil {
		t.Fatal(err)
	}
	readIn, _ := json.Marshal(map[string]string{"file_path": "sub/ok.txt"})
	res, err := NewRead().Call(context.Background(), readIn, tc)
	if err != nil || !strings.Contains(res.Flatten(), "hello") {
		t.Fatalf("in-root read failed: %v %q", err, res.Flatten())
	}
}
