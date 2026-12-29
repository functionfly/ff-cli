package state

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestKVStoreSetGetDelete(t *testing.T) {
	kv := NewKVStore()

	if _, ok := kv.Get("missing"); ok {
		t.Fatal("get on empty store must miss")
	}

	kv.Set("user:1", []byte(`{"name":"neo"}`))
	v, ok := kv.Get("user:1")
	if !ok || string(v) != `{"name":"neo"}` {
		t.Fatalf("round trip broken: %q %v", v, ok)
	}

	kv.Delete("user:1")
	if _, ok := kv.Get("user:1"); ok {
		t.Fatal("delete did not remove key")
	}
	// Delete of missing key is a no-op.
	kv.Delete("user:1")
}

func TestKVStoreOverwrite(t *testing.T) {
	kv := NewKVStore()
	kv.Set("k", []byte("v1"))
	kv.Set("k", []byte("v2"))
	if v, _ := kv.Get("k"); string(v) != "v2" {
		t.Errorf("overwrite failed: %q", v)
	}
}

func TestKVStoreKeysAndClear(t *testing.T) {
	kv := NewKVStore()
	for _, k := range []string{"a", "b", "c"} {
		kv.Set(k, []byte(k))
	}
	keys := map[string]bool{}
	for _, k := range kv.Keys() {
		keys[k] = true
	}
	if len(keys) != 3 || !keys["a"] || !keys["b"] || !keys["c"] {
		t.Errorf("Keys = %v", keys)
	}

	kv.Clear()
	if got := len(kv.Keys()); got != 0 {
		t.Errorf("after Clear Keys = %d", got)
	}
}

func TestKVStoreSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()

	src := NewKVStore()
	src.Set("counter", []byte("42"))
	src.Set("blob", []byte(`{"x":[1,2]}`))
	src.Set("empty", nil)
	if err := src.Persist(dir); err != nil {
		t.Fatalf("Persist: %v", err)
	}

	fi, err := os.Stat(filepath.Join(dir, "kv-store.json"))
	if err != nil {
		t.Fatalf("kv-store.json not written: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := fi.Mode().Perm(); perm != 0600 {
			t.Errorf("store perms = %o, want 600", perm)
		}
	}

	dst := NewKVStore()
	if err := dst.Restore(dir); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if v, ok := dst.Get("counter"); !ok || string(v) != "42" {
		t.Errorf("counter = %q %v", v, ok)
	}
	if v, ok := dst.Get("blob"); !ok || string(v) != `{"x":[1,2]}` {
		t.Errorf("blob = %q %v", v, ok)
	}
	if v, ok := dst.Get("empty"); !ok || len(v) != 0 {
		t.Errorf("empty = %q %v", v, ok)
	}
}

func TestKVStoreLoadMissingIsNoop(t *testing.T) {
	kv := NewKVStore()
	if err := kv.Restore(t.TempDir()); err != nil {
		t.Fatalf("missing file must not error: %v", err)
	}
	if len(kv.Keys()) != 0 {
		t.Error("expected empty store")
	}
}

func TestKVStoreLoadCorruptErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kv-store.json")
	if err := os.WriteFile(path, []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := NewKVStore().Load(path); err == nil {
		t.Fatal("corrupt store should error")
	}
}

func TestKVStoreLoadMergesIntoExisting(t *testing.T) {
	dir := t.TempDir()
	src := NewKVStore()
	src.Set("from-file", []byte("yes"))
	if err := src.Persist(dir); err != nil {
		t.Fatal(err)
	}

	kv := NewKVStore()
	kv.Set("in-memory", []byte("kept"))
	if err := kv.Restore(dir); err != nil {
		t.Fatal(err)
	}
	if _, ok := kv.Get("in-memory"); !ok {
		t.Error("load must merge, not clobber existing entries")
	}
	if _, ok := kv.Get("from-file"); !ok {
		t.Error("loaded entry missing")
	}
}

func TestConcurrentAccess(t *testing.T) {
	kv := NewKVStore()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := string(rune('a' + i%26))
			kv.Set(key, []byte{byte(i)})
			_, _ = kv.Get(key)
			_ = kv.Keys()
			if i%5 == 0 {
				kv.Delete(key)
			}
		}(i)
	}
	wg.Wait()
}

func TestSecretsManagerLoadFromEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "# comment line\n" +
		"API_KEY=\"sk-live-123\"\n" +
		"PLAIN=value\n" +
		"\n" +
		"BROKEN LINE WITHOUT EQUALS\n" +
		"SPACED  =  trimmed  \n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	sm := NewSecretsManager()
	if err := sm.LoadFromEnv(path); err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}

	if v, ok := sm.Get("API_KEY"); !ok || v != "sk-live-123" {
		t.Errorf("API_KEY = %q %v, want quoted value unquoted", v, ok)
	}
	if v, ok := sm.Get("PLAIN"); !ok || v != "value" {
		t.Errorf("PLAIN = %q %v", v, ok)
	}
	if v, ok := sm.Get("SPACED"); !ok || v != "trimmed" {
		t.Errorf("SPACED = %q %v, want surrounding whitespace trimmed", v, ok)
	}
	if _, ok := sm.Get("BROKEN"); ok {
		t.Error("line without '=' must be skipped")
	}
}

func TestSecretsManagerMissingEnvFileIsNoop(t *testing.T) {
	sm := NewSecretsManager()
	if err := sm.LoadFromEnv(filepath.Join(t.TempDir(), "absent.env")); err != nil {
		t.Fatalf("missing .env must not error: %v", err)
	}
}

func TestSecretsManagerAllRedactsSensitiveKeys(t *testing.T) {
	sm := NewSecretsManager()
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "SECRET_TOKEN=abc123\ncount=5\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := sm.LoadFromEnv(path); err != nil {
		t.Fatal(err)
	}

	all := sm.All()
	if all["count"] != "5" {
		t.Errorf("non-secret passthrough broken: %v", all)
	}
	if all["SECRET_TOKEN"] != "[REDACTED]" {
		t.Errorf("secret key must be redacted in All(), got %q", all["SECRET_TOKEN"])
	}
	// Raw Get stays intact for runtime use.
	if v, _ := sm.Get("SECRET_TOKEN"); v != "abc123" {
		t.Errorf("Get must return real secret to the runtime: %q", v)
	}
}

func TestSecretsManagerClear(t *testing.T) {
	sm := NewSecretsManager()
	sm.Clear() // clear on empty is fine
	if len(sm.All()) != 0 {
		t.Error("fresh manager should be empty")
	}
}
