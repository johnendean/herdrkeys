package main

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// Offsets and commands from <mach-o/loader.h>, 64-bit little-endian.
const (
	machoMagic64     = 0xfeedfacf
	machoHeaderSize  = 32
	lcSegment64      = 0x19
	lcCodeSignature  = 0x1d
	machoPageSize    = 0x4000
	signatureAligned = 16
)

// withoutSignature is a Mach-O binary with its code signature taken out, and
// whether it had one. What is left is the same whoever signed it, or if no one
// did, so a signed release can be compared with a fresh build (ADR 0025).
//
// Only what signing changes is normalised: the signature, the load command
// that points to it, and the size of the segment holding it. Any other
// difference survives, including bytes hidden after the signature, which are
// refused.
func withoutSignature(file []byte) ([]byte, bool, error) {
	b := bytes.Clone(file)
	le := binary.LittleEndian
	if len(b) < machoHeaderSize || le.Uint32(b) != machoMagic64 {
		return nil, false, errors.New("not a 64-bit Mach-O binary")
	}
	count, size := le.Uint32(b[16:]), le.Uint32(b[20:])
	end := machoHeaderSize + int(size)
	if end > len(b) {
		return nil, false, errors.New("load commands run past the end")
	}
	linkedit, signature := -1, -1
	at := machoHeaderSize
	for i := uint32(0); i < count; i++ {
		if at+8 > end {
			return nil, false, errors.New("load commands are cut short")
		}
		cmd, cmdSize := le.Uint32(b[at:]), int(le.Uint32(b[at+4:]))
		if cmdSize < 8 || at+cmdSize > end {
			return nil, false, errors.New("a load command has a bad size")
		}
		switch {
		case cmd == lcSegment64 && cmdSize >= 72 && string(bytes.TrimRight(b[at+8:at+24], "\x00")) == "__LINKEDIT":
			linkedit = at
		case cmd == lcCodeSignature:
			if cmdSize != 16 || i != count-1 {
				return nil, false, errors.New("the signature's load command is not the last")
			}
			signature = at
		}
		at += cmdSize
	}
	if at != end || linkedit < 0 {
		return nil, false, errors.New("unexpected load commands")
	}

	if signature >= 0 {
		offset, length := int(le.Uint32(b[signature+8:])), int(le.Uint32(b[signature+12:]))
		if offset < end || offset+length != len(b) {
			return nil, false, errors.New("the signature is not the end of the file")
		}
		clear(b[signature : signature+16])
		le.PutUint32(b[16:], count-1)
		le.PutUint32(b[20:], size-16)
		b = b[:offset]
	}
	// Signing pads an unsigned file to where a signature may start.
	for len(b)%signatureAligned != 0 {
		b = append(b, 0)
	}
	start := le.Uint64(b[linkedit+40:])
	if start > uint64(len(b)) {
		return nil, false, errors.New("the last segment starts past the end")
	}
	fileSize := uint64(len(b)) - start
	le.PutUint64(b[linkedit+48:], fileSize)
	le.PutUint64(b[linkedit+32:], (fileSize+machoPageSize-1)/machoPageSize*machoPageSize)
	return b, signature >= 0, nil
}
