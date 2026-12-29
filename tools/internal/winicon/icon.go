// Package winicon emits a deterministic COFF .rsrc for the Go linker.
package winicon

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var le = binary.LittleEndian

// Object bundles RT_ICON images and one RT_GROUP_ICON. Every data RVA
// gets an architecture-specific relocation against the single .rsrc symbol.
func Object(icon []byte, arch string) ([]byte, error) {
	var machine, relocation uint16
	switch arch {
	case "amd64":
		machine, relocation = 0x8664, 3
	case "arm64":
		machine, relocation = 0xaa64, 2
	default:
		return nil, fmt.Errorf("unsupported Windows arch %q", arch)
	}
	if len(icon) < 6 || le.Uint32(icon) != 0x10000 {
		return nil, errors.New("invalid ICO header")
	}
	count := int(le.Uint16(icon[4:]))
	if count < 1 || count > 256 || len(icon) < 6+count*16 {
		return nil, errors.New("invalid image directory")
	}
	group := append([]byte(nil), icon[:6]...)
	var images [][]byte
	size := 0
	for i := range count {
		d := icon[6+i*16:][:16]
		start, n := int(le.Uint32(d[12:])), int(le.Uint32(d[8:]))
		if d[3] != 0 || n <= 0 || start < 6+16*count || n > len(icon)-start || n > 64<<20-size {
			return nil, fmt.Errorf("invalid image %d bounds", i)
		}
		size += n
		group = append(group, d[:12]...)
		group = le.AppendUint16(group, uint16(i+1))
		images = append(images, icon[start:start+n])
	}
	var data, relocs []byte
	alloc := func(n int) int {
		for len(data)%4 != 0 {
			data = append(data, 0)
		}
		at := len(data)
		data = append(data, make([]byte, n)...)
		return at
	}
	dir := func(n int) int {
		pos := alloc(16 + 8*n)
		le.PutUint16(data[pos+14:], uint16(n))
		return pos + 16
	}
	entry := func(pos, id, child int) {
		le.PutUint32(data[pos:], uint32(id))
		le.PutUint32(data[pos+4:], uint32(child-16)|0x80000000)
	}
	root := dir(2)
	for i, kind := range []int{3, 14} {
		if kind == 14 {
			images = [][]byte{group}
		}
		table := dir(len(images))
		entry(root+i*8, kind, table)
		for j, image := range images {
			lang := dir(1)
			entry(table+j*8, j+1, lang)
			leaf := alloc(16)
			le.PutUint32(data[lang+4:], uint32(leaf))
			offset := alloc(len(image))
			copy(data[offset:], image)
			le.PutUint32(data[leaf:], uint32(offset))
			le.PutUint32(data[leaf+4:], uint32(len(image)))
			relocs = le.AppendUint32(relocs, uint32(leaf))
			relocs = le.AppendUint32(relocs, 0)
			relocs = le.AppendUint16(relocs, relocation)
		}
	}
	const raw = 20 + 40
	header := make([]byte, raw)
	le.PutUint16(header, machine)
	le.PutUint16(header[2:], 1)
	le.PutUint32(header[8:], uint32(raw+len(data)+len(relocs)))
	le.PutUint32(header[12:], 1)
	section := header[20:]
	copy(section, ".rsrc")
	le.PutUint32(section[16:], uint32(len(data)))
	le.PutUint32(section[20:], raw)
	le.PutUint32(section[24:], uint32(raw+len(data)))
	le.PutUint16(section[32:], uint16(count+1))
	le.PutUint32(section[36:], 0x40000040)
	sym := make([]byte, 18)
	copy(sym, ".rsrc")
	le.PutUint16(sym[12:], 1)
	sym[16] = 3
	out := append(header, data...)
	out = append(out, relocs...)
	out = append(out, sym...)
	return le.AppendUint32(out, 4), nil
}

func Write(root, arch, out string) error {
	icon, e := os.ReadFile(filepath.Join(root, "packaging/icons/icon.ico"))
	if e != nil {
		return e
	}
	payload, e := Object(icon, arch)
	if e != nil {
		return e
	}
	file, e := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if e != nil {
		return e
	}
	_, e = file.Write(payload)
	if e = errors.Join(e, file.Close()); e != nil {
		return errors.Join(e, os.Remove(out))
	}
	return nil
}
