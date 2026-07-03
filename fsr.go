// Command gofsr4 manages the global AMD FSR 4 (ML Redstone) DLL override by
// driving the AMD Display Library (ADL) directly.
package main

import (
	"fmt"
	"strings"
	"unicode/utf16"
)

// fsrLabel maps an amdxcffx64.dll file version to a friendly FSR version, as
// observed in shipping AMD driver packages.
func fsrLabel(version string) string {
	switch version {
	case "1.0.0.38222", "1.0.0.38733", "1.0.0.39037":
		return "FSR 4.0.0 Preview"
	case "1.0.0.39849":
		return "FSR 4.0.0"
	case "1.0.0.40394":
		return "FSR 4.0.1"
	case "1.0.2.44374":
		return "FSR 4.0.2"
	case "2.1.0.551":
		return "FSR 4.0.3"
	case "2.1.0.968", "2.2.0.1328", "2.2.0.0":
		return "FSR 4.1.0"
	case "2.3.0.2740", "2.3.0.2913", "2.3.0.0":
		return "FSR 4.1.1"
	default:
		return "FSR ?"
	}
}

// formatFileVersion renders a VS_FIXEDFILEINFO version pair (dwFileVersionMS,
// dwFileVersionLS) as "major.minor.build.revision", e.g. "1.0.0.39849".
func formatFileVersion(ms, ls uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d",
		(ms>>16)&0xFFFF, ms&0xFFFF,
		(ls>>16)&0xFFFF, ls&0xFFFF,
	)
}

// decodeUTF16 decodes a little-endian UTF-16 byte slice to a string, stopping at
// the first NUL (matching how the driver stores a NUL-terminated path). A stray
// trailing byte on an odd-length input is ignored.
func decodeUTF16(b []byte) string {
	u16 := make([]uint16, len(b)/2)
	for i := range u16 {
		u16[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	s := string(utf16.Decode(u16))
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	return s
}
