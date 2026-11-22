package table

import "charm.land/lipgloss/v2"

type axis int

const (
	axisNone axis = iota
	axisV
	axisH
)

// scrollbar is the pure geometry of one scrollbar: content of `total` cells,
// `view` of them visible, drawn in a track of `track` terminal cells.
type scrollbar struct{ total, view, track int }

func (s scrollbar) scrollable() bool { return s.total > s.view && s.track > 0 }

// thumb returns where the thumb sits in the track for scroll offset off.
func (s scrollbar) thumb(off int) (start, length int) {
	if !s.scrollable() {
		return 0, s.track
	}
	length = min(max(minThumb, s.track*s.view/s.total), s.track)
	span := s.total - s.view
	start = (off*(s.track-length) + span/2) / span
	return clamp(start, 0, s.track-length), length
}

// offsetAt is the inverse of thumb: the scroll offset for a thumb whose
// first cell is at `start` (which may lie outside the track while dragging).
func (s scrollbar) offsetAt(start, length int) int {
	room := s.track - length
	if !s.scrollable() || room <= 0 {
		return 0
	}
	span := s.total - s.view
	return (clamp(start, 0, room)*span + room/2) / room
}

// drag remembers which thumb is being dragged and where inside it it was
// grabbed, so the thumb doesn't jump under the pointer.
type drag struct {
	axis axis
	grab int
}

// barAt reports whether a screen position is on a scrollbar track, and its
// distance along that track.
func (m Model) barAt(sx, sy int) (a axis, pos int, ok bool) {
	x, y := sx-m.originX-m.gutterW, sy-m.originY-1 // y: 0 = first body line
	switch {
	case m.vbar && x == m.viewW+m.fillW && y >= 0 && y < m.bodyH:
		return axisV, y, true
	case m.hbar && y == m.bodyH && x >= 0 && x < m.viewW:
		return axisH, x, true
	}
	return axisNone, 0, false
}

func (m Model) bar(a axis) (s scrollbar, off int) {
	if a == axisV {
		return scrollbar{m.rowCount(), m.bodyH, m.bodyH}, m.yOff
	}
	return scrollbar{m.totalW, m.viewW, m.viewW}, m.xOff
}

// beginDrag starts dragging the bar under the pointer. Grabbing the thumb
// keeps it where it is; clicking the bare track centres the thumb on the
// pointer first.
func (m *Model) beginDrag(a axis, pos int) {
	s, off := m.bar(a)
	if !s.scrollable() {
		return
	}
	start, length := s.thumb(off)
	grab := pos - start
	if grab < 0 || grab >= length {
		grab = length / 2
	}
	m.drag = drag{a, grab}
	m.dragTo(pos)
}

// dragTo moves the dragged thumb so it follows a pointer at `pos` along the
// track. pos may be out of range (pointer left the bar); the thumb clamps.
func (m *Model) dragTo(pos int) {
	s, off := m.bar(m.drag.axis)
	_, length := s.thumb(off)
	o := s.offsetAt(pos-m.drag.grab, length)
	if m.drag.axis == axisV {
		m.yOff = o
	} else {
		m.xOff = o
	}
	m.clampOffsets()
}

// thinStyle derives a foreground-only style from a background-only one, for the
// half-height horizontal bar. The half block only fills the top of its row, so
// the rest of the row takes StripBG: the colour of whatever sits directly below
// (the footer), which keeps a dark band from showing between table and footer.
func (m Model) thinStyle(s lipgloss.Style) lipgloss.Style {
	st := lipgloss.NewStyle().Inline(true).Foreground(s.GetBackground())
	if m.styles.StripBG != nil {
		st = st.Background(m.styles.StripBG)
	}
	return st
}
