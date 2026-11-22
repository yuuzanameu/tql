package main

import (
	"strings"
	"testing"
)

func TestThereIsNoDefaultFile(t *testing.T) {
	if err := needFile("", 0); err == nil || !strings.Contains(err.Error(), "no file given") {
		t.Errorf("no file and no -fake must be an error, got %v", err)
	}
	if err := needFile("data.json", 0); err != nil {
		t.Errorf("a file is fine: %v", err)
	}
	if err := needFile("", 1000); err != nil {
		t.Errorf("generated rows need no file: %v", err)
	}
}
