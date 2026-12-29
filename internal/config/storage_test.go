package config

import (
	"maps"
	"reflect"
	"strings"
	"testing"
)

const secretMark = "do-not-print"

func s3Env(extra map[string]string) map[string]string {
	m := map[string]string{
		"AUDIOBOOK_STORAGE": "s3", "AUDIOBOOK_S3_ENDPOINT": "objects.example.com", "AUDIOBOOK_S3_REGION": "region-1",
		"AUDIOBOOK_S3_BUCKET": "books", "AUDIOBOOK_S3_ACCESS_KEY": "main-access-" + secretMark,
		"AUDIOBOOK_S3_SECRET_KEY": "main-secret-" + secretMark,
	}
	maps.Copy(m, extra)
	return m
}

func twoFurther() map[string]string {
	m := s3Env(map[string]string{"AUDIOBOOK_AUDIO_STORAGES": " nas , disk2 "})
	for _, p := range []string{"NAS", "DISK2"} {
		m["AUDIOBOOK_STORAGE_"+p+"_ENDPOINT"] = strings.ToLower(p) + ".example.com"
		m["AUDIOBOOK_STORAGE_"+p+"_REGION"] = "region-2"
		m["AUDIOBOOK_STORAGE_"+p+"_BUCKET"] = "books"
		m["AUDIOBOOK_STORAGE_"+p+"_ACCESS_KEY"] = p + "-access-" + secretMark
		m["AUDIOBOOK_STORAGE_"+p+"_SECRET_KEY"] = p + "-secret-" + secretMark
	}
	return m
}

func TestLoadStorageTodaysEnv(t *testing.T) {
	got, err := LoadStorage(env(s3Env(map[string]string{"AUDIOBOOK_S3_REQUEST_WARN": "5"})))
	want := Storage{Kind: StorageS3, Endpoint: "objects.example.com", Region: "region-1", Bucket: "books",
		AccessKey: "main-access-" + secretMark, SecretKey: "main-secret-" + secretMark, RequestWarn: 5, Label: "main"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("err = %v, label = %q, limit = %d, further = %d", err, got.Label, got.Limit, len(got.Audio))
	}
	// With fs, the settings of the Main Storage bucket are not looked at.
	got, err = LoadStorage(env(map[string]string{"AUDIOBOOK_S3_LIMIT_GB": "x", "AUDIOBOOK_S3_LABEL": "cloud", "AUDIOBOOK_AUDIO_STORAGES": " "}))
	if err != nil || !reflect.DeepEqual(got, Storage{Kind: StorageFS}) {
		t.Fatalf("fs: err = %v", err)
	}
}

func TestLoadStorageFurther(t *testing.T) {
	m := twoFurther()
	m["AUDIOBOOK_S3_LABEL"], m["AUDIOBOOK_S3_LIMIT_GB"] = " Cloud ", "20"
	m["AUDIOBOOK_STORAGE_NAS_LIMIT_GB"], m["AUDIOBOOK_STORAGE_DISK2_LIMIT_GB"] = "500", "0"
	st, err := LoadStorage(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if st.Label != "Cloud" || st.Limit != 20_000_000_000 {
		t.Fatalf("main: label = %q, limit = %d", st.Label, st.Limit)
	}
	want := []NamedS3{
		{Name: "nas", Endpoint: "nas.example.com", Region: "region-2", Bucket: "books",
			AccessKey: "NAS-access-" + secretMark, SecretKey: "NAS-secret-" + secretMark, Limit: 500_000_000_000},
		{Name: "disk2", Endpoint: "disk2.example.com", Region: "region-2", Bucket: "books",
			AccessKey: "DISK2-access-" + secretMark, SecretKey: "DISK2-secret-" + secretMark},
	}
	if !reflect.DeepEqual(st.Audio, want) {
		t.Fatalf("further Storages differ: %d read", len(st.Audio))
	}
	// Another bucket at the same endpoint is another Storage.
	m["AUDIOBOOK_STORAGE_NAS_ENDPOINT"], m["AUDIOBOOK_STORAGE_NAS_BUCKET"] = "objects.example.com", "audio"
	if _, err := LoadStorage(env(m)); err != nil {
		t.Fatal(err)
	}
}

func TestLoadStorageRefused(t *testing.T) {
	type mutate = func(m map[string]string)
	set := func(k, v string) mutate { return func(m map[string]string) { m[k] = v } }
	cases := map[string]struct {
		mut  mutate
		want string
	}{
		"fs with others":           {set("AUDIOBOOK_STORAGE", "fs"), "needs AUDIOBOOK_STORAGE=s3"},
		"unset kind":               {set("AUDIOBOOK_STORAGE", ""), "needs AUDIOBOOK_STORAGE=s3"},
		"upper case":               {set("AUDIOBOOK_AUDIO_STORAGES", "nas,Disk2"), "name 2 must be"},
		"digit first":              {set("AUDIOBOOK_AUDIO_STORAGES", "2disk"), "name 1 must be"},
		"too long":                 {set("AUDIOBOOK_AUDIO_STORAGES", strings.Repeat("a", 21)), "name 1 must be"},
		"pasted secret":            {set("AUDIOBOOK_AUDIO_STORAGES", "nas,Key-"+secretMark), "name 2 must be"},
		"trailing comma":           {set("AUDIOBOOK_AUDIO_STORAGES", "nas,"), "name 2 must be"},
		"main labelled as another": {set("AUDIOBOOK_S3_LABEL", " nas "), "AUDIOBOOK_S3_LABEL"},
		"reserved":                 {set("AUDIOBOOK_AUDIO_STORAGES", "main"), "reserved"},
		"named twice":              {set("AUDIOBOOK_AUDIO_STORAGES", "nas,nas"), "twice"},
		"same as main":             {set("AUDIOBOOK_STORAGE_NAS_ENDPOINT", "Objects.Example.com."), `"main" and "nas"`},
		"same as another":          {set("AUDIOBOOK_STORAGE_DISK2_ENDPOINT", "nas.example.com"), `"nas" and "disk2"`},
		"scheme":                   {set("AUDIOBOOK_STORAGE_NAS_ENDPOINT", "https://u:"+secretMark+"@nas.example.com"), "AUDIOBOOK_STORAGE_NAS_ENDPOINT must be"},
		"limit text":               {set("AUDIOBOOK_STORAGE_NAS_LIMIT_GB", "much"), "AUDIOBOOK_STORAGE_NAS_LIMIT_GB must be"},
		"limit negative":           {set("AUDIOBOOK_S3_LIMIT_GB", "-1"), "AUDIOBOOK_S3_LIMIT_GB must be"},
		"limit fraction":           {set("AUDIOBOOK_S3_LIMIT_GB", "1.5"), "AUDIOBOOK_S3_LIMIT_GB must be"},
		"limit overflow":           {set("AUDIOBOOK_S3_LIMIT_GB", "9223372037"), "AUDIOBOOK_S3_LIMIT_GB must be"},
		"name not defined":         {set("AUDIOBOOK_AUDIO_STORAGES", "other"), "AUDIOBOOK_STORAGE_OTHER_ENDPOINT is required"},
	}
	for _, key := range []string{"ENDPOINT", "REGION", "BUCKET", "ACCESS_KEY", "SECRET_KEY"} {
		name := "AUDIOBOOK_STORAGE_DISK2_" + key
		cases["missing "+key] = struct {
			mut  mutate
			want string
		}{func(m map[string]string) { delete(m, name) }, name + " is required"}
	}
	for label, tc := range cases {
		m := twoFurther()
		tc.mut(m)
		st, err := LoadStorage(env(m))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", label, err, tc.want)
			continue
		}
		if strings.Contains(err.Error(), secretMark) || !reflect.DeepEqual(st, Storage{}) {
			t.Errorf("%s: a key leaked or settings were returned", label)
		}
		if _, err := Load([]string{"--mode", "hosting"}, env(m)); err == nil || strings.Contains(err.Error(), secretMark) {
			t.Errorf("%s: Hosting must refuse to start without printing keys", label)
		}
	}
}
