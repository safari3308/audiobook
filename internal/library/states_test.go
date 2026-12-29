package library

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestStorages(t *testing.T) {
	p := withMD5(newPkg("T", "a1", "a2"))
	audio, rest := sizes(p)
	two := limited(t, 1000, 2000)
	plan, err := two.s.Plan(bookID, p.files, false, "nas")
	if err != nil {
		t.Fatal(err)
	}
	// What a running plan still has to send counts as used; asking claims nothing and writes nothing.
	want := []StorageState{
		{Name: "main", Label: "Cloud", Main: true, UsedBytes: &rest, LimitBytes: 1000, Reachable: true},
		{Name: "nas", Label: "nas", UsedBytes: &audio, LimitBytes: 2000, Reachable: true},
	}
	check := func() {
		t.Helper()
		if got := two.s.Storages(context.Background()); !reflect.DeepEqual(got, want) {
			data, _ := json.Marshal(got)
			t.Fatalf("%s", data)
		}
	}
	check()
	two.upload(t, p, plan, two.nas)
	check() // and is not counted twice when it has arrived

	delete(two.nas.objs, libraryKey) // blobs and no id
	want[1] = StorageState{Name: "nas", Label: "nas", UsedBytes: new(int64), LimitBytes: 2000}
	check()
	two.nas.objs[libraryKey] = []byte(`{"id":"0123","storage":"nas"}`)
	check()
	two.nas.objs = map[string][]byte{} // empty: a plan would claim it
	want[1] = StorageState{Name: "nas", Label: "nas", UsedBytes: &audio, LimitBytes: 2000, Reachable: true}
	two.main.objs, want[0].UsedBytes = map[string][]byte{}, &rest
	check()
	if len(two.nas.objs) != 0 {
		t.Fatal("asking must write nothing")
	}
	two.main.off, two.nas.off = true, true
	want = []StorageState{{Name: "main", Label: "Cloud", Main: true, UsedBytes: new(int64), LimitBytes: 1000}, {Name: "nas", Label: "nas", UsedBytes: new(int64), LimitBytes: 2000}}
	check()
}
