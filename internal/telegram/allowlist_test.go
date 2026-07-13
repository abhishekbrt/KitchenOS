package telegram

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAllowedUsers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.txt")
	if err := os.WriteFile(path, []byte("# testers\n12345\n12345 # duplicate\n 67890 \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	allowed, err := LoadAllowedUsers(path)
	if err != nil {
		t.Fatalf("LoadAllowedUsers() error = %v", err)
	}
	if !allowed.Allows(12345) || !allowed.Allows(67890) || allowed.Allows(1) {
		t.Fatal("allowlist membership is incorrect")
	}
}

func TestLoadAllowedUsersRejectsInvalidFiles(t *testing.T) {
	for name, content := range map[string]string{"invalid": "username\n", "non-positive": "0\n"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "users.txt")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadAllowedUsers(path); err == nil {
				t.Fatal("LoadAllowedUsers() error = nil")
			}
		})
	}
}

func TestLoadAllowedUsersAllowsEmptyBootstrapFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.txt")
	if err := os.WriteFile(path, []byte("# runtime approvals only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	allowed, err := LoadAllowedUsers(path)
	if err != nil || allowed.Allows(1) {
		t.Fatalf("LoadAllowedUsers() = %#v, %v", allowed, err)
	}
}
