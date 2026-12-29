package artifact

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/MoeForge/moego/regexp"
)

func Machine(data []byte, t Target) error {
	r := bytes.NewReader(data)
	switch t.OS {
	case "linux":
		f, err := elf.NewFile(r)
		if err != nil {
			return err
		}
		if f.Class == elf.ELFCLASS64 && f.Data == elf.ELFDATA2LSB && (f.Type == elf.ET_EXEC || f.Type == elf.ET_DYN) && f.Machine == map[string]elf.Machine{"x86_64": elf.EM_X86_64, "aarch64": elf.EM_AARCH64}[t.CPU] {
			return nil
		}
	case "windows":
		if !bytes.HasPrefix(data, []byte("MZ")) {
			return errors.New("expected a PE executable")
		}
		f, err := pe.NewFile(r)
		if err != nil {
			return err
		}
		_, ok := f.OptionalHeader.(*pe.OptionalHeader64)
		if ok && f.Machine == map[string]uint16{"x86_64": pe.IMAGE_FILE_MACHINE_AMD64, "aarch64": pe.IMAGE_FILE_MACHINE_ARM64}[t.CPU] {
			return nil
		}
	case "darwin":
		f, err := macho.NewFile(r)
		if err != nil {
			return err
		}
		if f.Cpu == map[string]macho.Cpu{"x86_64": macho.CpuAmd64, "aarch64": macho.CpuArm64}[t.CPU] {
			return nil
		}
	}
	return fmt.Errorf("wrong executable architecture for %s", t)
}

type versionNeed struct {
	Library string `json:"library"`
	Name    string `json:"name"`
	Weak    bool   `json:"weak"`
}

func unique(s []string) []string {
	if len(s) == 0 {
		return []string{}
	}
	slices.Sort(s)
	return slices.Compact(s)
}

var crt = regexp.MustCompile(`(?i)^(?:(?:vcruntime|msvcp|msvcr|concrt)[0-9][^/]*|api-ms-win-crt-.*|ucrtbase|msvcrt)\.dll$`)
var standaloneLibs = []string{"libc.so.6", "libm.so.6", "libgcc_s.so.1", "libdbus-1.so.3", "libpthread.so.0", "libdl.so.2", "librt.so.1", "ld-linux-x86-64.so.2", "ld-linux-aarch64.so.1"}

func compatibleGLIBC(name string) bool {
	parts := strings.Split(strings.TrimPrefix(name, "GLIBC_"), ".")
	if len(parts) < 2 {
		return false
	}
	var pair [2]int
	for i, value := range parts {
		n, err := strconv.ParseUint(value, 10, 16)
		if err != nil {
			return false
		}
		if i < 2 {
			pair[i] = int(n)
		}
	}
	return pair[0] < 2 || (pair[0] == 2 && (pair[1] < 28 || pair[1] == 28 && len(parts) == 2))
}

// Standalone verifies the actual dependency tables, including weak ELF version
// requirements and delay-loaded PE imports which ImportedSymbols does not list.
func Standalone(data []byte, t Target) (map[string]any, error) {
	if err := Machine(data, t); err != nil {
		return nil, err
	}
	info := map[string]any{"schema": 1, "platform": t.String(), "binary_sha256": Hash(data)}
	switch t.OS {
	case "windows":
		f, err := pe.NewFile(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if f.Characteristics&pe.IMAGE_FILE_DLL != 0 || f.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 {
			return nil, errors.New("expected a Windows program")
		}
		info["format"] = "PE32+"
		for _, dir := range []struct {
			index int
			name  string
		}{{1, "imports"}, {13, "delay_imports"}} {
			names, err := peImports(f, data, dir.index)
			if err != nil {
				return nil, err
			}
			for _, dll := range names {
				if crt.MatchString(dll) || strings.ContainsAny(dll, `/:\`) {
					return nil, fmt.Errorf("unexpected standalone runtime %s", dll)
				}
			}
			info[dir.name] = unique(names)
		}
	case "linux":
		f, err := elf.NewFile(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		needed, err := f.ImportedLibraries()
		if err != nil {
			return nil, err
		}
		for _, name := range needed {
			if !slices.Contains(standaloneLibs, name) {
				return nil, fmt.Errorf("unexpected standalone dependency %q", name)
			}
		}
		deps, err := f.DynamicVersionNeeds()
		if err != nil {
			return nil, err
		}
		versions := []versionNeed{}
		var glibc []string
		for _, dep := range deps {
			for _, n := range dep.Needs {
				versions = append(versions, versionNeed{dep.Name, n.Dep, n.Flags&elf.VER_FLG_WEAK != 0})
				if strings.HasPrefix(n.Dep, "GLIBC_") {
					if !compatibleGLIBC(n.Dep) {
						return nil, fmt.Errorf("requires %s, maximum is GLIBC_2.28 (including weak imports)", n.Dep)
					}
					glibc = append(glibc, n.Dep)
				}
			}
		}
		if len(needed) == 0 || len(glibc) == 0 {
			return nil, errors.New("missing ELF dynamic dependencies or GLIBC version evidence")
		}
		info["format"], info["needed"], info["versions"], info["glibc_versions"] = "ELF64", unique(needed), versions, unique(glibc)
	default:
		return nil, fmt.Errorf("standalone CLI is unavailable for %s", t)
	}
	return info, nil
}

func peImports(f *pe.File, data []byte, index int) ([]string, error) {
	h := f.OptionalHeader.(*pe.OptionalHeader64)
	if int(h.NumberOfRvaAndSizes) <= index {
		return nil, nil
	}
	dir := h.DataDirectory[index]
	if dir.VirtualAddress == 0 {
		return nil, nil
	}
	raw := func(addr uint32) []byte {
		if addr < h.SizeOfHeaders && uint64(h.SizeOfHeaders) <= uint64(len(data)) {
			return data[addr:h.SizeOfHeaders]
		}
		for _, s := range f.Sections {
			if addr < s.VirtualAddress {
				continue
			}
			delta := uint64(addr - s.VirtualAddress)
			end := uint64(s.Offset) + uint64(s.Size)
			if delta < uint64(s.Size) && end <= uint64(len(data)) {
				return data[uint64(s.Offset)+delta : end]
			}
		}
		return nil
	}
	descriptors := raw(dir.VirtualAddress)
	width, nameOffset := 20, 12
	if index == 13 {
		width, nameOffset = 32, 4
	}
	var names []string
	for i := 0; i < min(4096, int(dir.Size)/width+1) && len(descriptors) >= width; i++ {
		row := descriptors[:width]
		descriptors = descriptors[width:]
		if bytes.Equal(row, make([]byte, width)) {
			return names, nil
		}
		rva := binary.LittleEndian.Uint32(row[nameOffset:])
		if index == 13 && row[0]&1 == 0 {
			if uint64(rva) < h.ImageBase {
				return nil, errors.New("invalid PE delayed address")
			}
			rva -= uint32(h.ImageBase)
		}
		buf := raw(rva)
		n := bytes.IndexByte(buf[:min(4096, len(buf))], 0)
		if n <= 0 {
			return nil, errors.New("invalid PE import name")
		}
		names = append(names, string(buf[:n]))
	}
	return nil, errors.New("unterminated PE import table")
}
