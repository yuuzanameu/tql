package app

import (
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// sink collects what the throttle delivers on its own.
type sink struct {
	mu   sync.Mutex
	msgs []tea.Msg
}

func (s *sink) send(m tea.Msg) { s.mu.Lock(); s.msgs = append(s.msgs, m); s.mu.Unlock() }
func (s *sink) got() []tea.Msg {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]tea.Msg(nil), s.msgs...)
}

func motion(x, y int) tea.MouseMotionMsg { return tea.MouseMotionMsg{X: x, Y: y} }

func newThrottle(interval time.Duration) (*MotionThrottle, *sink) {
	th := NewMotionThrottle(interval)
	s := &sink{}
	th.send = s.send
	return th, s
}

func TestAQuickSweepIsReducedToItsEndpoints(t *testing.T) {
	th, s := newThrottle(30 * time.Millisecond)
	if got := th.Filter(nil, motion(1, 1)); got != motion(1, 1) {
		t.Fatalf("the first motion goes straight through: %v", got)
	}
	passed := 0
	for i := 2; i <= 200; i++ { // 199 more within the same instant
		if th.Filter(nil, motion(i, i)) != nil {
			passed++
		}
	}
	if passed != 0 {
		t.Errorf("%d events passed inside the interval", passed)
	}
	if len(s.got()) != 0 {
		t.Error("nothing is delivered before the interval is up")
	}
	time.Sleep(80 * time.Millisecond)
	got := s.got()
	if len(got) != 1 {
		t.Fatalf("exactly one trailing event: %d", len(got))
	}
	// It is the newest position, and the filter lets it through exactly once.
	out := th.Filter(nil, got[0])
	if out != motion(200, 200) {
		t.Errorf("the pointer ends where it was last seen: %v", out)
	}
}

func TestADeliveredMotionIsNotThrottledAgain(t *testing.T) {
	th, _ := newThrottle(time.Hour)
	th.Filter(nil, motion(0, 0)) // uses the interval's one slot
	if got := th.Filter(nil, flushed{motion(5, 5)}); got != motion(5, 5) {
		t.Errorf("a flushed motion is unwrapped and passed: %v", got)
	}
}

func TestOtherEventsPassUntouchedAndClearHeldMotion(t *testing.T) {
	th, s := newThrottle(30 * time.Millisecond)
	th.Filter(nil, motion(1, 1))
	th.Filter(nil, motion(2, 2)) // held
	for _, m := range []tea.Msg{
		tea.KeyPressMsg{Code: 'a', Text: "a"},
		tea.MouseClickMsg{X: 9, Y: 9, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: 9, Y: 9},
		tea.MouseWheelMsg{X: 9, Y: 9, Button: tea.MouseWheelDown},
		tea.WindowSizeMsg{Width: 10, Height: 10},
	} {
		if got := th.Filter(nil, m); got != m {
			t.Errorf("%T changed: %v", m, got)
		}
	}
	time.Sleep(80 * time.Millisecond)
	if n := len(s.got()); n != 0 {
		t.Errorf("a click carries the pointer's position: the older held motion is dropped, not delivered after it (%d)", n)
	}
}

func TestMotionAfterAPauseGoesStraightThroughAgain(t *testing.T) {
	th, _ := newThrottle(20 * time.Millisecond)
	th.Filter(nil, motion(1, 1))
	time.Sleep(40 * time.Millisecond)
	if got := th.Filter(nil, motion(2, 2)); got != motion(2, 2) {
		t.Errorf("after the interval the next one is immediate: %v", got)
	}
}

func TestTheRateIsBoundedWhateverTheInput(t *testing.T) {
	th, s := newThrottle(10 * time.Millisecond)
	delivered := 0
	end := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(end) { // a pointer reporting as fast as the loop can go
		if th.Filter(nil, motion(delivered, 0)) != nil {
			delivered++
		}
	}
	time.Sleep(30 * time.Millisecond)
	total := delivered + len(s.got())
	if total > 30 { // 200ms at one per 10ms is about 20
		t.Errorf("%d events handled in 200ms at a 10ms interval", total)
	}
	if total < 10 {
		t.Errorf("only %d: it must keep up with the pointer", total)
	}
}

func TestALateTimerDoesNotHoldMotionBack(t *testing.T) {
	th, _ := newThrottle(time.Hour)
	now := time.Now()
	th.now = func() time.Time { return now }
	th.Filter(nil, motion(1, 1))
	th.Filter(nil, motion(2, 2)) // held, its timer an hour away
	now = now.Add(2 * time.Hour)
	if got := th.Filter(nil, motion(3, 3)); got != motion(3, 3) || th.pending != nil {
		t.Errorf("the newest goes through and the older one is dropped: %v %v", got, th.pending)
	}
}

func TestAnOvertakenTimerDeliversNothing(t *testing.T) {
	th, s := newThrottle(time.Hour)
	now := time.Now()
	th.now = func() time.Time { return now }
	th.Filter(nil, motion(1, 1))
	th.Filter(nil, motion(2, 2)) // held by the first timer
	now = now.Add(2 * time.Hour)
	th.Filter(nil, motion(3, 3)) // overtakes it
	th.Filter(nil, motion(4, 4)) // held by a second
	th.flush(0)                  // the first had already fired and was waiting its turn
	if len(s.got()) != 0 || th.pending == nil || th.timer == nil {
		t.Errorf("delivered early: %v", s.got())
	}
}
