package formatter

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestBannerFormatting(t *testing.T) {
	// 1. Test monochrome banner
	mono := Banner(true)
	if strings.Contains(mono, "\033[") {
		t.Errorf("Banner(true) should not contain ANSI escape codes, got: %s", mono)
	}
	if !strings.Contains(mono, "CHAKSHU") && !strings.Contains(mono, "Chakshu") {
		t.Errorf("Banner(true) missing project name, got: %s", mono)
	}
	if !strings.Contains(mono, "Observability") {
		t.Errorf("Banner(true) missing 'Observability', got: %s", mono)
	}

	// 2. Test colored banner
	colored := Banner(false)
	if !strings.Contains(colored, "\033[") {
		t.Errorf("Banner(false) should contain ANSI escape codes")
	}
	if !strings.Contains(colored, ansiCyan) {
		t.Errorf("Banner(false) should contain cyan escape code")
	}

	// 3. Test PrintBanner to a buffer
	var buf bytes.Buffer
	PrintBanner(&buf)
	if buf.Len() == 0 {
		t.Errorf("PrintBanner produced empty output")
	}
	// Buffer is not a character device, so it should be monochrome by default
	if strings.Contains(buf.String(), "\033[") {
		t.Errorf("PrintBanner to bytes.Buffer should not contain ANSI colors")
	}
}

func TestShouldColorize(t *testing.T) {
	origNoColor := os.Getenv("NO_COLOR")
	defer os.Setenv("NO_COLOR", origNoColor)

	os.Setenv("NO_COLOR", "1")
	var buf bytes.Buffer
	if ShouldColorize(&buf) {
		t.Errorf("ShouldColorize should be false when NO_COLOR is set")
	}
}
