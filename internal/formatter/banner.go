package formatter

import (
	"fmt"
	"io"
	"os"
)

// ANSI color sequences matching Chakshu eagle theme (#00D2FF).
const (
	ansiCyan  = "\033[38;2;0;210;255m"
	ansiDim   = "\033[2m"
	ansiReset = "\033[0m"
)

// Stylized eagle art mirroring chakshu.svg
const (
	eagleArt = `    \             /
   \   .---.   /     ____ _           _       _            
    \ / o v o \ /     / ___| |__   __ _| | _____| |__  _   _ 
     >   -^-   <     | |   | '_ \ / _` + "`" + ` | |/ / __| '_ \| | | |
    / /|     |\ \    | |___| | | | (_| |   <\__ \ | | | |_| |
   /_/ ` + "`" + `-----' \_\    \____|_| |_|\__,_|_|\_\___/_| |_|\__,_|`
	tagline = "       Chakshu (चक्षु) • Local-first AI Agent Observability"
)

// Banner returns the stylized Chakshu eagle ASCII logo.
// If noColor is true, ANSI escape codes are omitted.
func Banner(noColor bool) string {
	if noColor {
		return eagleArt + "\n" + tagline
	}
	return ansiCyan + eagleArt + ansiReset + "\n" + ansiDim + tagline + ansiReset
}

// ShouldColorize returns true if output to w should include ANSI colors.
func ShouldColorize(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	if f, ok := w.(*os.File); ok {
		fi, err := f.Stat()
		if err == nil {
			return (fi.Mode() & os.ModeCharDevice) != 0
		}
	}
	return false
}

// PrintBanner writes the stylized Chakshu eagle banner to w.
func PrintBanner(w io.Writer) {
	fmt.Fprintln(w, Banner(!ShouldColorize(w)))
}
