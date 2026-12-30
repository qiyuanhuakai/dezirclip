package acceptance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/bundle"
)

func init() { testPackages = windowsPackages }

func windowsPackages(job *packageTest) error {
	if err := disposableWindows(); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(os.Getenv("RUNNER_TEMP"), "dzc-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	setup, err := job.current.member("-setup.exe")
	if err != nil {
		return err
	}
	job.bin, err = bundle.InstallerPayload(setup, filepath.Join(tmp, "candidate"))
	if err != nil {
		return err
	}
	return job.installer(setup, job)
}

func (job *packageTest) upgrade(setup, root string, old Packages) error {
	fmt.Fprintln(os.Stderr, "Checking installed Native upgrade from", old.Version)
	p, err := scratch()
	if err != nil {
		return err
	}
	defer p.close()
	// The registration uses the real disposable runner profile. Only the
	// isolated synthetic history and application settings belong to this test.
	c := &cliCheck{s: job.suite, p: p, helper: job.fixture}
	archive, err := old.member("-setup.exe")
	if err != nil {
		return err
	}
	previous, err := bundle.InstallerPayload(archive, filepath.Join(p.dir, "old"))
	if err != nil {
		return err
	}
	verify := func(stage string, spec Packages) error {
		if err := registration(root, spec.Version); err != nil {
			return err
		}
		if err := bundle.Compare(stage, root, false); err != nil {
			return err
		}
		c.packageInfo(root, filepath.Join(root, "dzc-desktop.exe"), spec, job.target)
		return c.first
	}
	if err = job.setup(archive, false); err != nil {
		return fmt.Errorf("install stable baseline: %w", err)
	}
	if err = verify(previous, old); err != nil {
		return err
	}
	c.beginUpgrade()
	if c.first != nil {
		return c.first
	}
	keep := filepath.Join(root, "preserve-"+old.Version+".txt")
	if err = os.WriteFile(keep, []byte(retainedMarker), 0600); err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		if err = job.setup(setup, false); err != nil {
			return fmt.Errorf("candidate installation %d: %w", i+1, err)
		}
		if err = verify(job.bin, job.current); err != nil {
			return err
		}
		c.retained(true)
		if c.first != nil {
			return c.first
		}
		if i == 0 {
			c.afterUpgrade(old.Version)
			if c.first != nil {
				return c.first
			}
			if err = job.heldFile(root, setup, "dzc-service.exe"); err != nil {
				return err
			}
			if err = verify(job.bin, job.current); err != nil {
				return err
			}
		}
	}
	if err = job.setup(filepath.Join(root, "uninstall.exe"), false, "_?="+root); err != nil {
		return fmt.Errorf("uninstall repaired candidate: %w", err)
	}
	if err = registration("", ""); err != nil {
		return err
	}
	files, err := bundle.Members(job.bin)
	if err != nil {
		return err
	}
	for _, n := range files {
		if _, err = os.Lstat(filepath.Join(root, n)); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("uninstall left %s", n)
		}
	}
	if string(c.read(keep)) != retainedMarker {
		return errors.New("user file removed by uninstall")
	}
	c.retained(false)
	return c.first
}
