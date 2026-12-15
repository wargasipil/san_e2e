package san_e2e

import (
	"context"
	"fmt"
	"strconv"
)

// Assertion checks a locator with retries. Every method polls until the
// condition holds or the timeout of the locator ends, and then fails the test
// with what it saw last.
type Assertion struct {
	l Locator
}

// Expect starts an assertion on a locator:
//
//	san_e2e.Expect(p.Role("status", "")).ToHaveText("Tersimpan")
func Expect(l Locator) Assertion { return Assertion{l: l} }

// expectOne polls a condition on the single (strict) element of the locator.
func (a Assertion) expectOne(name string, attr string, ok func(st elemState) (bool, string)) {
	a.l.p.t.Helper()
	l := a.l
	full := "Expect(" + l.String() + ")." + name
	done := l.p.step(full)
	why, err := poll(l.p.ctx, l.waitTime(), func(ctx context.Context) (bool, string, error) {
		return l.withElement(ctx, func(r *resolution) (bool, string, error) {
			var st elemState
			if _, err := l.p.call(ctx, r.obj, &st, "state", attr); err != nil {
				return false, "", err
			}
			good, seen := ok(st)
			return good, seen, nil
		})
	})
	a.finish(full, done, why, err)
}

// expectCount polls a condition on the number of matches (not strict).
func (a Assertion) expectCount(name string, ok func(info resolveInfo) (bool, string)) {
	a.l.p.t.Helper()
	l := a.l
	full := "Expect(" + l.String() + ")." + name
	done := l.p.step(full)
	why, err := poll(l.p.ctx, l.waitTime(), func(ctx context.Context) (bool, string, error) {
		info, err := l.count(ctx)
		if err != nil {
			return false, "", err
		}
		good, seen := ok(info)
		return good, seen, nil
	})
	a.finish(full, done, why, err)
}

func (a Assertion) finish(full string, done func(error), why string, err error) {
	a.l.p.t.Helper()
	if err == nil {
		done(nil)
		return
	}
	if isFatal(err) {
		err = fmt.Errorf("%s: %w", full, err)
	} else {
		if why == "" {
			why = err.Error()
		}
		err = fmt.Errorf("%s failed after %s: %s", full, a.l.waitTime(), why)
	}
	done(err)
	a.l.p.t.Fatalf("san_e2e: %v", err)
}

func (a Assertion) matcher(name, s string, contains bool) *match {
	a.l.p.t.Helper()
	m, err := parseMatch(s, contains)
	if err != nil {
		a.l.p.t.Fatalf("san_e2e: %s(%q): %v", name, s, err)
	}
	return m
}

// ToBeVisible waits until exactly one visible element matches.
func (a Assertion) ToBeVisible() {
	a.l.p.t.Helper()
	a.expectOne("ToBeVisible()", "", func(st elemState) (bool, string) { return true, "" })
}

// ToBeHidden waits until no visible element matches (none at all, or only
// hidden ones).
func (a Assertion) ToBeHidden() {
	a.l.p.t.Helper()
	l := a.l
	l.hidden = false
	Assertion{l}.expectCount("ToBeHidden()", func(info resolveInfo) (bool, string) {
		if info.Count == 0 {
			return true, ""
		}
		return false, fmt.Sprintf("%d visible:\n%s", info.Count, list(info.Matches, info.Count))
	})
}

// ToHaveCount waits until exactly n elements match (visible ones, unless the
// locator has IncludeHidden).
func (a Assertion) ToHaveCount(n int) {
	a.l.p.t.Helper()
	a.expectCount("ToHaveCount("+strconv.Itoa(n)+")", func(info resolveInfo) (bool, string) {
		if info.Count == n {
			return true, ""
		}
		s := fmt.Sprintf("saw %d", info.Count)
		if info.Count > 0 {
			s += ":\n" + list(info.Matches, info.Count)
		}
		if info.HiddenCount > 0 && !a.l.hidden {
			s += fmt.Sprintf("\n  and %d hidden:\n%s", info.HiddenCount, list(info.Hidden, info.HiddenCount))
		}
		return false, s
	})
}

// ToHaveText waits until the rendered text of the element (innerText, with
// whitespace normalized) equals text, or matches "/pattern/flags".
func (a Assertion) ToHaveText(text string) {
	a.l.p.t.Helper()
	m := a.matcher("ToHaveText", text, false)
	a.expectOne(fmt.Sprintf("ToHaveText(%q)", text), "", func(st elemState) (bool, string) {
		return m.matchGo(st.Text), fmt.Sprintf("its text is %q", st.Text)
	})
}

// ToContainText waits until the rendered text of the element contains text
// (or matches "/pattern/flags").
func (a Assertion) ToContainText(text string) {
	a.l.p.t.Helper()
	m := a.matcher("ToContainText", text, true)
	a.expectOne(fmt.Sprintf("ToContainText(%q)", text), "", func(st elemState) (bool, string) {
		return m.matchGo(st.Text), fmt.Sprintf("its text is %q", st.Text)
	})
}

// ToHaveValue waits until the value of the input equals value (exact, not
// normalized), or matches "/pattern/flags".
func (a Assertion) ToHaveValue(value string) {
	a.l.p.t.Helper()
	m := a.matcher("ToHaveValue", value, false)
	a.expectOne(fmt.Sprintf("ToHaveValue(%q)", value), "", func(st elemState) (bool, string) {
		good := st.Value == value
		if m.K == "re" {
			good = m.re.MatchString(st.Value)
		}
		return good, fmt.Sprintf("its value is %q", st.Value)
	})
}

// ToBeEnabled waits until the element is enabled (not :disabled, not inside a
// disabled fieldset, not aria-disabled).
func (a Assertion) ToBeEnabled() {
	a.l.p.t.Helper()
	a.expectOne("ToBeEnabled()", "", func(st elemState) (bool, string) {
		return st.Enabled, "it is disabled: " + st.Desc
	})
}

// ToBeDisabled waits until the element is disabled.
func (a Assertion) ToBeDisabled() {
	a.l.p.t.Helper()
	a.expectOne("ToBeDisabled()", "", func(st elemState) (bool, string) {
		return !st.Enabled, "it is enabled: " + st.Desc
	})
}

// ToBeChecked waits until the checkbox, radio or aria-checked element is
// checked.
func (a Assertion) ToBeChecked() {
	a.l.p.t.Helper()
	a.expectOne("ToBeChecked()", "", func(st elemState) (bool, string) {
		return st.Checked == true, fmt.Sprintf("its checked state is %v: %s", st.Checked, st.Desc)
	})
}

// ToBeUnchecked waits until the element is not checked.
func (a Assertion) ToBeUnchecked() {
	a.l.p.t.Helper()
	a.expectOne("ToBeUnchecked()", "", func(st elemState) (bool, string) {
		return st.Checked == false, fmt.Sprintf("its checked state is %v: %s", st.Checked, st.Desc)
	})
}

// ToHaveAttr waits until the attribute equals value (exact), or matches
// "/pattern/flags".
func (a Assertion) ToHaveAttr(name, value string) {
	a.l.p.t.Helper()
	m := a.matcher("ToHaveAttr", value, false)
	a.expectOne(fmt.Sprintf("ToHaveAttr(%q, %q)", name, value), name, func(st elemState) (bool, string) {
		if st.Attr == nil {
			return false, "it has no attribute " + name + ": " + st.Desc
		}
		good := *st.Attr == value
		if m.K == "re" {
			good = m.re.MatchString(*st.Attr)
		}
		return good, fmt.Sprintf("its %s is %q", name, *st.Attr)
	})
}
