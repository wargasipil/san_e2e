package san_e2e

import (
	"testing"
	"time"
)

func TestDelayedElement(t *testing.T) {
	t.Parallel()
	p := fixture(t, "timing.html")
	p.Evaluate(`startDelayed()`, nil)
	p.Role("button", "Delayed").Click() // waits ~500 ms for it to appear
	Expect(p.Role("status", "")).ToHaveText("delayed 1")
}

func TestOverlayClickWaits(t *testing.T) {
	t.Parallel()
	p := fixture(t, "timing.html")
	p.Evaluate(`startOverlay()`, nil)
	start := time.Now()
	p.Role("button", "Under").Click()
	took := time.Since(start)
	var clicks map[string]int
	p.Evaluate(`window.clicks`, &clicks)
	if clicks["under"] != 1 || clicks["overlay"] != 0 {
		t.Fatalf("clicks = %v, want under 1 and overlay 0", clicks)
	}
	if took < 500*time.Millisecond {
		t.Fatalf("the click took %s; it cannot have waited for the overlay (700 ms)", took)
	}
	t.Logf("click waited %s for the overlay", took.Round(time.Millisecond))
}

func TestOverlayDiagnostics(t *testing.T) {
	t.Parallel()
	base := fixtures(t)
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base})
		p.Goto("/timing.html")
		p.Evaluate(`startOverlay(60000)`, nil)
		p.Role("button", "Under").WithTimeout(300 * time.Millisecond).Click()
	})
	mustContain(t, f.message(), "timeout 300ms", `covered by <div#overlay class="overlay">`)
}

func TestMovingButton(t *testing.T) {
	t.Parallel()
	p := fixture(t, "timing.html")
	p.Evaluate(`startMoving()`, nil)
	p.Role("button", "Moving").Click()
	Expect(p.Role("status", "")).ToHaveText("moving 1")
	var hit, ended bool
	p.Evaluate(`window.movingHit`, &hit)
	p.Evaluate(`window.movingEnded`, &ended)
	if !hit || !ended {
		t.Fatalf("hit=%v ended=%v: the click must land on the button after it stopped", hit, ended)
	}
}

func TestUnstableDiagnostics(t *testing.T) {
	t.Parallel()
	base := fixtures(t)
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 500 * time.Millisecond})
		p.Goto("/timing.html")
		p.Evaluate(`startSpinner()`, nil)
		p.Role("button", "Spin").Click()
	})
	mustContain(t, f.message(), "not stable")
}

func TestDisabledThenEnabled(t *testing.T) {
	t.Parallel()
	p := fixture(t, "timing.html")
	p.Evaluate(`startDisabled()`, nil)
	Expect(p.Role("button", "Later")).ToBeDisabled()
	p.Role("button", "Later").Click()
	Expect(p.Role("status", "")).ToHaveText("later 1")
	Expect(p.Role("button", "Later")).ToBeEnabled()

	base := fixtures(t)
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 300 * time.Millisecond})
		p.Goto("/timing.html")
		p.Evaluate(`startDisabled(60000)`, nil)
		p.Role("button", "Later").Click()
	})
	mustContain(t, f.message(), "the element is disabled")
}

func TestRerenderedElementClickedOnce(t *testing.T) {
	t.Parallel()
	p := fixture(t, "timing.html")
	p.Evaluate(`startRerender()`, nil)
	for i := 1; i <= 3; i++ {
		p.Role("button", "Tick").Click()
		time.Sleep(150 * time.Millisecond) // several re-renders later
		var n int
		p.Evaluate(`window.tickClicks`, &n)
		if n != i {
			t.Fatalf("after %d clicks the page counted %d", i, n)
		}
	}
	p.Evaluate(`clearInterval(window.rerender)`, nil)
}

// A remounted element (a new DOM node every 50 ms) is found again and gets
// exactly one press per Click. Whether the browser then fires "click" is up
// to the page: when the node under the mouse changes between press and
// release, a browser fires no click, for a user's mouse as well.
func TestRemountedElementPressedOnce(t *testing.T) {
	t.Parallel()
	p := fixture(t, "timing.html")
	p.Evaluate(`startRerender(true)`, nil)
	for i := 1; i <= 3; i++ {
		p.Role("button", "Tick").Click()
		time.Sleep(150 * time.Millisecond)
		var downs, clicks int
		p.Evaluate(`window.tickDowns`, &downs)
		p.Evaluate(`window.tickClicks`, &clicks)
		if downs != i || clicks > i {
			t.Fatalf("after %d clicks the page counted %d presses and %d clicks", i, downs, clicks)
		}
	}
	p.Evaluate(`clearInterval(window.rerender)`, nil)
}
