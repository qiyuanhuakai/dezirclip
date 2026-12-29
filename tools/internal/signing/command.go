package signing

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/output"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/version"
)

// Command signs one platform group in memory or verifies files read-only.
// Rehearsal only emits the public half of a fresh key pair.
func Command(root string, args []string, verify bool) error {
	fs := flag.NewFlagSet("signature", flag.ContinueOnError)
	var rehearsal, public, tag string
	fs.StringVar(&public, "public-key", "", "expected base64 public key file")
	if !verify {
		fs.StringVar(&rehearsal, "rehearsal-public-key", "", "generate a disposable key and save only its public part")
	}
	fs.StringVar(&tag, "version", "", "expected version, defaults to the checkout version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 || public != "" && rehearsal != "" {
		return errors.New("supply at least one file and at most one key option")
	}
	v, err := version.Run(root, "", false)
	if err != nil {
		return err
	}
	if tag != "" {
		v, err = version.Parse(tag)
		if err != nil {
			return err
		}
	}
	keyText, err := Config(root)
	if err != nil {
		return err
	}
	releaseKey, err := Public(keyText)
	if err != nil {
		return err
	}
	key := releaseKey
	if public != "" {
		buf, err := os.ReadFile(public)
		if err != nil {
			return err
		}
		key, err = Public(string(buf))
		if err != nil {
			return err
		}
	}
	var signer Signer
	if !verify {
		if rehearsal != "" {
			if os.Getenv("TAURI_SIGNING_PRIVATE_KEY") != "" || os.Getenv("TAURI_SIGNING_PRIVATE_KEY_PASSWORD") != "" {
				return errors.New("rehearsal must not receive release credentials")
			}
			signer, err = Disposable()
			if err != nil {
				return err
			}
			key = signer.Public()
			if key.Equal(releaseKey) {
				return errors.New("release key in rehearsal")
			}
		} else {
			if os.Getenv("GITHUB_ACTIONS") == "true" && (os.Getenv("GITHUB_EVENT_NAME") != "push" || os.Getenv("GITHUB_REF") != "refs/tags/v"+v.Version || !key.Equal(releaseKey)) {
				return errors.New("release signing requires the matching tag and key")
			}
			signer, err = FromEnvironment(key)
			if err != nil {
				return err
			}
		}
	}
	var dir string
	var files []output.File
	for _, file := range fs.Args() {
		name := filepath.Base(file)
		info, err := os.Lstat(file)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() < 1 || strings.HasSuffix(name, ".sig") {
			return fmt.Errorf("invalid artifact %s", name)
		}
		if verify {
			if err := key.VerifyFile(file, v.Version); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			continue
		}
		if dir != "" && dir != filepath.Dir(file) {
			return errors.New("sign each output directory separately")
		}
		dir = filepath.Dir(file)
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		sig, err := signer.Sign(f, v.Version, name)
		if err == nil {
			_, err = f.Seek(0, 0)
		}
		if err == nil {
			err = key.Verify(f, sig, v.Version, name)
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		files = append(files, output.File{Name: name + ".sig", Data: []byte(sig)})
	}
	if !verify {
		if rehearsal != "" {
			if err := output.Apply(filepath.Dir(rehearsal), []output.File{{Name: filepath.Base(rehearsal), Data: []byte(key.Encoded())}}, false); err != nil {
				return err
			}
		}
		if err := output.Apply(dir, files, false); err != nil {
			return err
		}
	}
	fmt.Printf("{\"version\":%q,\"verified\":%d}\n", v.Version, fs.NArg())
	return nil
}
