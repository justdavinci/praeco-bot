package config

import (
	"testing"
	"time"
)

func TestTypingMinimum(t *testing.T) {
	t.Setenv("PRAECO_MONITOR_REPO", "owner/official")
	t.Setenv("PRAECO_ADMIN_REPO", "owner/private")
	t.Setenv("PRAECO_ADMIN_TOKEN", "test")
	t.Setenv("PRAECO_GROUP_JID", "123@g.us")
	for _, tt := range []struct {
		value string
		want  time.Duration
		valid bool
	}{
		{"0s", 0, true},
		{"2s", 2 * time.Second, true},
		{"4s", 4 * time.Second, true},
		{"4.1s", 0, false},
		{"-1s", 0, false},
		{"foo", 0, false},
	} {
		t.Run(tt.value, func(t *testing.T) {
			t.Setenv("PRAECO_TYPING_MIN", tt.value)
			c, err := Load(true)
			if (err == nil) != tt.valid {
				t.Fatalf("valid = %v, error: %v", tt.valid, err)
			}
			if tt.valid && c.TypingMin != tt.want {
				t.Fatalf("TypingMin = %s, want %s", c.TypingMin, tt.want)
			}
		})
	}
}

func TestCertamenConfiguration(t *testing.T) {
	t.Setenv("PRAECO_MONITOR_REPO", "owner/official")
	t.Setenv("PRAECO_ADMIN_REPO", "owner/private")
	t.Setenv("PRAECO_ADMIN_TOKEN", "test")
	t.Setenv("PRAECO_GROUP_JID", "123@g.us")
	for _, tt := range []struct {
		group, times string
		valid        bool
	}{
		{"", "", true}, {"456@g.us", "12:00,18:30", true},
		{"123@g.us", "", false}, {"456@lid", "", false}, {"", "12:00", false},
		{"456@g.us", "12:00,12:00", false}, {"456@g.us", "24:00", false}, {"456@g.us", "8:00", false},
	} {
		t.Setenv("PRAECO_CERTAMEN_JID", tt.group)
		t.Setenv("PRAECO_CERTAMEN_TIMES", tt.times)
		_, err := Load(true)
		if (err == nil) != tt.valid {
			t.Fatal(tt, err)
		}
	}
}
