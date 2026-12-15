package san_e2e

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// backoff is the wait between two attempts of an action or an assertion.
var backoff = []time.Duration{0, 20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond}

// minAttempt is the least time one attempt gets, even when the timeout ends
// sooner: on a loaded machine a single round trip to the page can take
// longer than a short timeout, and an attempt cut in the middle says nothing
// about the page. The timeout is checked between attempts, so a step can
// overrun it by at most one attempt.
const minAttempt = 2 * time.Second

// poll calls try until it is done, returns a fatal error or the timeout ends.
// Every attempt runs in a context of base. It returns the last reason try
// gave for not being done.
func poll(base context.Context, timeout time.Duration, try func(ctx context.Context) (done bool, why string, err error)) (string, error) {
	deadline := time.Now().Add(timeout)
	last := ""
	for i := 0; ; i++ {
		ctx, cancel := context.WithTimeout(base, max(time.Until(deadline), minAttempt))
		done, why, err := try(ctx)
		cut := ctx.Err() != nil
		cancel()
		if err != nil && isFatal(err) {
			return why, err
		}
		if done && err == nil {
			return "", nil
		}
		if base.Err() != nil {
			return last, base.Err()
		}
		if !cut { // a reason from a call cut by the deadline says nothing
			if err != nil {
				why = err.Error()
			}
			if why != "" {
				last = why
			}
		}
		left := time.Until(deadline)
		if left <= 0 {
			return last, context.DeadlineExceeded
		}
		d := backoff[min(i, len(backoff)-1)]
		if strings.Contains(why, "detached") {
			d = 0 // re-rendered: look again at once
		}
		select {
		case <-base.Done():
			return last, base.Err()
		case <-time.After(min(d, left)):
		}
	}
}

// withElement resolves l in a fresh object group and runs fn with exactly one
// matching element (strict) or reports why there is none.
func (l Locator) withElement(ctx context.Context, fn func(r *resolution) (bool, string, error)) (bool, string, error) {
	group := "san_e2e_" + strconv.FormatInt(groupSeq.Add(1), 10)
	defer releaseGroup(l.p.ctx, group)
	r, err := l.resolve(ctx, group)
	if err != nil {
		return false, "", err
	}
	if r.info.Count == 0 {
		return false, l.noMatch(r.info), nil
	}
	if r.info.Count > 1 {
		return false, "", fatalf("strict mode: %s matched %d elements:\n%s\n  use .First(), .Nth(i) or a narrower locator",
			l, r.info.Count, list(r.info.Matches, r.info.Count))
	}
	return fn(r)
}

func (l Locator) noMatch(info resolveInfo) string {
	if info.HiddenCount == 0 {
		return "no element matches " + l.String()
	}
	return fmt.Sprintf("no visible element matches %s; %d hidden:\n%s", l, info.HiddenCount, list(info.Hidden, info.HiddenCount))
}

func list(items []string, total int) string {
	var b strings.Builder
	for i, s := range items {
		fmt.Fprintf(&b, "    %d) %s\n", i+1, s)
	}
	if total > len(items) {
		fmt.Fprintf(&b, "    ... and %d more\n", total-len(items))
	}
	return strings.TrimRight(b.String(), "\n")
}

// act runs an action with auto-wait and fails the test when it cannot.
func (l Locator) act(name string, try func(ctx context.Context, r *resolution) (bool, string, error)) {
	l.p.t.Helper()
	if err := l.run(name, try); err != nil {
		l.p.t.Fatalf("san_e2e: %v", err)
	}
}

func (l Locator) run(name string, try func(ctx context.Context, r *resolution) (bool, string, error)) error {
	full := name + " " + l.String()
	done := l.p.step(full)
	why, err := poll(l.p.ctx, l.waitTime(), func(ctx context.Context) (bool, string, error) {
		return l.withElement(ctx, func(r *resolution) (bool, string, error) { return try(ctx, r) })
	})
	if err != nil {
		if isFatal(err) {
			err = fmt.Errorf("%s: %w", full, err)
		} else {
			if why == "" {
				why = err.Error()
			}
			err = fmt.Errorf("%s: timeout %s: %s", full, l.waitTime(), why)
		}
	}
	done(err)
	return err
}

type checkResult struct {
	OK  bool    `json:"ok"`
	Why string  `json:"why"`
	X   float64 `json:"x"`
	Y   float64 `json:"y"`
}

// actionable waits (one attempt) for the element to be ready for kind.
func (l Locator) actionable(ctx context.Context, r *resolution, kind string) (checkResult, error) {
	var c checkResult
	_, err := l.p.call(ctx, r.obj, &c, "check", kind)
	return c, err
}

func mouse(ctx context.Context, typ input.DispatchMouseEventType, x, y float64, clicks int64) error {
	p := input.DispatchMouseEventParams{Type: typ, X: x, Y: y}
	if typ != input.DispatchMouseEventTypeMouseMoved {
		p.Button = input.MouseButtonLeft
		p.ClickCount = clicks
		if typ == input.DispatchMouseEventTypeMousePressed {
			p.Buttons = 1
		}
	}
	_, err := chromedp.Call(ctx, input.DispatchMouseEvent, p)
	return err
}

func (l Locator) pointer(name string, clicks int) {
	l.p.t.Helper()
	kind := "click"
	if clicks == 0 {
		kind = "hover"
	}
	l.act(name, func(ctx context.Context, r *resolution) (bool, string, error) {
		c, err := l.actionable(ctx, r, kind)
		if err != nil || !c.OK {
			return false, c.Why, err
		}
		return true, "", l.p.clickAt(ctx, c.X, c.Y, clicks)
	})
}

func (p *Page) clickAt(ctx context.Context, x, y float64, clicks int) error {
	// From here on the action has happened: a failure is not retried, so the
	// page never gets a second click.
	if err := mouse(ctx, input.DispatchMouseEventTypeMouseMoved, x, y, 0); err != nil {
		return &fatalError{"mouse move: " + err.Error()}
	}
	for i := 1; i <= clicks; i++ {
		if err := mouse(ctx, input.DispatchMouseEventTypeMousePressed, x, y, int64(i)); err != nil {
			return &fatalError{"mouse down: " + err.Error()}
		}
		if err := mouse(ctx, input.DispatchMouseEventTypeMouseReleased, x, y, int64(i)); err != nil {
			return &fatalError{"mouse up: " + err.Error()}
		}
	}
	return nil
}

// Click waits until the element is attached, visible, stable (the same box
// over two animation frames), enabled and not covered by another element at
// its center, then clicks its center with real mouse events (move, press,
// release). It scrolls the element into view when needed.
func (l Locator) Click() { l.p.t.Helper(); l.pointer("Click", 1) }

// DblClick is Click with a double click.
func (l Locator) DblClick() { l.p.t.Helper(); l.pointer("DblClick", 2) }

// Hover moves the mouse to the center of the element, with the checks of
// Click except enabled.
func (l Locator) Hover() { l.p.t.Helper(); l.pointer("Hover", 0) }

type fillPrep struct {
	Mode  string `json:"mode"`
	Empty bool   `json:"empty"`
	Why   string `json:"why"`
}

// Fill replaces the value of an input, a textarea or a contenteditable
// element: it waits until the element is visible, enabled and editable,
// focuses it, selects its content and inserts text as the browser does for
// typed text (input events fire, so React and Vue see the change). An empty
// text deletes the content. date, time, month, week, color and range inputs
// get the value set directly, with input and change events.
func (l Locator) Fill(text string) {
	l.p.t.Helper()
	l.act(fmt.Sprintf("Fill(%q)", text), func(ctx context.Context, r *resolution) (bool, string, error) {
		c, err := l.actionable(ctx, r, "fill")
		if err != nil || !c.OK {
			return false, c.Why, err
		}
		var prep fillPrep
		if _, err := l.p.call(ctx, r.obj, &prep, "fillPrep"); err != nil || prep.Why != "" {
			return false, prep.Why, err
		}
		if prep.Mode == "js" {
			_, err := l.p.call(ctx, r.obj, new(bool), "setValue", text)
			return err == nil, "", err
		}
		if text == "" {
			if prep.Empty {
				return true, "", nil
			}
			return true, "", asFatal(dispatchKeys(ctx, mustKeys("Delete")))
		}
		_, err = chromedp.Call(ctx, input.InsertText, input.InsertTextParams{Text: text})
		return true, "", asFatal(err)
	})
}

func asFatal(err error) error {
	if err == nil {
		return nil
	}
	return &fatalError{err.Error()}
}

func mustKeys(k string) []input.DispatchKeyEventParams {
	evs, err := keyEvents(k)
	if err != nil {
		panic(err)
	}
	return evs
}

// Clear empties an input; it is Fill("").
func (l Locator) Clear() { l.p.t.Helper(); l.Fill("") }

// Type focuses the element and types text one key at a time (keydown,
// keypress, input, keyup for every character), for inputs that react to
// single keys. Prefer Fill to set a value.
func (l Locator) Type(text string) {
	l.p.t.Helper()
	l.act(fmt.Sprintf("Type(%q)", text), func(ctx context.Context, r *resolution) (bool, string, error) {
		c, err := l.actionable(ctx, r, "type")
		if err != nil || !c.OK {
			return false, c.Why, err
		}
		var ok bool
		if _, err := l.p.call(ctx, r.obj, &ok, "focus"); err != nil || !ok {
			return false, "the element did not take the focus", err
		}
		for _, ch := range text {
			for _, e := range kb.Encode(ch) {
				if _, err := chromedp.Call(ctx, input.DispatchKeyEvent, *e); err != nil {
					return true, "", asFatal(err)
				}
			}
		}
		return true, "", nil
	})
}

// Press focuses the element and presses keys: "Enter", "F8", "Control+A",
// "Shift+Tab". See Page.Press.
func (l Locator) Press(keys ...string) {
	l.p.t.Helper()
	for _, k := range keys {
		if _, err := keyEvents(k); err != nil {
			l.p.t.Fatalf("san_e2e: Press %s: %v", k, err)
		}
	}
	l.act("Press("+strings.Join(keys, ", ")+")", func(ctx context.Context, r *resolution) (bool, string, error) {
		c, err := l.actionable(ctx, r, "focus")
		if err != nil || !c.OK {
			return false, c.Why, err
		}
		var ok bool
		if _, err := l.p.call(ctx, r.obj, &ok, "focus"); err != nil || !ok {
			return false, "the element did not take the focus", err
		}
		return true, "", asFatal(l.p.pressKeys(ctx, keys))
	})
}

// Focus waits until the element is visible and focuses it.
func (l Locator) Focus() {
	l.p.t.Helper()
	l.act("Focus", func(ctx context.Context, r *resolution) (bool, string, error) {
		c, err := l.actionable(ctx, r, "focus")
		if err != nil || !c.OK {
			return false, c.Why, err
		}
		var ok bool
		if _, err := l.p.call(ctx, r.obj, &ok, "focus"); err != nil || !ok {
			return false, "the element did not take the focus", err
		}
		return true, "", nil
	})
}

// ScrollIntoView waits until the element is visible and scrolls it to the
// center of the viewport.
func (l Locator) ScrollIntoView() {
	l.p.t.Helper()
	l.act("ScrollIntoView", func(ctx context.Context, r *resolution) (bool, string, error) {
		c, err := l.actionable(ctx, r, "scroll")
		return err == nil && c.OK, c.Why, err
	})
}

// Check makes a checkbox, a radio button or an element with aria-checked
// checked: it clicks it (as Click) unless it is checked already, and fails
// when the click did not check it.
func (l Locator) Check() { l.p.t.Helper(); l.setChecked("Check", true) }

// Uncheck is Check for the unchecked state.
func (l Locator) Uncheck() { l.p.t.Helper(); l.setChecked("Uncheck", false) }

type elemState struct {
	Text    string  `json:"text"`
	Value   string  `json:"value"`
	Checked any     `json:"checked"` // true, false, "mixed" or nil
	Enabled bool    `json:"enabled"`
	Visible bool    `json:"visible"`
	Attr    *string `json:"attr"`
	Desc    string  `json:"desc"`
}

func (l Locator) setChecked(name string, want bool) {
	l.p.t.Helper()
	clicked := false
	l.act(name, func(ctx context.Context, r *resolution) (bool, string, error) {
		var st elemState
		if _, err := l.p.call(ctx, r.obj, &st, "state", ""); err != nil {
			return false, "", err
		}
		if st.Checked == nil {
			return false, "", fatalf("%s is not a checkbox, a radio or an element with aria-checked", st.Desc)
		}
		if st.Checked == want {
			return true, "", nil
		}
		if clicked {
			// Never click twice: a second click could undo the first.
			return false, "clicked " + st.Desc + ", but its checked state did not change", nil
		}
		c, err := l.actionable(ctx, r, "click")
		if err != nil || !c.OK {
			return false, c.Why, err
		}
		clicked = true
		if err := l.p.clickAt(ctx, c.X, c.Y, 1); err != nil {
			return false, "", err
		}
		// Let the page handle the click, then look again (next attempt).
		for range 20 {
			if _, err := l.p.call(ctx, r.obj, &st, "state", ""); err == nil && st.Checked == want {
				return true, "", nil
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false, "waiting for the checked state to change", nil
	})
}

// SelectOption selects options of a native <select> by value or by label
// (one value, or several for a multiple select) and fires input and change.
func (l Locator) SelectOption(values ...string) {
	l.p.t.Helper()
	l.act(fmt.Sprintf("SelectOption(%q)", values), func(ctx context.Context, r *resolution) (bool, string, error) {
		c, err := l.actionable(ctx, r, "select")
		if err != nil || !c.OK {
			return false, c.Why, err
		}
		var res checkResult
		if _, err := l.p.call(ctx, r.obj, &res, "selectOptions", values); err != nil {
			return false, "", err
		}
		return res.OK, res.Why, nil
	})
}

// read waits for exactly one visible element and returns its state.
func (l Locator) read(name, attr string) elemState {
	l.p.t.Helper()
	var st elemState
	l.act(name, func(ctx context.Context, r *resolution) (bool, string, error) {
		_, err := l.p.call(ctx, r.obj, &st, "state", attr)
		return err == nil, "", err
	})
	return st
}

// InnerText waits for the element and returns its rendered text (innerText)
// with whitespace normalized.
func (l Locator) InnerText() string { l.p.t.Helper(); return l.read("InnerText", "").Text }

// Value waits for the element and returns its value (input, textarea,
// select) or its aria-valuenow.
func (l Locator) Value() string { l.p.t.Helper(); return l.read("Value", "").Value }

// Attr waits for the element and returns the attribute, "" when it is
// missing.
func (l Locator) Attr(name string) string {
	l.p.t.Helper()
	st := l.read("Attr("+name+")", name)
	if st.Attr == nil {
		return ""
	}
	return *st.Attr
}

// Rect is a box in CSS pixels relative to the viewport.
type Rect struct {
	X, Y, Width, Height float64
}

// BoundingBox waits for the element and returns its box.
func (l Locator) BoundingBox() Rect {
	l.p.t.Helper()
	var box struct{ X, Y, Width, Height float64 }
	l.act("BoundingBox", func(ctx context.Context, r *resolution) (bool, string, error) {
		_, err := l.p.call(ctx, r.obj, &box, "box")
		return err == nil, "", err
	})
	return Rect(box)
}

// count resolves l once (not strict) and returns the matches.
func (l Locator) count(ctx context.Context) (resolveInfo, error) {
	group := "san_e2e_" + strconv.FormatInt(groupSeq.Add(1), 10)
	defer releaseGroup(l.p.ctx, group)
	r, err := l.resolve(ctx, group)
	if err != nil {
		return resolveInfo{}, err
	}
	return r.info, nil
}

// now resolves l once, retrying only errors of a page that is loading.
func (l Locator) now() resolveInfo {
	l.p.t.Helper()
	var info resolveInfo
	_, err := poll(l.p.ctx, l.waitTime(), func(ctx context.Context) (bool, string, error) {
		var err error
		info, err = l.count(ctx)
		return err == nil, "", err
	})
	if err != nil {
		l.p.t.Fatalf("san_e2e: %s: %v", l, err)
	}
	return info
}

// Count returns the number of matching elements now (visible ones, unless
// IncludeHidden), without waiting. To wait for a number use
// Expect(l).ToHaveCount(n).
func (l Locator) Count() int { l.p.t.Helper(); return l.now().Count }

// IsVisible reports whether a visible element matches now, without waiting.
func (l Locator) IsVisible() bool { l.p.t.Helper(); return l.now().Count > 0 }
