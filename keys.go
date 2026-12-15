package san_e2e

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp/kb"
)

type modifierKey struct {
	bit  kb.Modifier
	key  string
	code string
	vk   int64
}

var modifierKeys = map[string]modifierKey{
	"control": {kb.ModifierCtrl, "Control", "ControlLeft", 17},
	"ctrl":    {kb.ModifierCtrl, "Control", "ControlLeft", 17},
	"shift":   {kb.ModifierShift, "Shift", "ShiftLeft", 16},
	"alt":     {kb.ModifierAlt, "Alt", "AltLeft", 18},
	"meta":    {kb.ModifierMeta, "Meta", "MetaLeft", 91},
	"command": {kb.ModifierMeta, "Meta", "MetaLeft", 91},
	"cmd":     {kb.ModifierMeta, "Meta", "MetaLeft", 91},
}

var keyAliases = map[string]string{
	"esc": "Escape", "return": "Enter", "space": " ", "del": "Delete",
	"up": "ArrowUp", "down": "ArrowDown", "left": "ArrowLeft", "right": "ArrowRight",
	"plus": "+",
}

// namedKeys maps a DOM key name ("Enter", "F8", "ArrowDown") to its key.
var namedKeys = func() map[string]*kb.Key {
	m := map[string]*kb.Key{}
	for r, k := range kb.Keys {
		if utf8.RuneCountInString(k.Key) <= 1 {
			continue
		}
		if old, ok := m[strings.ToLower(k.Key)]; ok && old.Code < k.Code {
			continue // keep one, deterministically
		}
		_ = r
		m[strings.ToLower(k.Key)] = k
	}
	return m
}()

// keyEvents turns "Control+Shift+A", "F8" or "Enter" into the events that a
// real keyboard sends: the modifiers down, the key down (with its text when it
// types one), the key up, the modifiers up.
func keyEvents(spec string) ([]input.DispatchKeyEventParams, error) {
	parts := strings.Split(spec, "+")
	if strings.HasSuffix(spec, "++") || spec == "+" { // the "+" key itself
		parts = append(strings.Split(strings.TrimSuffix(spec, "++"), "+"), "+")
		if spec == "+" {
			parts = []string{"+"}
		}
	}
	name := parts[len(parts)-1]
	if name == "" {
		return nil, fmt.Errorf("invalid key %q", spec)
	}
	var mods []modifierKey
	var bits kb.Modifier
	for _, m := range parts[:len(parts)-1] {
		mk, ok := modifierKeys[strings.ToLower(m)]
		if !ok {
			return nil, fmt.Errorf("unknown modifier %q in %q (use Control, Shift, Alt, Meta)", m, spec)
		}
		mods = append(mods, mk)
		bits |= mk.bit
	}
	shortcut := bits&(kb.ModifierCtrl|kb.ModifierAlt|kb.ModifierMeta) != 0

	var k *kb.Key
	if a, ok := keyAliases[strings.ToLower(name)]; ok {
		name = a
	}
	if utf8.RuneCountInString(name) == 1 {
		r, _ := utf8.DecodeRuneInString(name)
		if unicode.IsLetter(r) {
			if bits&kb.ModifierShift != 0 {
				r = unicode.ToUpper(r)
			} else if shortcut {
				r = unicode.ToLower(r)
			}
		}
		k = kb.Keys[r]
		if k == nil {
			return nil, fmt.Errorf("unknown key %q", name)
		}
	} else {
		k = namedKeys[strings.ToLower(name)]
		if k == nil {
			return nil, fmt.Errorf("unknown key %q in %q (use DOM key names: Enter, Tab, Escape, F8, ArrowDown, ...)", name, spec)
		}
	}

	var evs []input.DispatchKeyEventParams
	var down kb.Modifier
	for _, m := range mods {
		down |= m.bit
		evs = append(evs, input.DispatchKeyEventParams{
			Type: kb.KeyRawDown, Key: m.key, Code: m.code,
			WindowsVirtualKeyCode: m.vk, NativeVirtualKeyCode: m.vk, Modifiers: int64(down),
		})
	}
	ev := input.DispatchKeyEventParams{
		Key: k.Key, Code: k.Code, Modifiers: int64(bits),
		WindowsVirtualKeyCode: k.Windows, NativeVirtualKeyCode: k.Native,
	}
	if k.Print && !shortcut {
		ev.Type = kb.KeyDown
		ev.Text, ev.UnmodifiedText = k.Text, k.Unmodified
	} else {
		ev.Type = kb.KeyRawDown
		if shortcut && bits&kb.ModifierCtrl != 0 && strings.EqualFold(k.Key, "a") {
			ev.Commands = []string{"selectAll"}
		}
	}
	evs = append(evs, ev)
	up := ev
	up.Type, up.Text, up.UnmodifiedText, up.Commands = kb.KeyUp, "", "", nil
	evs = append(evs, up)
	for i := len(mods) - 1; i >= 0; i-- {
		m := mods[i]
		down &^= m.bit
		evs = append(evs, input.DispatchKeyEventParams{
			Type: kb.KeyUp, Key: m.key, Code: m.code,
			WindowsVirtualKeyCode: m.vk, NativeVirtualKeyCode: m.vk, Modifiers: int64(down),
		})
	}
	return evs, nil
}
