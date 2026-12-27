package publish

import (
	"errors"
	"testing"
)

func TestHostingAddress(t *testing.T) {
	for typed, want := range map[string]string{
		"books.example.com":                   "https://books.example.com",
		" https://Books.Example.com/admin ":   "https://books.example.com",
		"https://books.example.com:8443/?a=1": "https://books.example.com:8443",
		"localhost:8080":                      "http://localhost:8080",
		"127.0.0.1:8080/":                     "http://127.0.0.1:8080",
		"http://[::1]:8080":                   "http://[::1]:8080",
		"https://localhost":                   "https://localhost",
	} {
		if got, err := hostingAddress(typed); err != nil || got != want {
			t.Errorf("%q = %q %v", typed, got, err)
		}
	}
	for _, typed := range []string{"", "http://books.example.com", "ftp://books.example.com", "https://user@books.example.com", "two words", "https://", "https://%zz"} {
		if got, err := hostingAddress(typed); !errors.Is(err, ErrBadAddress) {
			t.Errorf("%q = %q %v", typed, got, err)
		}
	}
}

func TestSwitchingKeepsPublishOut(t *testing.T) {
	m := NewManager(nil, nil, nil)
	if m.Target() != "" {
		t.Fatal(m.Target())
	}
	if err := m.beginSwitch(); err != nil {
		t.Fatal(err)
	}
	if err := m.beginSwitch(); !errors.Is(err, ErrSwitching) {
		t.Fatal(err)
	}
	if err := m.Start("x", Options{}); !errors.Is(err, ErrSwitching) {
		t.Fatal(err)
	}
	m.endSwitch()
	if err := m.Start("x", Options{}); !errors.Is(err, ErrNotConnected) {
		t.Fatal(err)
	}
}
