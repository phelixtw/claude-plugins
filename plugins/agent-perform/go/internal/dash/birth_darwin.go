package dash

import (
	"os"
	"syscall"
)

// birthTime is st_birthtime (macOS), else the mtime.
func birthTime(_ string, st os.FileInfo) float64 {
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return float64(sys.Birthtimespec.Sec) + float64(sys.Birthtimespec.Nsec)/1e9
	}
	return float64(st.ModTime().UnixNano()) / 1e9
}
