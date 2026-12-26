package host

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/ebitengine/purego"

	"github.com/johnendean/herdrkeys/internal/chord"
)

// -- typing for a board that cannot (ADR 0017) ------------------------------
//
// Posted at the HID tap, so they arrive as if from a keyboard: Wispr Flow was
// measured opening on a synthetic Right Option in 0.21s and closing on its
// release. Posting needs Accessibility permission; without it macOS drops the
// events without a word, so CanType is asked before anything is posted.

const (
	hidTap       = 0  // kCGHIDEventTap
	flagsChanged = 12 // kCGEventFlagsChanged
	macReturn    = 36
	nonCoalesced = 0x100 // kCGEventFlagMaskNonCoalesced
)

var (
	loadOnce sync.Once
	loadErr  error

	cgPreflight      func() bool
	cgRequest        func() bool
	cgCreateKeyboard func(source uintptr, keycode uint16, down bool) uintptr
	cgSetType        func(event uintptr, kind uint32)
	cgSetFlags       func(event uintptr, flags uint64)
	cgPost           func(tap uint32, event uintptr)
	cfRelease        func(ref uintptr)
)

func load() error {
	loadOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = err
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = err
			return
		}
		purego.RegisterLibFunc(&cgPreflight, cg, "CGPreflightPostEventAccess")
		purego.RegisterLibFunc(&cgRequest, cg, "CGRequestPostEventAccess")
		purego.RegisterLibFunc(&cgCreateKeyboard, cg, "CGEventCreateKeyboardEvent")
		purego.RegisterLibFunc(&cgSetType, cg, "CGEventSetType")
		purego.RegisterLibFunc(&cgSetFlags, cg, "CGEventSetFlags")
		purego.RegisterLibFunc(&cgPost, cg, "CGEventPost")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
	})
	return loadErr
}

func post(keycode uint16, down bool, kind uint32, flags uint64) error {
	if err := load(); err != nil {
		return err
	}
	event := cgCreateKeyboard(0, keycode, down)
	if event == 0 {
		return errors.New("could not create a keyboard event")
	}
	defer cfRelease(event)
	if kind != 0 {
		cgSetType(event, kind)
	}
	cgSetFlags(event, flags)
	cgPost(hidTap, event)
	return nil
}

// press posts the chord going down in order, or coming up in reverse. A
// modifier is a flags-changed event carrying every modifier still down,
// including the device bit that says which of a pair it is -- which is how
// Flow tells Right Option from Left.
func press(c chord.Chord, down bool) error {
	var flags uint64
	order := c
	if !down {
		order = make(chord.Chord, len(c))
		for i := range c {
			order[i] = c[len(c)-1-i]
		}
		for _, k := range c {
			flags |= k.MacFlag | k.MacDevice
		}
	}
	for _, k := range order {
		if k.MacFlag == 0 {
			if err := post(k.MacCode, down, 0, flags|nonCoalesced); err != nil {
				return err
			}
			continue
		}
		if down {
			flags |= k.MacFlag | k.MacDevice
		} else {
			flags &^= k.MacDevice
			if !stillHeld(order, k) {
				flags &^= k.MacFlag
			}
		}
		if err := post(k.MacCode, down, flagsChanged, flags|nonCoalesced); err != nil {
			return err
		}
	}
	return nil
}

// stillHeld reports whether a modifier sharing k's flag is still down after
// k comes up -- left and right Shift held together, say.
func stillHeld(releasing chord.Chord, k chord.Key) bool {
	after := false
	for _, other := range releasing {
		if other.Name == k.Name {
			after = true
			continue
		}
		if after && other.MacFlag == k.MacFlag {
			return true
		}
	}
	return false
}

func typeReturn() error {
	if err := post(macReturn, true, 0, nonCoalesced); err != nil {
		return err
	}
	return post(macReturn, false, 0, nonCoalesced)
}

// CanType reports whether this process may post events.
func (t *Typist) CanType() bool { return load() == nil && cgPreflight() }

// CanTypeAfresh reports whether a process started now could type.
//
// Not the same question as CanType: a process that started without the
// permission is not told when it is granted, so only a new one can say. The
// new one is this binary, asked with `can-type`.
func (t *Typist) CanTypeAfresh() bool {
	self := t.Self
	if self == "" {
		var err error
		if self, err = os.Executable(); err != nil {
			return false
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, self, "can-type").Run() == nil
}

// Ask asks macOS for the permission, which shows the user a dialog.
func (t *Typist) Ask() {
	if load() == nil {
		cgRequest()
	}
}

// Who is what to allow in System Settings.
func (t *Typist) Who() string {
	self, _ := os.Executable()
	return self + " in System Settings > Privacy & Security > Accessibility"
}

// LetForeground does nothing on macOS: an app may bring itself forward.
func LetForeground() {}
