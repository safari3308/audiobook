package storagesettings

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/secretbox"
	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/folder"
	"github.com/safari3308/audiobook/internal/storage/s3"
)

const maxLabelLen = 64

var storageNameRe = regexp.MustCompile(`^[a-z][a-z0-9]{0,19}$`)

// Input is the validated payload used to check, add, or update a Storage.
type Input struct {
	Name       string            `json:"name"`
	Label      string            `json:"label"`
	Kind       string            `json:"kind"`
	Fields     map[string]string `json:"fields"`
	Secrets    map[string]string `json:"secrets,omitempty"`
	LimitBytes int64             `json:"limitBytes"`
	TakesAudio bool              `json:"takesAudio"`
}

// ValidateName checks spec 037 Storage naming rules. "main" is allowed only for the Main Storage.
func ValidateName(name string, allowMain bool) error {
	if !storageNameRe.MatchString(name) {
		return fmt.Errorf("%w: name must be 1 to 20 lower-case letters and digits, starting with a letter", ErrInvalid)
	}
	if name == library.MainStorageName() && !allowMain {
		return fmt.Errorf("%w: the name %q is reserved for the Main Storage", ErrInvalid, name)
	}
	return nil
}

// ValidateLabel normalizes and validates a Storage label.
func ValidateLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return "", fmt.Errorf("%w: label is required", ErrInvalid)
	}
	if len(label) > maxLabelLen {
		return "", fmt.Errorf("%w: label must be at most %d characters", ErrInvalid, maxLabelLen)
	}
	for _, r := range label {
		if r < ' ' || r == 0x7f {
			return "", fmt.Errorf("%w: label contains invalid characters", ErrInvalid)
		}
	}
	return label, nil
}

type prepared struct {
	label          string
	fields         map[string]string // non-secret normalized fields to store
	rawSecrets     map[string]string // new plaintext secrets to seal (only newly entered)
	mergedCfg      storage.Config    // complete driver config for check/open
	needsCheck     bool
	addressChanged bool
	clearsSecrets  bool
	clearOldSecret bool // true when saved secrets could not be decrypted (unlock flow)
}

func validateNew(in Input, isFirst bool, existing []Record, env storage.Env, box *secretbox.Box) (prepared, error) {
	if err := ValidateName(in.Name, isFirst); err != nil {
		return prepared{}, err
	}
	if _, exists := findRecord(existing, in.Name); exists {
		return prepared{}, fmt.Errorf("%w: storage %q already exists", ErrExists, in.Name)
	}
	label, err := ValidateLabel(in.Label)
	if err != nil {
		return prepared{}, err
	}
	if in.LimitBytes < 0 {
		return prepared{}, fmt.Errorf("%w: limit must be 0 or more", ErrInvalid)
	}
	k, ok := storage.Lookup(in.Kind)
	if !ok {
		return prepared{}, fmt.Errorf("%w: unknown storage kind %q", ErrInvalid, in.Kind)
	}
	if k.HasSecrets() && box == nil {
		return prepared{}, ErrMasterKeyRequired
	}
	fields, secrets, err := splitByKind(k, in.Fields, in.Secrets)
	if err != nil {
		return prepared{}, err
	}
	cfg := mergeConfig(fields, secrets)
	if err := k.Validate(cfg); err != nil {
		return prepared{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := validateKindFormat(k.ID, fields); err != nil {
		return prepared{}, err
	}
	if err := checkNoDuplicatePlace(in.Name, k.ID, fields, existing, env); err != nil {
		return prepared{}, err
	}
	return prepared{
		label:      label,
		fields:     fields,
		rawSecrets: secrets,
		mergedCfg:  cfg,
		needsCheck: true,
	}, nil
}

func validateUpdate(cur Record, in Input, existing []Record, env storage.Env, box *secretbox.Box, decrypt func(Record) (map[string]string, error)) (prepared, error) {
	if in.Name != "" && in.Name != cur.Name {
		return prepared{}, fmt.Errorf("%w: a storage cannot be renamed", ErrInvalid)
	}
	if in.Kind != "" && in.Kind != cur.Kind {
		return prepared{}, fmt.Errorf("%w: a storage kind cannot be changed", ErrInvalid)
	}
	label, err := ValidateLabel(in.Label)
	if err != nil {
		return prepared{}, err
	}
	if in.LimitBytes < 0 {
		return prepared{}, fmt.Errorf("%w: limit must be 0 or more", ErrInvalid)
	}
	k, ok := storage.Lookup(cur.Kind)
	if !ok {
		return prepared{}, fmt.Errorf("%w: unknown storage kind %q", ErrInvalid, cur.Kind)
	}

	// If Fields is omitted on update, keep the saved fields.
	rawFields := in.Fields
	if rawFields == nil {
		rawFields = cur.Fields
	}
	fields, newSecrets, err := splitByKind(k, rawFields, in.Secrets)
	if err != nil {
		return prepared{}, err
	}
	if len(newSecrets) > 0 && k.HasSecrets() && box == nil {
		return prepared{}, ErrMasterKeyRequired
	}

	fieldsChanged := false
	addressChanged := false
	clearsSecrets := false
	for _, f := range k.Fields {
		if f.Secret {
			continue
		}
		if fields[f.Name] != cur.Fields[f.Name] {
			fieldsChanged = true
			if f.ClearsSecrets {
				clearsSecrets = true
				addressChanged = true
			}
			if f.ChangesLocation {
				addressChanged = true
			}
		}
	}

	// Meta-only change: label, limit, or takesAudio only. No check, no secret decryption required (FR-5).
	if !fieldsChanged && len(newSecrets) == 0 {
		return prepared{
			label:      label,
			fields:     fields,
			needsCheck: false,
		}, nil
	}

	// Check ClearsSecrets rule (FR-10): a new address/bucket requires entering secrets again.
	mergedSecrets := make(map[string]string, len(k.Fields))
	clearOldSecret := clearsSecrets
	if clearsSecrets {
		for _, f := range k.Fields {
			if !f.Secret {
				continue
			}
			v := newSecrets[f.Name]
			if v == "" && f.Required {
				return prepared{}, fmt.Errorf("%w: field %q must be entered again when changing the address or bucket", ErrInvalid, f.Name)
			}
			if v != "" {
				mergedSecrets[f.Name] = v
			}
		}
	} else {
		var saved map[string]string
		needSaved := false
		for _, f := range k.Fields {
			if f.Secret && newSecrets[f.Name] == "" && cur.Secrets[f.Name] != "" {
				needSaved = true
				break
			}
		}
		if needSaved {
			saved, err = decrypt(cur)
			if err != nil {
				return prepared{}, fmt.Errorf("%w: saved secrets are locked; enter all secrets again", ErrInvalid)
			}
		} else if len(cur.Secrets) > 0 && len(newSecrets) > 0 {
			// Unlock flow: caller supplied all secrets; drop any stale entries encrypted under an old key.
			if _, derr := decrypt(cur); derr != nil {
				clearOldSecret = true
			}
		}
		for _, f := range k.Fields {
			if !f.Secret {
				continue
			}
			if v := newSecrets[f.Name]; v != "" {
				mergedSecrets[f.Name] = v
			} else if v := saved[f.Name]; v != "" {
				mergedSecrets[f.Name] = v
			}
		}
	}

	cfg := mergeConfig(fields, mergedSecrets)
	if err := k.Validate(cfg); err != nil {
		return prepared{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := validateKindFormat(k.ID, fields); err != nil {
		return prepared{}, err
	}
	if err := checkNoDuplicatePlace(cur.Name, k.ID, fields, existing, env); err != nil {
		return prepared{}, err
	}
	return prepared{
		label:          label,
		fields:         fields,
		rawSecrets:     newSecrets,
		mergedCfg:      cfg,
		needsCheck:     true,
		addressChanged: addressChanged,
		clearsSecrets:  clearsSecrets,
		clearOldSecret: clearOldSecret,
	}, nil
}

func splitByKind(k storage.Kind, inFields, inSecrets map[string]string) (fields, secrets map[string]string, err error) {
	fields = map[string]string{}
	secrets = map[string]string{}
	for name, val := range inFields {
		f, ok := k.Field(name)
		if !ok {
			return nil, nil, fmt.Errorf("%w: unknown field %q", ErrInvalid, name)
		}
		if f.Secret {
			return nil, nil, fmt.Errorf("%w: secret field %q must be passed in secrets", ErrInvalid, name)
		}
		fields[name] = strings.TrimSpace(val)
	}
	for name, val := range inSecrets {
		f, ok := k.Field(name)
		if !ok {
			return nil, nil, fmt.Errorf("%w: unknown field %q", ErrInvalid, name)
		}
		if !f.Secret {
			return nil, nil, fmt.Errorf("%w: field %q is not a secret", ErrInvalid, name)
		}
		if val != "" {
			secrets[name] = val
		}
	}
	return fields, secrets, nil
}

func mergeConfig(fields, secrets map[string]string) storage.Config {
	cfg := make(storage.Config, len(fields)+len(secrets))
	for k, v := range fields {
		cfg[k] = v
	}
	for k, v := range secrets {
		cfg[k] = v
	}
	return cfg
}

func validateKindFormat(kindID string, fields map[string]string) error {
	switch kindID {
	case s3.KindID:
		if err := s3.CheckEndpoint(fields["endpoint"]); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		if err := s3.CheckBucket(fields["bucket"]); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	case folder.KindID:
		if !folder.ValidName(fields["folder"]) {
			return fmt.Errorf("%w: folder must be a single name, not a path", ErrInvalid)
		}
	}
	return nil
}

func checkNoDuplicatePlace(selfName, kindID string, fields map[string]string, existing []Record, env storage.Env) error {
	for _, other := range existing {
		if other.Name == selfName || other.Kind != kindID {
			continue
		}
		switch kindID {
		case s3.KindID:
			if bucketKey(fields["endpoint"], fields["bucket"]) == bucketKey(other.Fields["endpoint"], other.Fields["bucket"]) {
				return fmt.Errorf("%w: storage %q already uses this bucket at this endpoint", ErrInvalid, other.Name)
			}
		case folder.KindID:
			if sameOrNestedFolder(env.StorageRoot, fields["folder"], other.Fields["folder"]) {
				return fmt.Errorf("%w: folder overlaps with storage %q", ErrInvalid, other.Name)
			}
		}
	}
	return nil
}

func bucketKey(endpoint, bucket string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(endpoint), ".")) + "/" + strings.TrimSpace(bucket)
}

// sameOrNestedFolder checks whether two folder names under root refer to the same or nested directories.
func sameOrNestedFolder(root, a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if a == b || strings.EqualFold(a, b) {
		// On Linux different case can be distinct, on macOS/Windows it is the same folder.
		// Rejecting case-colliding names is safer everywhere.
		return true
	}
	if root == "" {
		return false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	pa := filepath.Join(absRoot, a)
	pb := filepath.Join(absRoot, b)
	if pathsNested(pa, pb) {
		return true
	}
	ia, errA := os.Stat(pa)
	ib, errB := os.Stat(pb)
	if errA == nil && errB == nil && os.SameFile(ia, ib) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(pa)
	rb, errB := filepath.EvalSymlinks(pb)
	if errA == nil && errB == nil && pathsNested(ra, rb) {
		return true
	}
	return false
}

func pathsNested(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if ca == cb {
		return true
	}
	sep := string(filepath.Separator)
	return strings.HasPrefix(ca, cb+sep) || strings.HasPrefix(cb, ca+sep)
}
