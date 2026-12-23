package narrate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestARecordCannotNameAFileOutsideItsChapter(t *testing.T) {
	cid := "0123456789ab"
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "audio"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, ok := range map[string]bool{
		cid + "-01.m4a": true, cid + "-100.m4a": true,
		"../../secret": false, cid + "-../x.m4a": false, cid + "-.m4a": false, "ba9876543210-01.m4a": false,
	} {
		data := []byte(`{"parts":[{"file":"` + name + `"}]}`)
		if err := os.WriteFile(filepath.Join(dir, "audio", cid+".json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadRecord(dir, cid); (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
		if err := CheckRecord(cid, data); (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
	}
}
