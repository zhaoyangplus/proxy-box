package configstore

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/metacubex/age"
)

// The version fixes the KDF parameters. The salt and the nonce are public.
// The key stays in memory only for this process and this configuration directory.
const (
	legacyVaultFormat = "proxy-box-subscriptions-v1"
	vaultFormat       = "proxy-box-subscriptions-v2"
)

var ErrSubscriptionsLocked = errors.New("订阅已锁定，请先在「订阅管理」中解锁")
var errBadVault = errors.New("订阅密码错误或加密文件已损坏")

type subscriptionEnvelope struct {
	Format      string `json:"format"`
	Salt        []byte `json:"salt"`
	Data        []byte `json:"data"`
	ProviderKey []byte `json:"providerKey,omitempty"`
}

type subscriptionKey struct {
	path     string
	salt     []byte
	cipher   cipher.AEAD
	provider *age.X25519Identity
}

// Protected by the same mutex as subscription file updates.
var unlocked *subscriptionKey

func deriveKey(path, password string, salt []byte) (*subscriptionKey, error) {
	if len(salt) != 16 {
		return nil, errBadVault
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		return nil, err
	}
	defer clear(derived)
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &subscriptionKey{path: path, salt: salt, cipher: aead}, nil
}

func (key *subscriptionKey) save(raw []byte) error {
	if key.provider == nil {
		return errBadVault
	}
	encrypted := key.cipher.Seal(nil, nil, raw, []byte(vaultFormat))
	env := subscriptionEnvelope{Format: vaultFormat, Salt: key.salt, Data: encrypted}
	env.ProviderKey = key.cipher.Seal(nil, nil, []byte(key.provider.String()), []byte(providerKeyLabel))
	body, err := json.Marshal(env)
	if err != nil {
		return err
	}
	return WriteAtomic(key.path, body)
}

func readSubscriptionFile(path string) ([]byte, *subscriptionEnvelope, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []byte("[]"), nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	data = bytes.TrimSpace(data)
	if !bytes.HasPrefix(data, []byte("{")) {
		return data, nil, nil
	}
	var envelope subscriptionEnvelope
	if json.Unmarshal(data, &envelope) != nil || len(envelope.Salt) != 16 || len(envelope.Data) < 28 {
		return nil, nil, errBadVault
	}
	if envelope.Format != legacyVaultFormat && (envelope.Format != vaultFormat || len(envelope.ProviderKey) < 28) {
		return nil, nil, errBadVault
	}
	return nil, &envelope, nil
}

func (env *subscriptionEnvelope) open(path string, key *subscriptionKey) ([]byte, error) {
	if key == nil || key.path != path || !bytes.Equal(env.Salt, key.salt) {
		return nil, ErrSubscriptionsLocked
	}
	data, err := key.cipher.Open(nil, nil, env.Data, []byte(env.Format))
	if err != nil {
		return nil, errBadVault
	}
	return data, nil
}

// ChangeSubscriptionProtection authenticates before replacing the file or the
// active key. A failed password, corrupt file or failed write leaves both intact.
func ChangeSubscriptionProtection(action, password, coreDir string) error {
	mu.Lock()
	defer mu.Unlock()
	path, err := subscriptionsPath()
	if err != nil {
		return err
	}
	raw, env, err := readSubscriptionFile(path)
	if err != nil {
		return err
	}
	if action == "enable" {
		if env != nil {
			return errors.New("订阅已加密")
		}
		if utf8.RuneCountInString(strings.TrimSpace(password)) < 10 {
			return errors.New("请设置至少 10 个字符的密码")
		}
		var check []Subscription
		if err := json.Unmarshal(raw, &check); err != nil {
			return errors.New("订阅文件格式错误，无法加密")
		}
		salt := make([]byte, 16)
		rand.Read(salt)
		key, err := deriveKey(path, password, salt)
		if err != nil {
			return err
		}
		return migrateProviders(coreDir, key, raw, nil, action)
	}
	if env == nil {
		return errors.New("订阅未启用密码保护")
	}
	if action != "unlock" && action != "disable" {
		return errors.New("未知的订阅保护操作")
	}
	key, err := deriveKey(path, password, env.Salt)
	if err != nil {
		return err
	}
	raw, err = env.open(path, key)
	if err != nil {
		return err
	}
	return migrateProviders(coreDir, key, raw, env, action)
}

func SubscriptionProtectionEnabled() bool {
	mu.Lock()
	defer mu.Unlock()
	return unlocked != nil
}

// ReadProtectedLink requires the password for each explicit clipboard request.
func ReadProtectedLink(id, password string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if unlocked == nil {
		return "", ErrSubscriptionsLocked
	}
	_, env, err := readSubscriptionFile(unlocked.path)
	if err != nil {
		return "", err
	}
	if env == nil {
		return "", errBadVault
	}
	key, err := deriveKey(unlocked.path, password, env.Salt)
	if err != nil {
		return "", err
	}
	raw, err := env.open(unlocked.path, key)
	if err != nil {
		return "", err
	}
	var subs []Subscription
	if json.Unmarshal(raw, &subs) != nil {
		return "", errBadVault
	}
	for _, sub := range subs {
		if sub.ID == id {
			return sub.URL, nil
		}
	}
	return "", errors.New("订阅不存在")
}
