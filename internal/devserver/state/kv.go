package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/functionfly/ff-cli/internal/localbuild"
)

type KVStore struct {
	mu    sync.RWMutex
	store map[string][]byte
}

func NewKVStore() *KVStore {
	return &KVStore{
		store: make(map[string][]byte),
	}
}

func (k *KVStore) Get(key string) ([]byte, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	v, ok := k.store[key]
	return v, ok
}

func (k *KVStore) Set(key string, value []byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.store[key] = value
}

func (k *KVStore) Delete(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.store, key)
}

func (k *KVStore) Clear() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.store = make(map[string][]byte)
}

func (k *KVStore) Keys() []string {
	k.mu.RLock()
	defer k.mu.RUnlock()
	keys := make([]string, 0, len(k.store))
	for k := range k.store {
		keys = append(keys, k)
	}
	return keys
}

func (k *KVStore) Save(path string) error {
	k.mu.RLock()
	type kvPair struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	pairs := make([]kvPair, 0, len(k.store))
	for key, value := range k.store {
		pairs = append(pairs, kvPair{Key: key, Value: string(value)})
	}
	k.mu.RUnlock()

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}

	data, err := json.Marshal(pairs)
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0600)
}

func (k *KVStore) Load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	var pairs []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(data, &pairs); err != nil {
		return fmt.Errorf("parse kv store %s: %w", path, err)
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	for _, p := range pairs {
		k.store[p.Key] = []byte(p.Value)
	}

	return nil
}

func (k *KVStore) Persist(dir string) error {
	path := filepath.Join(dir, "kv-store.json")
	return k.Save(path)
}

func (k *KVStore) Restore(dir string) error {
	path := filepath.Join(dir, "kv-store.json")
	return k.Load(path)
}

type SecretsManager struct {
	mu      sync.RWMutex
	secrets map[string]string
}

func NewSecretsManager() *SecretsManager {
	return &SecretsManager{
		secrets: make(map[string]string),
	}
}

func (s *SecretsManager) LoadFromEnv(path string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("invalid .env path: %w", err)
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read .env: %w", err)
	}

	secrets := parseEnvFile(string(data))

	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range secrets {
		s.secrets[k] = v
	}

	return nil
}

func (s *SecretsManager) Get(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.secrets[key]
	return v, ok
}

func (s *SecretsManager) All() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make(map[string]string)
	for k, v := range s.secrets {
		if localbuild.IsSecretKey(k) {
			result[k] = "[REDACTED]"
		} else {
			result[k] = v
		}
	}
	return result
}

func (s *SecretsManager) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets = make(map[string]string)
}

func parseEnvFile(content string) map[string]string {
	env := make(map[string]string)
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.Index(line, "="); idx > 0 {
			key := strings.TrimSpace(line[:idx])
			value := strings.TrimSpace(line[idx+1:])
			value = strings.Trim(value, "\"")
			env[key] = value
		}
	}
	return env
}
