package config

import "testing"

func TestSignInAddresses(t *testing.T) {
	for _, bad := range []string{"https://bookstudio.example.com:", "https://bookstudio.example.com.", "https://bookstudio.example.com.:8443"} {
		if ValidatePublicURL(bad) == nil {
			t.Errorf("public address %q was accepted: a browser would send another name", bad)
		}
	}
	for _, good := range []string{"http://[::1]:9000", "http://[::1]", "http://localhost", "http://127.0.0.1:9000"} {
		if err := ValidateIssuer(good); err != nil {
			t.Errorf("issuer %q: %v", good, err)
		}
	}
	if ValidateIssuer("http://[2001:db8::1]:9000") == nil {
		t.Error("plain http to another machine was accepted")
	}
}
