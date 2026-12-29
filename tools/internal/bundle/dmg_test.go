package bundle

import (
	"os"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

func TestPlist(t *testing.T) {
	b := []byte(`<plist><dict>
 <key>CFBundleIdentifier</key><string>io.github.qiyuanhuakai.dezirclip.mygo</string>
 <key>CFBundleExecutable</key><string>DezirClip</string>
 <key>CFBundlePackageType</key><string>APPL</string>
 <key>LSMinimumSystemVersion</key><string>13.0</string>
 <key>CFBundleVersion</key><string>0.5.0</string>
 <key>CFBundleShortVersionString</key><string>0.5.0</string>
 <key>DezirClipCoreVersion</key><string>0.5.0-rc.1</string>
 <key>DezirClipSource</key><string>source</string>
 </dict></plist>`)
	if err := checkPlist(b, "0.5.0-rc.1", "source"); err != nil {
		t.Fatal(err)
	}
	if err := checkPlist(b, "0.5.0-rc.1", "another"); err == nil {
		t.Fatal("wrong revision accepted")
	}
}
func TestFrozenDMG(t *testing.T) {
	dmg := os.Getenv("DZC_TEST_DMG_044")
	if dmg == "" {
		t.Skip("optional local historical DMG")
	}
	target, _ := artifact.Parse("darwin-x86_64")
	if e := VerifyDMG(dmg, target, "0.4.4", "8f73703a6de21cdb4dae2457a0b2f0e796660eac"); e != nil {
		t.Fatal(e)
	}
}
