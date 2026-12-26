package host

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/johnendean/herdrkeys/internal/chord"
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procSendInput          = user32.NewProc("SendInput")
	procKeybdEvent         = user32.NewProc("keybd_event")
	procAllowSetForeground = user32.NewProc("AllowSetForegroundWindow")
)

const (
	inputKeyboard    = 1
	keyEventKeyUp    = 0x0002
	keyEventExtended = 0x0001
	vkReturn         = 0x0D
	vkMenu           = 0x12
)

// keybdInput is KEYBDINPUT inside an INPUT, laid out for 64-bit Windows:
// a DWORD type, padding to the union's alignment, and the union sized to its
// largest member (MOUSEINPUT, 32 bytes).
type keybdInput struct {
	typ       uint32
	_         uint32
	vk        uint16
	scan      uint16
	flags     uint32
	time      uint32
	extraInfo uintptr
	_         [8]byte
}

// The right-hand modifiers and the Windows keys are extended keys: sent
// without the flag, Right Ctrl arrives as Left Ctrl.
var extended = map[uint16]bool{0xA3: true, 0xA5: true, 0x5B: true, 0x5C: true}

func send(inputs []keybdInput) error {
	if len(inputs) == 0 {
		return nil
	}
	n, _, err := procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	if int(n) != len(inputs) {
		return fmt.Errorf("SendInput: %v", err)
	}
	return nil
}

func key(vk uint16, down bool) keybdInput {
	in := keybdInput{typ: inputKeyboard, vk: vk}
	if !down {
		in.flags |= keyEventKeyUp
	}
	if extended[vk] {
		in.flags |= keyEventExtended
	}
	return in
}

// press holds every key of the chord down in order, or lets them go in
// reverse. SendInput needs no permission, so the CN001 types on Windows with
// nothing to grant -- though Windows will not let it type into a window
// running as administrator.
func press(c chord.Chord, down bool) error {
	var inputs []keybdInput
	if down {
		for _, k := range c {
			inputs = append(inputs, key(k.VK, true))
		}
	} else {
		for i := len(c) - 1; i >= 0; i-- {
			inputs = append(inputs, key(c[i].VK, false))
		}
	}
	return send(inputs)
}

func typeReturn() error {
	return send([]keybdInput{key(vkReturn, true), key(vkReturn, false)})
}

// CanType: SendInput needs no permission on Windows.
func (t *Typist) CanType() bool       { return true }
func (t *Typist) CanTypeAfresh() bool { return true }
func (t *Typist) Ask()                {}
func (t *Typist) Who() string         { return "nothing: Windows needs no permission to type" }

// LetForeground lets the Herdr app bring its window forward when it is
// asked to (ADR 0023).
//
// Windows lets a background process take the foreground only in narrow
// cases, and the app raising itself at the daemon's request is not one. A
// process that has just sent input may, and may pass the right on: so tap
// Alt -- harmless on its own, and the standard way round the lock -- then
// allow any process to take the foreground.
func LetForeground() {
	procKeybdEvent.Call(vkMenu, 0, keyEventExtended, 0)
	procKeybdEvent.Call(vkMenu, 0, keyEventExtended|keyEventKeyUp, 0)
	procAllowSetForeground.Call(uintptr(0xFFFFFFFF)) // ASFW_ANY
}
