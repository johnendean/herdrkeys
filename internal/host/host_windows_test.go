package host

import (
	"testing"
	"unsafe"
)

func TestAnInputIsTheSizeWindowsExpects(t *testing.T) {
	// SendInput is told the size of each INPUT and refuses any other: 40
	// bytes on 64-bit Windows.
	if size := unsafe.Sizeof(keybdInput{}); size != 40 {
		t.Fatalf("INPUT is %d bytes", size)
	}
}
