package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/tts"
)

// The settings in config.json. A new setting is a constant here, a line in knownSettings and, when it has
// a flag or an environment variable, its place in Load. Writers change only the settings they name, so
// settings of a newer version survive.
const (
	SettingDataDir  = "dataDir"
	SettingTTSURL   = "ttsUrl"
	SettingTTSToken = "ttsToken"
	SettingTTSAPI   = "ttsApi"
	SettingTTSModel = "ttsModel"
	// SettingLLMURL, SettingLLMToken and SettingLLMModel configure the optional OpenAI-compatible
	// Context Proofread service (spec 047).
	SettingLLMURL   = "llmUrl"
	SettingLLMToken = "llmToken"
	SettingLLMModel = "llmModel"
	// SettingPublishURL and SettingPublishToken are the Hosting a Studio is paired with and its Studio Token
	// (spec 027). They are saved together, and only by pairing.
	SettingPublishURL   = "publishUrl"
	SettingPublishToken = "publishToken"
	// SettingVoices is the list of added voices; unlike the others it is not a text (voices.go).
	SettingVoices = "addedVoices"
)

// knownSettings maps each setting to its check. The error of a check never quotes the value.
var knownSettings = map[string]func(string) error{
	SettingDataDir:  ValidateDataDir,
	SettingTTSURL:   ValidateTTSURL,
	SettingTTSToken: config.ValidateToken,
	SettingTTSAPI:   ValidateTTSAPI,
	SettingTTSModel: ValidateTTSModel,
	SettingLLMURL:   ValidateLLMURL,
	SettingLLMToken: config.ValidateToken,
	SettingLLMModel: ValidateLLMModel,

	SettingPublishURL:   ValidatePublishURL,
	SettingPublishToken: config.ValidateToken,

	config.SettingPublicURL:        config.ValidatePublicURL,
	config.SettingOIDCIssuer:       config.ValidateIssuer,
	config.SettingOIDCClientID:     config.ValidateToken,
	config.SettingOIDCClientSecret: config.ValidateToken,
	config.SettingOIDCOrgID:        config.ValidateOrgID,
	config.SettingSessionKey:       config.ValidateToken,
	config.SettingOIDCAdminEmails:  config.ValidateToken,
}

const (
	homeFolder   = ".audiobook"
	settingsName = "config.json"
	dataName     = "data"
	filePerm     = 0o600
	maxSettings  = 1 << 20
	maxModel     = 200
)

// SettingsPath is the settings file under home.
func SettingsPath(home string) string { return filepath.Join(home, homeFolder, settingsName) }

// DefaultDataDir is Studio's data folder under home.
func DefaultDataDir(home string) string { return filepath.Join(home, homeFolder, dataName) }

// ExpandHome replaces a leading "~" with home.
func ExpandHome(dir, home string) string {
	if home == "" {
		return dir
	}
	if dir == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return dir
}

// ValidateTTSURL accepts an http(s) base address without credentials, query or fragment. The messages never
// quote the address, which could hold a secret.
func ValidateTTSURL(raw string) error {
	return validateBaseURL(raw, "http://127.0.0.1:8000")
}

// ValidateLLMURL accepts an http(s) base address without credentials, query or fragment for the optional
// OpenAI-compatible Context Proofread service. The messages never quote the address.
func ValidateLLMURL(raw string) error {
	return validateBaseURL(raw, "http://127.0.0.1:11434")
}

func validateBaseURL(raw, example string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("must be an http or https address, for example %s", example)
	}
	if u.User != nil {
		return errors.New("must not contain a user name or password; use the token")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return errors.New("must not contain a query or a fragment")
	}
	return nil
}

// ValidateTTSAPI accepts the name of one of the two APIs.
func ValidateTTSAPI(api string) error {
	if api != tts.APIAudiobook && api != tts.APIOpenAI {
		return errors.New("must be audiobook or openai")
	}
	return nil
}

// ValidateTTSModel accepts the name of a model of an OpenAI-compatible service.
func ValidateTTSModel(model string) error {
	if strings.IndexFunc(model, unicode.IsControl) >= 0 {
		return errors.New("must not contain control characters")
	}
	if utf8.RuneCountInString(model) > maxModel {
		return errors.New("is too long")
	}
	return nil
}

// ValidateLLMModel accepts the name of a model for an OpenAI-compatible Context Proofread service.
func ValidateLLMModel(model string) error {
	return ValidateTTSModel(model)
}

// ValidatePublishURL accepts the address of a Hosting: https, or plain http for this machine, without
// credentials, query or fragment. The messages never quote the address.
func ValidatePublishURL(raw string) error {
	if err := ValidateTTSURL(raw); err != nil {
		return err
	}
	if validatePublishURL(raw) != nil {
		return errors.New("must use https; plain http is allowed only for localhost")
	}
	return nil
}

// ValidateDataDir accepts a folder that can be saved.
func ValidateDataDir(dir string) error {
	if strings.IndexFunc(dir, unicode.IsControl) >= 0 {
		return errors.New("must not contain control characters")
	}
	if !filepath.IsAbs(dir) && dir != "~" && !strings.HasPrefix(dir, "~/") {
		return errors.New("must be a full path")
	}
	return nil
}

// DataDirFromEnv is the folder that AUDIOBOOK_DATA_DIR names for Studio: a "~" that no shell expanded stands
// for home, unless there are Books under the name as it is written.
func DataDirFromEnv(value, home string) string {
	if book.HasBooks(value) {
		return value
	}
	return ExpandHome(value, home)
}

// SameAddress reports whether two service addresses are the same place: the scheme and host are compared
// without case, and a trailing slash or /v1 is ignored. Anything else that differs is another address.
func SameAddress(a, b string) bool { return normalizeURL(a) == normalizeURL(b) }

func normalizeURL(raw string) string {
	u, err := url.Parse(tts.BaseURL(raw))
	if err != nil {
		return raw
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	return strings.TrimRight(u.String(), "/")
}

// Settings is the content of the settings file.
type Settings struct {
	// Exists reports that there is a file.
	Exists bool
	// Values holds the known settings that are not empty.
	Values map[string]string
	// Voices are the added voices, in the order they were added.
	Voices []AddedVoice
	// Warnings are lines about content this version does not use.
	Warnings []string

	raw map[string]json.RawMessage
}

// Answered reports that a setting that Studio asks for is saved. A file may exist without one: adding a voice
// or pairing creates it, and that must not stand in for the first-run questions.
func (s Settings) Answered() bool {
	for key := range s.Values {
		if key != SettingPublishURL && key != SettingPublishToken {
			return true
		}
	}
	return false
}

// FileError says that the settings file is not valid. It never quotes the file, which may hold a token.
type FileError struct {
	Path    string
	Line    int
	Setting string
	Reason  string
}

func (e *FileError) Error() string {
	setting := ""
	if e.Setting != "" {
		setting = fmt.Sprintf(", setting %q", e.Setting)
	}
	return fmt.Sprintf("settings file %s, line %d%s: %s; nothing was changed", e.Path, e.Line, setting, e.Reason)
}

// ReadSettings reads the settings file. A missing file gives empty Settings.
func ReadSettings(path string) (Settings, error) {
	s := Settings{Values: map[string]string{}, raw: map[string]json.RawMessage{}}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("settings file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxSettings {
		return s, fmt.Errorf("settings file %s is not a normal file of a sensible size", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return s, fmt.Errorf("settings file: %w", err)
	}
	s.Exists = true
	return s, s.parse(path, bytes.TrimPrefix(data, []byte("\ufeff")))
}

func (s *Settings) parse(path string, data []byte) error {
	line := func(offset int64) int {
		offset = max(0, min(offset-1, int64(len(data))))
		return 1 + bytes.Count(data[:offset], []byte("\n"))
	}
	var whole any
	if err := json.Unmarshal(data, &whole); err != nil {
		// The parser's own message can quote the file, so only its place is used.
		offset := int64(len(data))
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			offset = syntax.Offset
		}
		return &FileError{Path: path, Line: line(offset), Setting: lastSetting(data[:min(offset, int64(len(data)))]), Reason: "the JSON is not valid"}
	}
	if _, ok := whole.(map[string]any); !ok {
		return &FileError{Path: path, Line: 1, Reason: "the file must hold one JSON object"}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		return &FileError{Path: path, Line: 1, Reason: "the JSON is not valid"}
	}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return &FileError{Path: path, Line: line(dec.InputOffset()), Reason: "the JSON is not valid"}
		}
		key, _ := token.(string)
		at := line(dec.InputOffset())
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return &FileError{Path: path, Line: at, Reason: "the JSON is not valid"}
		}
		check, known := knownSettings[key]
		if _, twice := s.raw[key]; twice {
			name := ""
			if known || key == SettingVoices {
				name = key
			}
			return &FileError{Path: path, Line: at, Setting: name, Reason: "a setting is there twice"}
		}
		s.raw[key] = value
		if key == SettingVoices {
			voices, err := parseVoices(value)
			if err != nil {
				return &FileError{Path: path, Line: at, Setting: key, Reason: err.Error()}
			}
			s.Voices = voices
			continue
		}
		if !known {
			s.Warnings = append(s.Warnings,
				fmt.Sprintf("settings file %s, line %d: a setting this version does not know; it is kept", path, at))
			continue
		}
		var text string
		if err := json.Unmarshal(value, &text); err != nil || string(value) == "null" {
			return &FileError{Path: path, Line: at, Setting: key, Reason: "must be a text in double quotes"}
		}
		if text == "" {
			continue
		}
		if err := check(text); err != nil {
			return &FileError{Path: path, Line: at, Setting: key, Reason: err.Error()}
		}
		s.Values[key] = text
	}
	return nil
}

// lastSetting names the known setting that comes last in data. Only names of our own are ever returned.
func lastSetting(data []byte) string {
	name, at := "", -1
	keys := []string{SettingVoices}
	for key := range knownSettings {
		keys = append(keys, key)
	}
	for _, key := range keys {
		if i := bytes.LastIndex(data, []byte(`"`+key+`"`)); i > at {
			name, at = key, i
		}
	}
	return name
}

// SecureSettings makes a settings file that others can read private again, and reports whether it had to.
func SecureSettings(path string) (bool, error) {
	if runtime.GOOS == "windows" { // there are no permission bits to look at
		return false, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, fmt.Errorf("settings file: %w", err)
	}
	if info.Mode().Perm()&0o077 == 0 {
		return false, nil
	}
	if err := os.Chmod(path, filePerm); err != nil {
		return false, fmt.Errorf("others can read the settings file and it cannot be made private: %w", err)
	}
	return true, nil
}

// CheckSetting says whether value can be saved as the named setting. The error never quotes the value.
func CheckSetting(name, value string) error {
	check, known := knownSettings[name]
	if !known {
		return fmt.Errorf("is not a setting")
	}
	return check(value)
}

// UpdateSettings changes the named settings in the file and leaves every other one as it is. An empty value
// removes a setting. The file is read again under a lock just before it is written to a temporary file and
// renamed, so two writers do not undo each other. A file that is not valid is left alone.
func UpdateSettings(path string, changes map[string]string) error {
	for key, value := range changes {
		check, known := knownSettings[key]
		if !known {
			return fmt.Errorf("unknown setting %q", key)
		}
		if value != "" {
			if err := check(value); err != nil {
				return fmt.Errorf("setting %q %w", key, err)
			}
		}
	}
	return changeSettings(path, func(current *Settings) error {
		for key, value := range changes {
			if value == "" {
				delete(current.raw, key)
				continue
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				return fmt.Errorf("setting %q: %w", key, err)
			}
			current.raw[key] = encoded
		}
		return nil
	})
}

// changeSettings reads the file under a lock, lets change edit its raw settings and writes it again. An error
// of change leaves the file as it was.
func changeSettings(path string, change func(current *Settings) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, config.DataDirPerm); err != nil {
		return fmt.Errorf("create settings folder: %w", err)
	}
	if err := os.Chmod(dir, config.DataDirPerm); err != nil {
		return fmt.Errorf("make settings folder private: %w", err)
	}
	unlock, err := lockDir(dir)
	if err != nil {
		return fmt.Errorf("lock settings folder: %w", err)
	}
	defer unlock()

	current, err := ReadSettings(path)
	if err != nil {
		return err
	}
	if err := change(&current); err != nil {
		return err
	}
	data, err := json.MarshalIndent(current.raw, "", "  ")
	if err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	return writeFileAtomic(path, append(data, '\n'))
}

func writeFileAtomic(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp") // created 0600
	if err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
			err = fmt.Errorf("write settings: %w", err)
		}
	}()
	if _, err = io.Copy(tmp, bytes.NewReader(data)); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
