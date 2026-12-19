package app

import (
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// MotionThrottle thins out mouse motion. A terminal reports the pointer far more
// often than the screen can usefully be redrawn, Bubble Tea redraws after every
// message, and so a quick sweep of the mouse queues up work the app then spends
// seconds catching up on: the hover trails the pointer. The throttle lets one
// motion event through per interval and keeps only the newest of the rest,
// delivering it when the interval is up, so the app always ends on where the
// pointer is and never falls behind.
//
// Everything else (clicks, releases, the wheel, keys) passes untouched, and a
// click or the wheel discards the motion waiting behind it, since it carries the
// pointer's position itself.
type MotionThrottle struct {
	interval time.Duration
	now      func() time.Time

	mu      sync.Mutex
	last    time.Time
	pending *tea.MouseMotionMsg
	timer   *time.Timer
	gen     int // which timer still counts: one that has fired cannot be stopped
	send    func(tea.Msg)
}

// flushed marks a motion the throttle itself is delivering, so that it is not
// throttled a second time on the way in.
type flushed struct{ tea.MouseMotionMsg }

// NewMotionThrottle returns a throttle that lets one motion event through per
// interval (a sixtieth of a second is a good choice).
func NewMotionThrottle(interval time.Duration) *MotionThrottle {
	return &MotionThrottle{interval: interval, now: time.Now}
}

// Attach tells the throttle where to deliver the motion it was holding back. Call
// it with the program once it exists.
func (t *MotionThrottle) Attach(p *tea.Program) { t.send = p.Send }

// Filter is a tea.WithFilter function.
func (t *MotionThrottle) Filter(_ tea.Model, msg tea.Msg) tea.Msg {
	switch ev := msg.(type) {
	case flushed:
		return ev.MouseMotionMsg
	case tea.MouseMotionMsg:
		t.mu.Lock()
		defer t.mu.Unlock()
		now := t.now()
		if since := now.Sub(t.last); since >= t.interval {
			// Its turn, whether or not the timer has got to what was held (Windows's
			// timers are coarse): this one is newer.
			t.pending, t.last = nil, now
			if t.timer != nil {
				t.timer.Stop()
				t.timer = nil
				t.gen++
			}
			return msg
		}
		held := ev
		t.pending = &held // newer than whatever was held: it replaces it
		if t.timer == nil {
			wait := max(t.interval-now.Sub(t.last), time.Millisecond)
			gen := t.gen
			t.timer = time.AfterFunc(wait, func() { t.flush(gen) })
		}
		return nil
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg:
		t.mu.Lock()
		t.pending = nil
		t.mu.Unlock()
	}
	return msg
}

// flush delivers the newest held motion, if any is still wanted. It does nothing
// for a timer that was overtaken: delivering then would be ahead of time.
func (t *MotionThrottle) flush(gen int) {
	t.mu.Lock()
	if gen != t.gen {
		t.mu.Unlock()
		return
	}
	p := t.pending
	t.pending, t.timer = nil, nil
	t.last = t.now()
	send := t.send
	t.mu.Unlock()
	if p != nil && send != nil {
		send(flushed{*p})
	}
}
