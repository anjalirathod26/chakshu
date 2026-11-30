package formatter

import (
	"fmt"
	"io"
	"os"
)

// ANSI color sequences matching Chakshu eagle theme (#00D2FF).
const (
	ansiCyan  = "\033[38;2;0;210;255m"
	ansiBold  = "\033[1m"
	ansiDim   = "\033[2m"
	ansiReset = "\033[0m"
)

// Geometric eagle emblem rasterized directly from chakshu.svg and modern slant typography
const (
	eagleEmblem = `                              ▄▄ ▀
                     ▄ ▄▄▄▄▀▀▀
                  ▄█▀   ▀      ▄▄▄▄██▄▄
               ▄█▀      ▄▄██▀▀▀▀▀     ▀▀
             ▄█▀    ▄▄█▀▀▄▄     ▄
           ▄█▄   ▄▀▀▀▄▄▄██▀ ▄▄▄█
         ▄▀▀▄ ▀       ▀██▄▄██▀▀     ▀█
       ▄█▀     ▄▄▄▄    ▀▀▀       ▄▄   █▄
       █   ▄██▀▀▄▄▄▄▄▄▄       ▄▄▄▄ ▀▄  █
       █ ▄▀▀          ▀▀██▄ ▄    ▀▀▀██▄
       ▀█▀             ▄  ▀██▄       ▀█▄
                       ██   ▀█▄        ▀
                       █▀     █
                      ▄▀`

	wordmark = `   ______              __           __          
  / ____/ /_  ____ _  / /__ _____  / /_  __  __ 
 / /   / __ \/ __ ` + "`" + `/ / //_// ___/ / __ \/ / / / 
/ /___/ / / / /_/ / / ,<  (__  ) / / / / /_/ /  
\____/_/ /_/\__,_/ /_/|_|/____/ /_/ /_/\__,_/   `

	tagline = "   Chakshu (चक्षु) • Local-first AI Agent Observability"
)

// Banner returns the stylized Chakshu eagle banner.
// If noColor is true, ANSI escape codes are omitted.
func Banner(noColor bool) string {
	if noColor {
		return eagleEmblem + "\n\n" + wordmark + "\n" + tagline
	}
	return ansiCyan + eagleEmblem + "\n\n" + ansiBold + ansiCyan + wordmark + ansiReset + "\n" + ansiDim + tagline + ansiReset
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
