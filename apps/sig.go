// Package apps finds the programs that are running and closes the ones an active
// list blocks (macOS). It does not stop a blocked app from starting, but closes it the
// next time the running programs are looked at (service.AppInterval). Santa, when it is
// installed, stops the start too (service.Santa).
package apps

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Identity is what a program's code signature says it is. It is read, not
// verified: to close a program that is running, its claim is enough.
type Identity struct {
	ID    string // signing identifier, such as com.apple.Safari
	Team  string // team ID, empty for Apple's own programs and ad hoc signatures
	AdHoc bool   // signed without a certificate
	Apple bool   // no team, not ad hoc, and inside /System, where only Apple can put programs
}

// Code signature structures, from Apple's cs_blobs.h. All big endian.
const (
	lcCodeSignature   = 0x1d
	magicEmbedded     = 0xfade0cc0
	magicCodeDir      = 0xfade0c02
	slotCodeDirectory = 0
	csAdHoc           = 0x2
	versionTeamOffset = 0x20200
	maxSignatureSize  = 16 << 20
)

// ReadIdentity reads the code signature of a Mach-O program, thin or universal.
// The path is followed through symbolic links first, so Safari's link in
// /Applications counts as the program in /System it points to.
func ReadIdentity(path string) (Identity, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Identity{}, err
	}
	f, err := os.Open(real)
	if err != nil {
		return Identity{}, err
	}
	defer f.Close()
	var sig []byte
	if fat, ferr := macho.NewFatFile(f); ferr == nil {
		arch := fat.Arches[0]
		for _, a := range fat.Arches {
			if (runtime.GOARCH == "arm64" && a.Cpu == macho.CpuArm64) || (runtime.GOARCH == "amd64" && a.Cpu == macho.CpuAmd64) {
				arch = a
			}
		}
		sig, err = signatureOf(arch.File, io.NewSectionReader(f, int64(arch.Offset), int64(arch.Size)))
	} else {
		thin, terr := macho.NewFile(f)
		if terr != nil {
			return Identity{}, fmt.Errorf("%s: not a Mach-O program", path)
		}
		sig, err = signatureOf(thin, f)
	}
	if err != nil {
		return Identity{}, err
	}
	id, err := parseSignature(sig)
	if err != nil {
		return Identity{}, err
	}
	id.Apple = id.Team == "" && !id.AdHoc && strings.HasPrefix(real, "/System/")
	return id, nil
}

// signatureOf returns the embedded signature blob of one architecture.
func signatureOf(m *macho.File, r io.ReaderAt) ([]byte, error) {
	for _, l := range m.Loads {
		raw := l.Raw()
		if len(raw) < 16 || m.ByteOrder.Uint32(raw[0:4]) != lcCodeSignature {
			continue
		}
		off, size := m.ByteOrder.Uint32(raw[8:12]), m.ByteOrder.Uint32(raw[12:16])
		if size == 0 || size > maxSignatureSize {
			return nil, errors.New("signature of an odd size")
		}
		buf := make([]byte, size)
		if _, err := r.ReadAt(buf, int64(off)); err != nil {
			return nil, err
		}
		return buf, nil
	}
	return nil, errors.New("no code signature")
}

// parseSignature reads the identifier and team ID from the code directory.
func parseSignature(sig []byte) (Identity, error) {
	be := binary.BigEndian
	if len(sig) < 12 || be.Uint32(sig[0:4]) != magicEmbedded {
		return Identity{}, errors.New("not an embedded signature")
	}
	count := be.Uint32(sig[8:12])
	for i := uint32(0); i < count; i++ {
		at := 12 + 8*int(i)
		if at+8 > len(sig) {
			break
		}
		if be.Uint32(sig[at:at+4]) != slotCodeDirectory {
			continue
		}
		off := int(be.Uint32(sig[at+4 : at+8]))
		if off+44 > len(sig) {
			return Identity{}, errors.New("code directory outside the signature")
		}
		cd := sig[off:]
		if be.Uint32(cd[0:4]) != magicCodeDir {
			return Identity{}, errors.New("not a code directory")
		}
		length := int(be.Uint32(cd[4:8]))
		if length > len(cd) || length < 44 {
			return Identity{}, errors.New("code directory of an odd length")
		}
		cd = cd[:length]
		version, flags := be.Uint32(cd[8:12]), be.Uint32(cd[12:16])
		id := Identity{ID: cstring(cd, be.Uint32(cd[20:24])), AdHoc: flags&csAdHoc != 0}
		if version >= versionTeamOffset && len(cd) >= 52 {
			if team := be.Uint32(cd[48:52]); team != 0 {
				id.Team = cstring(cd, team)
			}
		}
		if id.ID == "" {
			return Identity{}, errors.New("code directory without an identifier")
		}
		return id, nil
	}
	return Identity{}, errors.New("no code directory")
}

func cstring(b []byte, off uint32) string {
	if int(off) >= len(b) {
		return ""
	}
	s := b[off:]
	if end := bytes.IndexByte(s, 0); end >= 0 {
		s = s[:end]
	}
	return string(s)
}
