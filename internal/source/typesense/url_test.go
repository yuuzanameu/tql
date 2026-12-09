package typesense

import "testing"

func TestAHostMayBeAURL(t *testing.T) {
	for _, c := range []struct {
		cfg  Config
		want string
	}{
		{Config{Host: "https://s.example.com"}, "https://s.example.com:443"},
		{Config{Host: "https://s.example.com/", Protocol: "http"}, "https://s.example.com:443"},
		{Config{Host: "http://localhost:8108"}, "http://localhost:8108"},
		{Config{Host: "https://s.example.com/typesense"}, "https://s.example.com:443/typesense"},
		{Config{Host: "https://s.example.com", Port: 8443}, "https://s.example.com:8443"},
		{Config{Host: "localhost"}, "http://localhost:8108"},
	} {
		if got := New(c.cfg).Address(); got != c.want {
			t.Errorf("%+v: %s, want %s", c.cfg, got, c.want)
		}
	}
}
