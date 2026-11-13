package justworks

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/gofrs/flock"
	"github.com/zalando/go-keyring"
)

// Token is deliberately redacted by formatting, but JSON serialization contains
// credentials. Never log tokens or serialize them into issues/diagnostics.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	// Response preserves the complete OAuth JSON object (including future/null
	// fields) separately from normalized SDK accessors. Persist the whole Token.
	Response map[string]json.RawMessage `json:"response,omitempty"`
}

func (Token) String() string     { return "justworks.Token{redacted}" }
func (t Token) GoString() string { return t.String() }

type StoredToken struct {
	Binding string `json:"binding"`
	Pending bool   `json:"pending"`
	Token   Token  `json:"token"`
}

func (StoredToken) String() string     { return "justworks.StoredToken{redacted}" }
func (r StoredToken) GoString() string { return r.String() }

// TokenStore operations run with Lock held. Implementations must atomically
// persist the entire record, including Pending, and isolate each binding. Lock
// purpose is "refresh" or "login"; distributed stores must coordinate workers.
type TokenStore interface {
	Load(context.Context, string) (*StoredToken, error)
	Save(context.Context, string, StoredToken) error
	Delete(context.Context, string) error
	Lock(context.Context, string, string) (func() error, error)
}

func validateRecord(binding string, raw []byte) (*StoredToken, error) {
	var r StoredToken
	if json.Unmarshal(raw, &r) != nil {
		return nil, &StorageError{"Cannot decode OAuth cache; explicitly Login again"}
	}
	if r.Binding != binding {
		return nil, &ConfigurationError{"Token cache belongs to another app/environment/connection"}
	}
	if r.Pending {
		return nil, &OAuthRequiredError{"Previous refresh did not finish safely; authorize again"}
	}
	if !validToken(r.Token.AccessToken) {
		return nil, &StorageError{"OAuth cache contains an invalid access token"}
	}
	return &r, nil
}
func fileLock(ctx context.Context, path string) (func() error, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, &StorageError{"Cannot create OAuth lock directory"}
	}
	l := flock.New(path, flock.SetPermissions(0600))
	ok, err := l.TryLockContext(ctx, 25*time.Millisecond)
	if err != nil || !ok {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &StorageError{"Cannot lock OAuth connection"}
	}
	return l.Unlock, nil
}

// KeyringTokenStore uses platform Keychain/Credential Locker/Secret Service.
// No backend ever falls back to plaintext. Operations can prompt the OS vault.
type credentialBackend interface {
	Get(string, string) (string, error)
	Set(string, string, string) error
	Delete(string, string) error
}
type systemKeyring struct{}

func (systemKeyring) Get(s, k string) (string, error) { return keyring.Get(s, k) }
func (systemKeyring) Set(s, k, v string) error        { return keyring.Set(s, k, v) }
func (systemKeyring) Delete(s, k string) error        { return keyring.Delete(s, k) }

type KeyringTokenStore struct{ backend credentialBackend }

func (k *KeyringTokenStore) vault() credentialBackend {
	if k.backend != nil {
		return k.backend
	}
	return systemKeyring{}
}

const keyringService = "com.justworks.go-sdk"

func (k *KeyringTokenStore) Load(ctx context.Context, binding string) (*StoredToken, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	raw, err := k.vault().Get(keyringService, binding)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, &StorageError{"OS credential store is unavailable or locked; configure it or explicitly opt into TokenFile"}
	}
	return validateRecord(binding, []byte(raw))
}
func (k *KeyringTokenStore) Save(ctx context.Context, binding string, r StoredToken) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	r.Binding = binding
	raw, err := json.Marshal(r)
	if err != nil {
		return &StorageError{"Cannot encode token cache"}
	}
	if k.vault().Set(keyringService, binding, string(raw)) != nil {
		return &StorageError{"Cannot save tokens in OS credential store"}
	}
	return nil
}
func (k *KeyringTokenStore) Delete(ctx context.Context, binding string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	err := k.vault().Delete(keyringService, binding)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return &StorageError{"Cannot clear OS credential store"}
	}
	return nil
}
func (k *KeyringTokenStore) Lock(ctx context.Context, binding, purpose string) (func() error, error) {
	cache, e := os.UserCacheDir()
	if e != nil {
		return nil, &StorageError{"Cannot locate user cache directory for OAuth locks"}
	}
	return fileLock(ctx, filepath.Join(cache, "justworks-go-sdk", binding+"."+purpose+".lock"))
}

// FileTokenStore is an explicit, unencrypted opt-in. Use an absolute path in a
// private parent directory. Atomic owner-only files do not encrypt backups.
type FileTokenStore struct{ path string }

func NewFileTokenStore(path string) *FileTokenStore { return &FileTokenStore{path: path} }
func (f *FileTokenStore) validate() error {
	if runtime.GOOS == "windows" {
		return &ConfigurationError{"FileTokenStore requires POSIX permissions; use OS or a protected custom store on Windows"}
	}
	if !filepath.IsAbs(f.path) {
		return &ConfigurationError{"TokenFile must be an absolute path"}
	}
	parent, e := os.Stat(filepath.Dir(f.path))
	if e != nil || !parent.IsDir() {
		return &StorageError{"TokenFile requires an existing private parent directory"}
	}
	if parent.Mode().Perm()&0022 != 0 {
		return &StorageError{"TokenFile parent must not be writable by other users"}
	}
	if e = checkFileOwner(parent); e != nil {
		return e
	}
	return nil
}
func (f *FileTokenStore) Lock(ctx context.Context, binding, purpose string) (func() error, error) {
	if e := f.validate(); e != nil {
		return nil, e
	}
	return fileLock(ctx, f.path+"."+purpose+".lock")
}
func (f *FileTokenStore) Load(ctx context.Context, binding string) (*StoredToken, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if e := f.validate(); e != nil {
		return nil, e
	}
	info, err := os.Lstat(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, &StorageError{"Cannot inspect OAuth cache"}
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, &StorageError{"OAuth cache must be a regular owner-only file (0600)"}
	}
	if e := checkFileOwner(info); e != nil {
		return nil, e
	}
	raw, err := os.ReadFile(f.path)
	if err != nil {
		return nil, &StorageError{"Cannot read OAuth cache"}
	}
	return validateRecord(binding, raw)
}
func (f *FileTokenStore) Save(ctx context.Context, binding string, r StoredToken) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if e := f.validate(); e != nil {
		return e
	}
	r.Binding = binding
	raw, err := json.Marshal(r)
	if err != nil {
		return &StorageError{"Cannot encode token cache"}
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".justworks-")
	if err != nil {
		return &StorageError{"Cannot create private token cache"}
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(raw); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), f.path)
	}
	if err != nil {
		return &StorageError{"Cannot persist tokens; authorize again before retrying"}
	}
	if err = syncDirectory(filepath.Dir(f.path)); err != nil {
		return &StorageError{"Cannot durably persist tokens; authorize again"}
	}
	return nil
}
func (f *FileTokenStore) Delete(ctx context.Context, binding string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if e := f.validate(); e != nil {
		return e
	}
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &StorageError{"Cannot read OAuth cache before reset"}
	}
	var record StoredToken
	if json.Unmarshal(raw, &record) != nil || record.Binding != binding {
		return &ConfigurationError{"Refusing to clear a different connection's token file"}
	}
	if os.Remove(f.path) != nil {
		return &StorageError{"Cannot clear OAuth cache"}
	}
	return nil
}

// MemoryTokenStore is process-local and ephemeral, useful in tests and services
// that intentionally do not persist grants. Reuse the instance to coordinate.
type MemoryTokenStore struct {
	mu      sync.Mutex
	records map[string][]byte
	locks   map[string]chan struct{}
}

func (m *MemoryTokenStore) Load(ctx context.Context, b string) (*StoredToken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw := m.records[b]
	if raw == nil {
		return nil, nil
	}
	return validateRecord(b, raw)
}
func (m *MemoryTokenStore) Save(ctx context.Context, b string, r StoredToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.records == nil {
		m.records = map[string][]byte{}
	}
	r.Binding = b
	raw, e := json.Marshal(r)
	if e != nil {
		return &StorageError{"Cannot encode token cache"}
	}
	m.records[b] = raw
	return nil
}
func (m *MemoryTokenStore) Delete(ctx context.Context, b string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.records, b)
	return nil
}
func (m *MemoryTokenStore) Lock(ctx context.Context, b, p string) (func() error, error) {
	m.mu.Lock()
	if m.locks == nil {
		m.locks = map[string]chan struct{}{}
	}
	key := b + ":" + p
	ch := m.locks[key]
	if ch == nil {
		ch = make(chan struct{}, 1)
		m.locks[key] = ch
	}
	m.mu.Unlock()
	select {
	case ch <- struct{}{}:
		var once sync.Once
		return func() error { once.Do(func() { <-ch }); return nil }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
