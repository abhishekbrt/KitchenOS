package whatsapp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAllowedPhones(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowed_phones.txt")
	content := []byte(`
# household
919506726190
+91 98765 43210 # spaces and plus are normalized
919506726190

not-a-number
`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("write allowlist: %v", err)
	}

	allowed, err := LoadAllowedPhones(path)
	if err != nil {
		t.Fatalf("LoadAllowedPhones() error = %v", err)
	}
	if !allowed.Contains("919506726190") {
		t.Fatal("Contains() false for listed phone")
	}
	if !allowed.Contains("+91 98765 43210") {
		t.Fatal("Contains() false for normalized phone")
	}
	if allowed.Contains("919123456789") {
		t.Fatal("Contains() true for unlisted phone")
	}
}

func TestLoadAllowedPhonesMissingFile(t *testing.T) {
	_, err := LoadAllowedPhones(filepath.Join(t.TempDir(), "missing.txt"))
	if err == nil {
		t.Fatal("LoadAllowedPhones() error = nil, want missing file error")
	}
}

func TestLoadAllowedPhonesEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowed_phones.txt")
	if err := os.WriteFile(path, []byte("\n# no users\n"), 0o600); err != nil {
		t.Fatalf("write allowlist: %v", err)
	}

	_, err := LoadAllowedPhones(path)
	if err == nil {
		t.Fatal("LoadAllowedPhones() error = nil, want empty allowlist error")
	}
}
