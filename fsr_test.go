package main

import "testing"

func TestFsrLabel(t *testing.T) {
	cases := map[string]string{
		"1.0.0.38222": "FSR 4.0.0 Preview",
		"1.0.0.39849": "FSR 4.0.0",
		"1.0.0.40394": "FSR 4.0.1",
		"1.0.2.44374": "FSR 4.0.2",
		"2.1.0.551":   "FSR 4.0.3",
		"2.2.0.0":     "FSR 4.1.0",
		"2.3.0.2740":  "FSR 4.1.1",
		"9.9.9.9":     "FSR ?",
		"":            "FSR ?",
	}
	for in, want := range cases {
		if got := fsrLabel(in); got != want {
			t.Errorf("fsrLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatFileVersion(t *testing.T) {
	cases := []struct {
		ms, ls uint32
		want   string
	}{
		{1 << 16, 39849, "1.0.0.39849"},           // 1.0.0.39849
		{2<<16 | 3, 2740, "2.3.0.2740"},           // 2.3.0.2740
		{1<<16 | 0, 2<<16 | 44374, "1.0.2.44374"}, // 1.0.2.44374
		{0, 0, "0.0.0.0"},
	}
	for _, c := range cases {
		if got := formatFileVersion(c.ms, c.ls); got != c.want {
			t.Errorf("formatFileVersion(%#x, %#x) = %q, want %q", c.ms, c.ls, got, c.want)
		}
	}
}

func TestDecodeUTF16(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"nul-terminated", []byte{0x68, 0x00, 0x69, 0x00, 0x00, 0x00}, "hi"},
		{"no terminator", []byte{0x41, 0x00, 0x42, 0x00}, "AB"},
		{"stray trailing byte", []byte{0x41, 0x00, 0x7f}, "A"},
		{"empty", nil, ""},
	}
	for _, c := range cases {
		if got := decodeUTF16(c.in); got != c.want {
			t.Errorf("%s: decodeUTF16(%v) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}
