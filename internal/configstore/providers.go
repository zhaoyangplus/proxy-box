package configstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/metacubex/age"
	"github.com/metacubex/age/armor"
)

const providerKeyLabel = "proxy-box-provider-key-v1"

var providerFile = regexp.MustCompile(`^[a-z0-9_-]+\.txt$`)

func encryptedProvider(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte(armor.Header))
}

func encryptProvider(raw []byte, id *age.X25519Identity) ([]byte, error) {
	var buf bytes.Buffer
	armored := armor.NewWriter(&buf)
	w, err := age.Encrypt(armored, id.Recipient())
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(raw); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if err := armored.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decryptProvider(raw []byte, id *age.X25519Identity) ([]byte, error) {
	if id == nil {
		return nil, ErrSubscriptionsLocked
	}
	r, err := age.Decrypt(armor.NewReader(bytes.NewReader(raw)), id)
	if err != nil {
		return nil, errBadVault
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, errBadVault
	}
	return data, nil
}

// ProviderSecretKey is for the local controller payload only. Never put it in config.yaml.
func ProviderSecretKey() string {
	mu.Lock()
	defer mu.Unlock()
	if unlocked == nil || unlocked.provider == nil {
		return ""
	}
	return unlocked.provider.String()
}

func ReadProvider(path string) ([]byte, error) {
	mu.Lock()
	defer mu.Unlock()
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if unlocked == nil {
		if encryptedProvider(raw) {
			return nil, ErrSubscriptionsLocked
		}
		// A password-protected v1 vault may still have plaintext caches
		// before its first successful unlock.
		vault, err := subscriptionsPath()
		if err != nil {
			return nil, err
		}
		_, env, err := readSubscriptionFile(vault)
		if err != nil {
			return nil, err
		}
		if env != nil {
			return nil, ErrSubscriptionsLocked
		}
		return raw, nil
	}
	return decryptProvider(raw, unlocked.provider)
}

func WriteProvider(path string, data []byte) error {
	mu.Lock()
	defer mu.Unlock()
	vault, err := subscriptionsPath()
	if err != nil {
		return err
	}
	_, env, err := readSubscriptionFile(vault)
	if err != nil {
		return err
	}
	if env != nil {
		if _, err = env.open(vault, unlocked); err != nil {
			return err
		}
		if unlocked.provider == nil {
			return ErrSubscriptionsLocked
		}
		data, err = encryptProvider(data, unlocked.provider)
		if err != nil {
			return err
		}
	} else if unlocked != nil {
		return errBadVault
	}
	return WriteAtomic(path, data)
}

// A v1 vault created before provider protection has no wrapped age identity.
// Persist it before converting any file so an interrupted migration can resume.
func migrateProviders(coreDir string, key *subscriptionKey, raw []byte, env *subscriptionEnvelope, action string) (err error) {
	disable := action == "disable"
	newKey := env == nil || len(env.ProviderKey) == 0
	if newKey {
		key.provider, err = age.GenerateX25519Identity()
	} else {
		secret, openErr := key.cipher.Open(nil, nil, env.ProviderKey, []byte(providerKeyLabel))
		if openErr != nil {
			return errBadVault
		}
		key.provider, err = age.ParseX25519Identity(string(secret))
		clear(secret)
	}
	if err != nil {
		return errBadVault
	}
	var paths []string
	if coreDir != "" {
		dir := filepath.Join(coreDir, "providers")
		if info, statErr := os.Lstat(dir); statErr == nil && !info.IsDir() {
			return errors.New("节点缓存目录异常，无法切换保护状态")
		}
		entries, readErr := os.ReadDir(dir)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return readErr
		}
		for _, entry := range entries {
			if !providerFile.MatchString(strings.ToLower(entry.Name())) {
				continue
			}
			if !entry.Type().IsRegular() {
				return errors.New("节点缓存路径异常，无法切换保护状态")
			}
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	if newKey && !disable {
		if err = key.save(raw); err != nil {
			return err
		}
	}
	var changed []string
	defer func() {
		if err == nil {
			return
		}
		var rollback error
		for _, path := range changed {
			_, undoErr := convertProvider(path, key.provider, !disable)
			rollback = errors.Join(rollback, undoErr)
		}
		// Keep the wrapped key recoverable if rolling back a file failed.
		if rollback == nil && newKey && !disable {
			previous := raw
			if env != nil {
				previous, _ = json.Marshal(env)
			}
			rollback = WriteAtomic(key.path, previous)
		}
		err = errors.Join(err, rollback)
	}()
	for _, path := range paths {
		ok, convertErr := convertProvider(path, key.provider, disable)
		if convertErr != nil {
			return convertErr
		}
		if ok {
			changed = append(changed, path)
		}
	}
	if disable {
		if err = WriteAtomic(key.path, raw); err != nil {
			return err
		}
		unlocked = nil
	} else {
		unlocked = key
	}
	return nil
}

func convertProvider(path string, id *age.X25519Identity, disable bool) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if encryptedProvider(raw) {
		raw, err = decryptProvider(raw, id)
		if !disable || err != nil {
			return false, err
		}
	} else if disable {
		return false, nil
	} else if raw, err = encryptProvider(raw, id); err != nil {
		return false, err
	}
	return true, WriteAtomic(path, raw)
}
