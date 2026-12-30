package signing

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MoeForge/moego/base64"
)

func TestPublicReleaseContract(t *testing.T) {
	if _, err := Config(filepath.Join("..", "..", "..")); err != nil {
		t.Fatal(err)
	}
	// Historical test vector shared with update_install_test.go.
	key := "untrusted comment: minisign public key: A49EF4746FA6E6D7\nRWTX5qZvdPSepDGWg2bz8n6ArQnBMwgQK1geVosorcbLzcunD+KJ+cYe"
	sig := "untrusted comment: signature from tauri secret key\n" +
		"RUTX5qZvdPSepPF2zsjvP/L/TQtBLRnWRvaq+4omK1UEugtQp/USrGiI1v762sDy3id3aor7bRC9ETyeot6lMHHrWoZ5hjUM1Qc=\n" +
		"trusted comment: timestamp:1791649051\tfile:payload\tversion:2.0.0\n" +
		"DDq2CLOEl5cQmC2eJRHlnZPVViOZsu1CjpPKQoei4A/XBfkDqGO0B+QMrcrHgEQ5qV3mne75tdFWhJpqUXh9AA=="
	pk, err := Public(base64.StdEncoding.EncodeToString([]byte(key)))
	if err != nil {
		t.Fatal(err)
	}
	if err = pk.Verify(strings.NewReader("test"), base64.StdEncoding.EncodeToString([]byte(sig)), "2.0.0", "payload"); err != nil {
		t.Fatal(err)
	}
}

func TestSignAndVerify(t *testing.T) {
	s, err := Disposable()
	if err != nil {
		t.Fatal(err)
	}
	other, err := Disposable()
	if err != nil {
		t.Fatal(err)
	}
	k, err := Public(s.Public().Encoded())
	if err != nil || !s.Public().Equal(k) {
		t.Fatal("public key roundtrip")
	}
	text := "fixture"
	const version = "0.5.0-rc.1"
	const name = "DezirClip-v0.5.0-rc.1-windows-x64-MyGo-setup.exe"
	sig, err := s.Sign(strings.NewReader(text), version, name)
	if err != nil {
		t.Fatal(err)
	}
	if err = k.Verify(strings.NewReader(text), sig, version, name); err != nil {
		t.Fatal(err)
	}
	if err = other.Public().Verify(strings.NewReader(text), sig, version, name); err == nil {
		t.Fatal("wrong key")
	}
	b, _ := decode(sig)
	for _, test := range []struct{ text, sig, v, file string }{
		{"tampered", sig, version, name}, {text, "", version, name}, {text, sig, "0.5.0", name},
		{text, sig, version, strings.Replace(name, "x64", "arm64", 1)}, {text, sig, version, "other.dmg"},
		{text, base64.StdEncoding.EncodeToString(bytes.Replace(b, []byte("timestamp:"), []byte("timestamp:9"), 1)), version, name},
		{text, base64.StdEncoding.EncodeToString(append(b, []byte("\nextra")...)), version, name},
	} {
		if k.Verify(strings.NewReader(test.text), test.sig, test.v, test.file) == nil {
			t.Fatalf("invalid signature accepted for %s", test.file)
		}
	}
	fields := "file:" + name + "\tversion:" + version
	for _, comment := range []string{fields + "\tversion:" + version, fields + "\tfile:" + name, "file:" + name, "version:" + version, "version:\t" + fields} {
		r, err := digest(strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		signed := base64.StdEncoding.EncodeToString(r.SignWithComments(s.private, comment, "fixture"))
		if k.Verify(strings.NewReader(text), signed, version, name) == nil {
			t.Fatal("incorrect signed binding was accepted")
		}
	}
	if _, err = s.Sign(strings.NewReader(text), version, "x\tversion:1.0.0"); err == nil {
		t.Fatal("unsafe name accepted")
	}
}

func TestRehearsalCannotUseProductionCredentials(t *testing.T) {
	dir := t.TempDir()
	fixture := filepath.Join(dir, "asset")
	if err := os.WriteFile(fixture, []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(dir, "public")
	root := filepath.Join("..", "..", "..")
	args := []string{"--rehearsal-public-key", pub, fixture}
	for _, key := range []string{"DZC_SIGNING_PRIVATE_KEY", "DZC_SIGNING_PRIVATE_KEY_PASSWORD", "TAURI_SIGNING_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY_PASSWORD"} {
		t.Setenv(key, "test-only-invalid-secret")
		if Command(root, args, false) == nil {
			t.Fatalf("%s allowed during rehearsal", key)
		}
		if err := TestClients(root, []Fixture{{}}); err == nil || !strings.Contains(err.Error(), "without signing credentials") {
			t.Fatalf("verification accepted %s", key)
		}
		if _, err := os.Stat(pub); !os.IsNotExist(err) {
			t.Fatal("partial public key")
		}
		t.Setenv(key, "")
	}
	if err := Command(root, args, false); err != nil {
		t.Fatal(err)
	}
	if err := Command(root, []string{"--public-key", pub, fixture}, true); err != nil {
		t.Fatal(err)
	}
	if err := Command(root, []string{fixture}, true); err == nil {
		t.Fatal("rehearsal accepted as release")
	}
}

func TestFrozenClientsNeverInheritSigningVariables(t *testing.T) {
	env := []string{"PATH=example", "DZC_SIGNING_PRIVATE_KEY=test", "dzc_signing_private_key_password=a=b",
		"TAURI_SIGNING_PRIVATE_KEY=old", "TAURI_SIGNING_PRIVATE_KEY_PASSWORD=", "OTHER=ok"}
	if got := strings.Join(clientEnvironment(env), ","); got != "PATH=example,OTHER=ok" {
		t.Fatal("verification environment includes a signing variable or lost unrelated values")
	}
}

func TestReleaseSignerUsesDZCEnvironment(t *testing.T) {
	fixture, err := Disposable()
	if err != nil {
		t.Fatal(err)
	}
	key, err := fixture.private.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	t.Setenv("TAURI_SIGNING_PRIVATE_KEY", "ignored-old-value")
	t.Setenv("DZC_SIGNING_PRIVATE_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("DZC_SIGNING_PRIVATE_KEY_PASSWORD", "")
	if _, err = FromEnvironment(fixture.Public()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DZC_SIGNING_PRIVATE_KEY_PASSWORD", "unexpected")
	if _, err = FromEnvironment(fixture.Public()); err == nil {
		t.Fatal("password was not read from the release environment")
	}
}
