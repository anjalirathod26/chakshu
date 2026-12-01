//go:build windows

package formatter

import (
	"os"
	"strconv"
)

func detectTerminalWidth() int {
	if s := os.Getenv("COLUMNS"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			return n
		}
	}
	return 120
}
