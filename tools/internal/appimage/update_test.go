package appimage

import (
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
)

func TestAppImageControl(t *testing.T) {
	for _, arch := range []string{"amd64", "aarch64"} {
		for _, v := range []string{"0.4.4", "0.5.0-rc.1"} {
			name := "DezirClip-MyGo_" + v + "_" + arch + ".AppImage"
			u, e := Metadata(name, "v"+v)
			if e != nil || strings.Contains(u.Info, "updater-channels/") != strings.Contains(v, "-") || !strings.HasSuffix(u.Info, arch+".AppImage.zsync") {
				t.Fatal(u, e)
			}
			image := make([]byte, 4096)
			copy(image, "\x7fELF\x02\x01\x01\x00AI\x02")
			le := binary.LittleEndian
			le.PutUint16(image[18:], u.Machine)
			le.PutUint64(image[40:], 2048)
			le.PutUint16(image[58:], 64)
			le.PutUint16(image[60:], 3)
			le.PutUint16(image[62:], 1)
			names := image[2048+64:]
			le.PutUint32(names[4:], 3)
			le.PutUint64(names[24:], 1500)
			le.PutUint64(names[32:], 64)
			copy(image[1500:], "\x00.upd_info\x00")
			field := image[2048+2*64:]
			le.PutUint32(field, 1)
			le.PutUint32(field[4:], 1)
			le.PutUint64(field[24:], 128)
			le.PutUint64(field[32:], 1024)
			copy(image[128:], u.Info)
			control := []byte(fmt.Sprintf("zsync: 0.6.2\nFilename: %s\nMTime: sample\nBlocksize: 4096\nLength: 4096\nURL: %s\nSHA-1: %x\nHash-Lengths: 2,3,5\n\n12345678", name, u.URL, sha1.Sum(image)))
			if err := Verify(name, "v"+v, image, control); err != nil {
				t.Fatal(err)
			}
			for _, b := range [][]byte{control[1:], control[:len(control)-1], append([]byte("MTime: duplicate\n"), control...)} {
				if Verify(name, "v"+v, image, b) == nil {
					t.Fatal("accepted bad control")
				}
			}
			for _, i := range []int{4, 9, 18, 46, 58, 128, 2048 + 128 + 4, len(image) - 1} {
				image[i] ^= 1
				if Verify(name, "v"+v, image, control) == nil {
					t.Fatalf("accepted modification at %d", i)
				}
				image[i] ^= 1
			}
		}
	}
	for _, name := range []string{"DezirClip_0.4.4_amd64.AppImage", "DezirClip-MyGo_0.4.3_amd64.AppImage", "DezirClip-MyGo_0.4.4_arm64.AppImage"} {
		if _, err := Metadata(name, "v0.4.4"); err == nil {
			t.Fatal(name)
		}
	}
}
