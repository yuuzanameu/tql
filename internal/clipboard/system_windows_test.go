package clipboard

import (
	"os"
	"testing"
)

// This replaces what is on the clipboard, so it runs only on a build server.
func TestWindowsRoundTrip(t *testing.T) {
	if os.Getenv("CI") == "" {
		t.Skip("would overwrite your clipboard")
	}
	want := "héllo — नमस्ते 🙂\nsecond line\n"
	Write(want)
	if got, ok := Read(); !ok || got != want {
		t.Errorf("%q %v", got, ok)
	}
}
