package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPristineVaultKeepsLegacyOriginal(t *testing.T) {
	v := &Vault{path: filepath.Join(t.TempDir(), "vault.json")}
	if err := os.WriteFile(v.path, []byte(`{"atk-test":"AQI="}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"atk-test", "via-test"} {
		first := []byte{7, 8}
		if err := v.Remember(id, first); err != nil {
			t.Fatal(err)
		}
		if err := v.Remember(id, []byte{99}); err != nil {
			t.Fatal(err)
		}
		want := first
		if id == "atk-test" {
			want = []byte{1, 2}
		}
		got, ok, err := v.Recall(id)
		if !ok || err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s 原值 %v, 错误 %v", id, got, err)
		}
		if _, err = os.Stat(filepath.Join(filepath.Dir(v.path), "devices", id+".pristine.json")); err != nil {
			t.Fatal(err)
		}
	}
}
