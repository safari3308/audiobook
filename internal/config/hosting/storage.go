package hosting

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/safari3308/audiobook/internal/config"
)

// Storage kinds.
const (
	StorageFS = "fs"
	StorageS3 = "s3"
)

const (
	// MainStorage is the reserved name of the Main Storage, and its default label.
	MainStorage = "main"
	gigabyte    = 1_000_000_000
)

var storageNameRe = regexp.MustCompile(`^[a-z][a-z0-9]{0,19}$`)

// Storage is where Hosting keeps the Library: the Main Storage and, with s3, further Storages for audio. The S3
// keys are secrets.
type Storage struct {
	Kind      string
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	// RequestWarn is the daily request count that triggers a warning; 0 turns it off.
	RequestWarn int
	// Label is the name of the Main Storage shown to people; empty with fs.
	Label string
	// Limit is how many bytes the Main Storage may hold; 0 means no limit.
	Limit int64
	// Audio lists the further Storages in the order they are named.
	Audio []NamedS3
}

// NamedS3 is a further Storage. The S3 keys are secrets.
type NamedS3 struct {
	Name      string
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	// Limit is how many bytes the Storage may hold; 0 means no limit.
	Limit int64
}

// LoadStorage reads and validates the Storage settings from the environment. Errors never contain keys.
func LoadStorage(getenv func(string) string) (Storage, error) {
	st := Storage{
		Kind:      config.FirstNonEmpty(strings.ToLower(strings.TrimSpace(getenv("AUDIOBOOK_STORAGE"))), StorageFS),
		Endpoint:  strings.TrimSpace(getenv("AUDIOBOOK_S3_ENDPOINT")),
		Region:    strings.TrimSpace(getenv("AUDIOBOOK_S3_REGION")),
		Bucket:    strings.TrimSpace(getenv("AUDIOBOOK_S3_BUCKET")),
		AccessKey: getenv("AUDIOBOOK_S3_ACCESS_KEY"),
		SecretKey: getenv("AUDIOBOOK_S3_SECRET_KEY"),
	}
	further := strings.TrimSpace(getenv("AUDIOBOOK_AUDIO_STORAGES"))
	switch st.Kind {
	case StorageFS:
		if further != "" {
			return Storage{}, errors.New("AUDIOBOOK_AUDIO_STORAGES needs AUDIOBOOK_STORAGE=s3")
		}
		return st, nil
	case StorageS3:
	default:
		return Storage{}, fmt.Errorf("invalid AUDIOBOOK_STORAGE %q: use fs or s3", st.Kind)
	}
	if v := strings.TrimSpace(getenv("AUDIOBOOK_S3_REQUEST_WARN")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Storage{}, errors.New("AUDIOBOOK_S3_REQUEST_WARN must be a number, 0 or more")
		}
		st.RequestWarn = n
	}
	for _, need := range []struct{ name, value string }{
		{"AUDIOBOOK_S3_ENDPOINT", st.Endpoint}, {"AUDIOBOOK_S3_REGION", st.Region}, {"AUDIOBOOK_S3_BUCKET", st.Bucket},
		{"AUDIOBOOK_S3_ACCESS_KEY", st.AccessKey}, {"AUDIOBOOK_S3_SECRET_KEY", st.SecretKey},
	} {
		if need.value == "" {
			return Storage{}, fmt.Errorf("%s is required when AUDIOBOOK_STORAGE=s3", need.name)
		}
	}
	if err := checkEndpoint("AUDIOBOOK_S3_ENDPOINT", st.Endpoint); err != nil {
		return Storage{}, err
	}
	st.Label = config.FirstNonEmpty(strings.TrimSpace(getenv("AUDIOBOOK_S3_LABEL")), MainStorage)
	var err error
	if st.Limit, err = storageLimit(getenv, "AUDIOBOOK_S3_LIMIT_GB"); err != nil {
		return Storage{}, err
	}
	if further != "" {
		if st.Audio, err = loadAudioStorages(getenv, further, st); err != nil {
			return Storage{}, err
		}
		if slices.ContainsFunc(st.Audio, func(a NamedS3) bool { return a.Name == st.Label }) {
			return Storage{}, fmt.Errorf("AUDIOBOOK_S3_LABEL is the name of another storage in AUDIOBOOK_AUDIO_STORAGES: messages could not tell them apart")
		}
	}
	return st, nil
}

// loadAudioStorages reads the Storages named in list. No two Storages, main included, may be the same bucket.
func loadAudioStorages(getenv func(string) string, list string, main Storage) ([]NamedS3, error) {
	names := map[string]bool{}
	buckets := map[string]string{bucketKey(main.Endpoint, main.Bucket): MainStorage}
	var out []NamedS3
	for i, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		// A name that does not match is not quoted: it could be a pasted secret.
		if !storageNameRe.MatchString(name) {
			return nil, fmt.Errorf("AUDIOBOOK_AUDIO_STORAGES: name %d must be 1 to 20 lower-case letters and digits, starting with a letter", i+1)
		}
		if name == MainStorage {
			return nil, fmt.Errorf("AUDIOBOOK_AUDIO_STORAGES: the name %q is reserved", MainStorage)
		}
		if names[name] {
			return nil, fmt.Errorf("AUDIOBOOK_AUDIO_STORAGES names %q twice", name)
		}
		names[name] = true
		s, err := loadNamedS3(getenv, name)
		if err != nil {
			return nil, err
		}
		key := bucketKey(s.Endpoint, s.Bucket)
		if other, ok := buckets[key]; ok {
			return nil, fmt.Errorf("the Storages %q and %q are the same bucket at the same endpoint", other, name)
		}
		buckets[key] = name
		out = append(out, s)
	}
	return out, nil
}

func loadNamedS3(getenv func(string) string, name string) (NamedS3, error) {
	prefix := "AUDIOBOOK_STORAGE_" + strings.ToUpper(name) + "_"
	s := NamedS3{
		Name:      name,
		Endpoint:  strings.TrimSpace(getenv(prefix + "ENDPOINT")),
		Region:    strings.TrimSpace(getenv(prefix + "REGION")),
		Bucket:    strings.TrimSpace(getenv(prefix + "BUCKET")),
		AccessKey: getenv(prefix + "ACCESS_KEY"),
		SecretKey: getenv(prefix + "SECRET_KEY"),
	}
	for _, need := range []struct{ key, value string }{
		{"ENDPOINT", s.Endpoint}, {"REGION", s.Region}, {"BUCKET", s.Bucket},
		{"ACCESS_KEY", s.AccessKey}, {"SECRET_KEY", s.SecretKey},
	} {
		if need.value == "" {
			return NamedS3{}, fmt.Errorf("%s%s is required because AUDIOBOOK_AUDIO_STORAGES names %q", prefix, need.key, name)
		}
	}
	if err := checkEndpoint(prefix+"ENDPOINT", s.Endpoint); err != nil {
		return NamedS3{}, err
	}
	var err error
	s.Limit, err = storageLimit(getenv, prefix+"LIMIT_GB")
	return s, err
}

// checkEndpoint accepts a bare host name. The value is not quoted: it could carry credentials.
func checkEndpoint(name, endpoint string) error {
	if strings.ContainsAny(endpoint, "/:@ ") {
		return fmt.Errorf("%s must be a host name without scheme, port or path (https is always used)", name)
	}
	return nil
}

// storageLimit reads a limit in whole GB and returns bytes; 0 or nothing means no limit.
func storageLimit(getenv func(string) string, name string) (int64, error) {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 || n > math.MaxInt64/gigabyte {
		return 0, fmt.Errorf("%s must be a whole number of GB, 0 or more", name)
	}
	return n * gigabyte, nil
}

// bucketKey tells two buckets apart. Host names do not differ by case or by a final dot.
func bucketKey(endpoint, bucket string) string {
	return strings.ToLower(strings.TrimSuffix(endpoint, ".")) + "/" + bucket
}
