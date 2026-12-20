package web

import "testing"

func TestDistFS(t *testing.T) {
	fsys, err := DistFS()
	if err != nil {
		t.Fatal(err)
	}
	if fsys == nil {
		t.Fatal("nil filesystem")
	}
}
