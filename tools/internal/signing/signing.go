// Package signing implements the release envelope used by the Native updater.
// The minisign library owns key import, signing and signature verification.
package signing

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aead.dev/minisign"
	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
)

type Key struct{ public minisign.PublicKey }
type Signer struct {
	key     Key
	private minisign.PrivateKey
}

func decode(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if len(s) == 0 || len(s) > 16384 || strings.ContainsAny(s, "\r\n") {
		return nil, errors.New("invalid signing envelope")
	}
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(b) == 0 {
		return nil, errors.New("invalid signing envelope")
	}
	return bytes.TrimSpace(b), nil
}

func Public(s string) (Key, error) {
	b, err := decode(s)
	if err != nil {
		return Key{}, err
	}
	var pk minisign.PublicKey
	if bytes.Count(b, []byte("\n")) != 1 || !bytes.HasPrefix(b, []byte("untrusted comment: ")) || pk.UnmarshalText(b) != nil || pk.Algorithm() != minisign.EdDSA {
		return Key{}, errors.New("expected a Native updater public key")
	}
	return Key{pk}, nil
}

func Config(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "packaging", "desktop.json"))
	if err != nil {
		return "", err
	}
	var cfg struct {
		Plugins struct {
			Updater struct {
				Pubkey               string
				RequireSignedVersion bool
				Endpoints            []string
			}
		}
	}
	if err = json.Unmarshal(b, &cfg); err != nil {
		return "", err
	}
	u := cfg.Plugins.Updater
	const endpoint = "https://github.com/qiyuanhuakai/dezirclip/releases/download/updater-channels/native-"
	if !u.RequireSignedVersion || len(u.Endpoints) != 2 || u.Endpoints[0] != endpoint+"stable.json" || u.Endpoints[1] != endpoint+"preview.json" {
		return "", errors.New("unexpected update channel configuration")
	}
	_, err = Public(u.Pubkey)
	return u.Pubkey, err
}

func (k Key) Equal(other Key) bool { return k.public.Equal(other.public) }
func (k Key) Encoded() string {
	b, err := k.public.MarshalText()
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}
func (s Signer) Public() Key { return s.key }

func Disposable() (Signer, error) {
	public, private, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		return Signer{}, err
	}
	return Signer{Key{public}, private}, nil
}

const (
	privateKeyEnv = "DZC_SIGNING_PRIVATE_KEY"
	passwordEnv   = "DZC_SIGNING_PRIVATE_KEY_PASSWORD"
)

// Only the workflow maps the existing repository secrets into DZC variables.
// Also reject old names at verification boundaries during the migration.
func signingVariable(name string) bool {
	switch strings.ToUpper(name) {
	case privateKeyEnv, passwordEnv, "TAURI_SIGNING_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY_PASSWORD":
		return true
	}
	return false
}

func hasSigningCredentials() bool {
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		if value != "" && signingVariable(name) {
			return true
		}
	}
	return false
}

// Never receive a password or private key in argv, invoke an external process
// with them, or include the library's private-key parser errors in diagnostics.
func FromEnvironment(expected Key) (Signer, error) {
	data, err := decode(os.Getenv(privateKeyEnv))
	if err != nil {
		return Signer{}, errors.New("missing or malformed signing secret")
	}
	defer clear(data)
	password := os.Getenv(passwordEnv)
	var key minisign.PrivateKey
	if minisign.IsEncrypted(data) {
		key, err = minisign.DecryptKey(password, data)
	} else {
		if password != "" {
			return Signer{}, errors.New("unexpected password for an unencrypted signing key")
		}
		err = key.UnmarshalText(data)
	}
	if err != nil {
		return Signer{}, errors.New("release key import failed")
	}
	if !expected.public.Equal(key.Public()) {
		return Signer{}, errors.New("private key does not match the updater public key")
	}
	return Signer{expected, key}, nil
}

func digest(r io.Reader) (*minisign.Reader, error) {
	m := minisign.NewReader(r)
	if _, err := io.Copy(io.Discard, m); err != nil {
		return nil, err
	}
	return m, nil
}

func binding(v, name string) error {
	parsed, err := version.Parse(v)
	if err != nil || v != parsed.Version || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\:\t\r\n\x00") || name != strings.TrimSpace(name) {
		return errors.New("invalid signature filename or version")
	}
	return nil
}

func (s Signer) Sign(r io.Reader, v, name string) (string, error) {
	if err := binding(v, name); err != nil {
		return "", err
	}
	reader, err := digest(r)
	if err != nil {
		return "", err
	}
	comment := fmt.Sprintf("timestamp:%d\tfile:%s\tversion:%s", time.Now().Unix(), name, v)
	b := reader.SignWithComments(s.private, comment, "DezirClip release")
	return base64.StdEncoding.EncodeToString(b), nil
}

func (k Key) Verify(r io.Reader, encoded, v, name string) error {
	if err := binding(v, name); err != nil {
		return err
	}
	b, err := decode(encoded)
	if err != nil {
		return err
	}
	var sig minisign.Signature
	if bytes.Count(b, []byte("\n")) != 3 || sig.UnmarshalText(b) != nil || sig.Algorithm != minisign.HashEdDSA || sig.KeyID != k.public.ID() {
		return errors.New("invalid Native updater signature or key identifier")
	}
	versions, files := 0, 0
	for _, field := range strings.Split(sig.TrustedComment, "\t") {
		key, value, _ := strings.Cut(field, ":")
		switch key {
		case "version":
			if strings.TrimPrefix(value, "v") != v {
				return errors.New("signed version differs")
			}
			versions++
		case "file":
			if value != name {
				return errors.New("signed file differs")
			}
			files++
		}
	}
	if versions != 1 || files != 1 {
		return errors.New("expected one signed version and one signed filename")
	}
	reader, err := digest(r)
	if err != nil {
		return err
	}
	if !reader.Verify(k.public, b) {
		return errors.New("invalid updater signature or trusted comment")
	}
	return nil
}

func (k Key) VerifyFile(file, v string) error {
	meta, err := os.Lstat(file + ".sig")
	if err != nil {
		return err
	}
	if !meta.Mode().IsRegular() || meta.Size() > 16384 {
		return errors.New("invalid signature sidecar")
	}
	sig, err := os.ReadFile(file + ".sig")
	if err != nil {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return k.Verify(f, string(sig), v, filepath.Base(file))
}
