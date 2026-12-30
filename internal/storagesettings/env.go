package storagesettings

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strings"

	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/secretbox"
	"github.com/safari3308/audiobook/internal/storage/folder"
	"github.com/safari3308/audiobook/internal/storage/s3"
)

var baseEnvVars = []string{
	"AUDIOBOOK_STORAGE",
	"AUDIOBOOK_S3_ENDPOINT",
	"AUDIOBOOK_S3_REGION",
	"AUDIOBOOK_S3_BUCKET",
	"AUDIOBOOK_S3_ACCESS_KEY",
	"AUDIOBOOK_S3_SECRET_KEY",
	"AUDIOBOOK_S3_LABEL",
	"AUDIOBOOK_S3_LIMIT_GB",
	"AUDIOBOOK_AUDIO_STORAGES",
}

var perAudioSuffixes = []string{
	"ENDPOINT",
	"REGION",
	"BUCKET",
	"ACCESS_KEY",
	"SECRET_KEY",
	"LIMIT_GB",
}

// HasEnvStorage reports whether any legacy environment variable configuring Storages is set.
func HasEnvStorage(getenv func(string) string) bool {
	return len(EnvStorageVars(getenv)) > 0
}

// EnvStorageVars returns the sorted list of legacy Storage environment variables currently set
// (excluding AUDIOBOOK_STORAGE_ROOT and AUDIOBOOK_S3_REQUEST_WARN, which remain server settings).
func EnvStorageVars(getenv func(string) string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if !seen[k] && strings.TrimSpace(getenv(k)) != "" {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, k := range baseEnvVars {
		add(k)
	}
	if list := strings.TrimSpace(getenv("AUDIOBOOK_AUDIO_STORAGES")); list != "" {
		for name := range strings.SplitSeq(list, ",") {
			name = strings.TrimSpace(name)
			if !storageNameRe.MatchString(name) {
				continue
			}
			prefix := "AUDIOBOOK_STORAGE_" + strings.ToUpper(name) + "_"
			for _, suffix := range perAudioSuffixes {
				add(prefix + suffix)
			}
		}
	}
	sort.Strings(out)
	return out
}

// loadEnvRecords parses legacy environment Storage settings into Records and optional plaintext
// secret maps (used for read-only fallback when no master key is set). When box is non-nil,
// secrets are sealed into Record.Secrets.
func loadEnvRecords(getenv func(string) string, box *secretbox.Box) (records []Record, rawSecrets map[string]map[string]string, cfg hostingcfg.Storage, err error) {
	cfg, err = hostingcfg.LoadStorage(getenv)
	if err != nil {
		return nil, nil, hostingcfg.Storage{}, err
	}
	rawSecrets = map[string]map[string]string{}
	if cfg.Kind == hostingcfg.StorageFS {
		records = append(records, Record{
			Name:       hostingcfg.MainStorage,
			Label:      hostingcfg.MainStorage,
			Kind:       folder.KindID,
			Fields:     map[string]string{"folder": hostingcfg.MainStorage},
			Secrets:    map[string]string{},
			LimitBytes: 0,
			TakesAudio: true,
			Main:       true,
			Position:   0,
		})
		return records, rawSecrets, cfg, nil
	}

	mainRaw := map[string]string{
		"accessKey": cfg.AccessKey,
		"secretKey": cfg.SecretKey,
	}
	mainSealed, err := sealAll(box, hostingcfg.MainStorage, mainRaw)
	if err != nil {
		return nil, nil, hostingcfg.Storage{}, err
	}
	label := cfg.Label
	if label == "" {
		label = hostingcfg.MainStorage
	}
	records = append(records, Record{
		Name:       hostingcfg.MainStorage,
		Label:      label,
		Kind:       s3.KindID,
		Fields:     map[string]string{"endpoint": cfg.Endpoint, "region": cfg.Region, "bucket": cfg.Bucket},
		Secrets:    mainSealed,
		HasSecrets: hasSecretsMap(mainRaw),
		LimitBytes: cfg.Limit,
		TakesAudio: true,
		Main:       true,
		Position:   0,
	})
	rawSecrets[hostingcfg.MainStorage] = mainRaw

	for i, a := range cfg.Audio {
		aRaw := map[string]string{
			"accessKey": a.AccessKey,
			"secretKey": a.SecretKey,
		}
		aSealed, err := sealAll(box, a.Name, aRaw)
		if err != nil {
			return nil, nil, hostingcfg.Storage{}, err
		}
		records = append(records, Record{
			Name:       a.Name,
			Label:      a.Name,
			Kind:       s3.KindID,
			Fields:     map[string]string{"endpoint": a.Endpoint, "region": a.Region, "bucket": a.Bucket},
			Secrets:    aSealed,
			HasSecrets: hasSecretsMap(aRaw),
			LimitBytes: a.Limit,
			TakesAudio: true,
			Main:       false,
			Position:   i + 1,
		})
		rawSecrets[a.Name] = aRaw
	}
	return records, rawSecrets, cfg, nil
}

func hasSecretsMap(secrets map[string]string) map[string]bool {
	var out map[string]bool
	for k, v := range secrets {
		if v == "" {
			continue
		}
		if out == nil {
			out = make(map[string]bool, len(secrets))
		}
		out[k] = true
	}
	return out
}

func sealAll(box *secretbox.Box, storageName string, secrets map[string]string) (map[string]string, error) {
	if box == nil || len(secrets) == 0 {
		return map[string]string{}, nil
	}
	out := make(map[string]string, len(secrets))
	for field, val := range secrets {
		if val == "" {
			continue
		}
		sealed, err := box.Seal(storageName, field, val)
		if err != nil {
			return nil, fmt.Errorf("encrypt secret %q for storage %q: %w", field, storageName, err)
		}
		out[field] = base64.StdEncoding.EncodeToString(sealed)
	}
	return out, nil
}
