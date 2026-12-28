package main

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// machO is a small Mach-O: a __LINKEDIT segment, then body, and a signature if
// one is given. Room is left for the signature's load command, as linkers do.
func machO(body, signature []byte) []byte {
	const room = 128
	le := binary.LittleEndian
	b := make([]byte, machoHeaderSize+room)
	le.PutUint32(b, machoMagic64)
	le.PutUint32(b[16:], 1)
	le.PutUint32(b[20:], 72)
	seg := b[machoHeaderSize:]
	le.PutUint32(seg, lcSegment64)
	le.PutUint32(seg[4:], 72)
	copy(seg[8:], "__LINKEDIT")
	le.PutUint64(seg[40:], uint64(len(b)))
	b = append(b, body...)
	if signature != nil {
		for len(b)%signatureAligned != 0 {
			b = append(b, 0)
		}
		le.PutUint32(b[16:], 2)
		le.PutUint32(b[20:], 72+16)
		sig := b[machoHeaderSize+72:]
		le.PutUint32(sig, lcCodeSignature)
		le.PutUint32(sig[4:], 16)
		le.PutUint32(sig[8:], uint32(len(b)))
		le.PutUint32(sig[12:], uint32(len(signature)))
		b = append(b, signature...)
	}
	size := uint64(len(b) - machoHeaderSize - room)
	le.PutUint64(b[machoHeaderSize+48:], size)
	le.PutUint64(b[machoHeaderSize+32:], size) // signers round this differently
	return b
}

func TestASignedReleaseIsComparedWithoutItsSignature(t *testing.T) {
	signed := machO([]byte("program"), []byte("a signature"))
	for name, built := range map[string][]byte{
		"unsigned":        machO([]byte("program"), nil),
		"signed by Go":    machO([]byte("program"), []byte("ad hoc")),
		"signed the same": signed,
	} {
		if err := sameBuild(signed, built, true); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestARefusedRelease(t *testing.T) {
	built := machO([]byte("program"), nil)
	signed := machO([]byte("program"), []byte("a signature"))
	header := bytes.Clone(signed)
	header[4] ^= 1
	for name, released := range map[string][]byte{
		"another program":      machO([]byte("pr0gram"), []byte("a signature")),
		"another header":       header,
		"unsigned":             built,
		"data after signature": append(bytes.Clone(signed), 'x'),
		"cut short":            signed[:40],
		"not a Mach-O":         []byte("#!/bin/sh"),
	} {
		if err := sameBuild(released, built, true); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if sameBuild([]byte("a"), []byte("b"), false) == nil {
		t.Error("a Windows binary must match exactly")
	}
}
