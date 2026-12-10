package subcommands

import "testing"

func TestParseSize(t *testing.T) {
	valid := map[string]int64{
		"1024":   1024,
		"1KB":    1 << 10,
		"25MB":   25 << 20,
		"1GB":    1 << 30,
		"8mb":    8 << 20,
		" 5 MB ": 5 << 20,
	}
	for input, want := range valid {
		got, err := parseSize(input)
		if err != nil {
			t.Errorf("parseSize(%q): %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("parseSize(%q) = %d, want %d", input, got, want)
		}
	}

	for _, input := range []string{"", "abc", "0", "-1", "MB"} {
		if _, err := parseSize(input); err == nil {
			t.Errorf("parseSize(%q) = nil error, want error", input)
		}
	}
}
