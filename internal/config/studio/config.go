// Package studio parses and validates the runtime configuration of Studio.
package studio

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/tts"
)

const (
	defaultAddr = "127.0.0.1:9393"
	// DefaultTTSURL is where the TTS service listens when nothing says otherwise.
	DefaultTTSURL = "http://127.0.0.1:8000"
	// RefusedHostingMode is returned when the legacy mode selects Hosting.
	RefusedHostingMode = "Hosting is now a program of its own: audiobook-hosting"
)

// Config is the validated runtime configuration of Studio.
type Config struct {
	Addr    string
	DataDir string
	// TTSURL and TTSToken locate the TTS Service. TTSToken is a secret. TTSAPI is the API it speaks, and
	// TTSModel the model to ask an OpenAI-compatible one for.
	TTSURL   string
	TTSToken string
	TTSAPI   string
	TTSModel string
	// LLMURL, LLMToken and LLMModel configure the optional OpenAI-compatible Context Proofread service
	// (spec 047). LLMToken is a secret and is never logged or returned by any API.
	LLMURL          string
	LLMToken        string
	LLMModel        string
	LLMTokenFromEnv bool
	// PublishURL is the Hosting base URL Studio publishes to. PublishToken is what Studio sends: the shared
	// secret, or its Studio Token.
	PublishURL   string
	PublishToken string
	// The next fields say where the two above come from (spec 027). PublishPaired: the token is the saved
	// Studio Token. The Saved values are that pairing, whether or not it is used.
	PublishPaired     bool
	PublishEnvURL     bool
	PublishEnvToken   bool
	SavedPublishURL   string
	SavedPublishToken string
	// SettingsFile is Studio's settings file, empty without a home folder. HasSettings reports that it exists.
	SettingsFile string
	HasSettings  bool
	// LegacyData reports that DataDir is the old "./data", because the Books are still there.
	LegacyData bool
	// Notices are lines to print before Studio starts. They never hold a secret.
	Notices []string
	// SignIn holds the settings of Studio's sign-in that are there, by the name of their environment variable
	// (spec 029). It holds secrets.
	SignIn map[string]string
	// AllowInsecureLAN lets Studio listen beyond loopback, and then also answer to the names and addresses of a
	// home network.
	AllowInsecureLAN bool
}

// Load reads flags, environment variables and the settings file, and validates them. Each setting comes from
// the first of these that has it, then from the default. getenv is os.Getenv in production and a map lookup
// in tests.
func Load(args []string, getenv func(string) string) (Config, error) {
	fs, modeFlag, addrFlag, dataDirFlag := config.Flags("audiobook")
	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}
	mode := config.FirstNonEmpty(*modeFlag, getenv("AUDIOBOOK_MODE"))
	if err := config.CheckMode(mode, "studio", "hosting", RefusedHostingMode); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		// The argument is not quoted: it could be a pasted secret.
		return Config{}, errors.New("unexpected argument; the commands are backup, restore, setup and tts, and come first")
	}

	addr := config.FirstNonEmpty(*addrFlag, getenv("AUDIOBOOK_ADDR"), defaultAddr)
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return Config{}, fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	allowLAN := strings.EqualFold(getenv("AUDIOBOOK_ALLOW_INSECURE_LAN"), "true")
	if !config.IsLoopback(addr) && !allowLAN {
		return Config{}, fmt.Errorf(
			"studio must listen on a loopback address, got %q (set AUDIOBOOK_ALLOW_INSECURE_LAN=true to override)", addr)
	}

	cfg := Config{Addr: addr, TTSToken: getenv("AUDIOBOOK_TTS_TOKEN")}
	if err := cfg.loadSettings(*dataDirFlag, getenv); err != nil {
		return Config{}, err
	}

	publishURL := strings.TrimRight(config.FirstNonEmpty(getenv("AUDIOBOOK_PUBLISH_URL")), "/")
	if publishURL != "" {
		if err := validatePublishURL(publishURL); err != nil {
			return Config{}, err
		}
	}
	if strings.EqualFold(strings.TrimSpace(getenv("AUDIOBOOK_DEV_NO_AUTH")), "true") {
		return Config{}, errors.New("AUDIOBOOK_DEV_NO_AUTH=true is allowed only for Hosting on a loopback address")
	}

	cfg.PublishURL, cfg.PublishToken = publishURL, getenv("AUDIOBOOK_PUBLISH_TOKEN")
	cfg.resolvePublish()
	cfg.AllowInsecureLAN = allowLAN
	return cfg, nil
}

// loadSettings fills the settings that Studio also takes from the settings file.
func (c *Config) loadSettings(flagDataDir string, getenv func(string) string) error {
	home := config.HomeDir(getenv)
	var saved Settings
	if home != "" {
		var err error
		path := SettingsPath(home)
		if saved, err = ReadSettings(path); err != nil {
			return err
		}
		c.SettingsFile, c.HasSettings, c.Notices = path, saved.Answered(), saved.Warnings
		if saved.Exists {
			fixed, err := SecureSettings(path)
			if err != nil {
				return err
			}
			if fixed {
				c.Notices = append(c.Notices, "others could read "+path+"; it is now private (0600)")
			}
		}
	}

	c.DataDir = config.FirstNonEmpty(flagDataDir, DataDirFromEnv(config.FirstNonEmpty(getenv("AUDIOBOOK_DATA_DIR")), home),
		ExpandHome(saved.Values[SettingDataDir], home))
	if c.DataDir == "" {
		if home == "" {
			return errors.New("no home folder: give the folder for the Books with --data-dir")
		}
		c.DataDir = DefaultDataDir(home)
		// An update must never show an empty list instead of the Books that are in ./data.
		if !saved.Answered() && !book.HasBooks(c.DataDir) && book.HasBooks(config.LegacyDataDir) {
			c.DataDir, c.LegacyData = config.LegacyDataDir, true
		}
	}

	// With settings there is no copy any more, so say where the Books are instead of only showing none.
	if saved.Answered() && !book.HasBooks(c.DataDir) && book.HasBooks(config.LegacyDataDir) {
		old, err := filepath.Abs(config.LegacyDataDir)
		if err != nil {
			return fmt.Errorf("old data folder: %w", err)
		}
		c.Notices = append(c.Notices, fmt.Sprintf(
			"%s has no Books, and %s has some; to use those, run `audiobook setup` and give that folder for the Books",
			c.DataDir, old))
	}

	c.SavedPublishURL, c.SavedPublishToken = saved.Values[SettingPublishURL], saved.Values[SettingPublishToken]
	c.SignIn = loadSignIn(saved, getenv)

	endpoint, notices, err := resolveTTS(saved, getenv, tts.Endpoint{Token: c.TTSToken})
	if err != nil {
		return err
	}
	c.TTSURL, c.TTSToken, c.TTSAPI, c.TTSModel = endpoint.URL, endpoint.Token, endpoint.API, endpoint.Model
	c.Notices = append(c.Notices, notices...)

	llmURL, llmToken, llmModel, llmTokenFromEnv, llmNotices, err := resolveLLM(saved, getenv)
	if err != nil {
		return err
	}
	c.LLMURL, c.LLMToken, c.LLMModel, c.LLMTokenFromEnv = llmURL, llmToken, llmModel, llmTokenFromEnv
	c.Notices = append(c.Notices, llmNotices...)
	return nil
}

// resolveLLM chooses optional Context Proofread settings from the environment and then the settings file.
// A saved token is sent only to the address it was saved with.
func resolveLLM(saved Settings, getenv func(string) string) (rawURL, token, model string, tokenFromEnv bool, notices []string, err error) {
	rawURL = config.FirstNonEmpty(getenv("AUDIOBOOK_LLM_URL"), saved.Values[SettingLLMURL])
	if rawURL != "" {
		if err := ValidateLLMURL(rawURL); err != nil {
			return "", "", "", false, nil, fmt.Errorf("invalid AUDIOBOOK_LLM_URL: it %w", err)
		}
		rawURL = strings.TrimRight(rawURL, "/")
	}
	model = config.FirstNonEmpty(getenv("AUDIOBOOK_LLM_MODEL"), saved.Values[SettingLLMModel])
	if model != "" {
		if err := ValidateLLMModel(model); err != nil {
			return "", "", "", false, nil, fmt.Errorf("invalid AUDIOBOOK_LLM_MODEL: it %w", err)
		}
	}
	token = getenv("AUDIOBOOK_LLM_TOKEN")
	tokenFromEnv = token != ""
	if savedToken := saved.Values[SettingLLMToken]; token == "" && savedToken != "" {
		savedURL := saved.Values[SettingLLMURL]
		if rawURL != "" && savedURL != "" && SameAddress(rawURL, savedURL) {
			token = savedToken
		} else if rawURL != "" {
			notices = append(notices, "the saved LLM token is not used: it was saved for another address than AUDIOBOOK_LLM_URL")
		}
	}
	return rawURL, token, model, tokenFromEnv, notices, nil
}

// resolvePublish mixes the Hosting settings of the environment with the saved pairing. The environment wins,
// and a saved Studio Token is used only for the address it was paired with.
func (c *Config) resolvePublish() {
	c.PublishEnvURL, c.PublishEnvToken = c.PublishURL != "", c.PublishToken != ""
	if c.PublishURL == "" {
		c.PublishURL = strings.TrimRight(c.SavedPublishURL, "/")
	}
	if c.PublishEnvToken || c.SavedPublishToken == "" {
		return
	}
	if c.PublishURL != "" && SameAddress(c.PublishURL, c.SavedPublishURL) {
		c.PublishToken, c.PublishPaired = c.SavedPublishToken, true
		return
	}
	c.Notices = append(c.Notices, "the saved Studio Token is not used: it was saved for another address than AUDIOBOOK_PUBLISH_URL")
}

// loadSignIn takes each sign-in setting from the environment and else from the settings file.
func loadSignIn(saved Settings, getenv func(string) string) map[string]string {
	var values map[string]string
	for _, s := range config.SignInSettings {
		value := getenv(s.Env)
		if strings.TrimSpace(value) == "" && s.Setting != "" {
			value = saved.Values[s.Setting]
		}
		if strings.TrimSpace(value) != "" {
			if values == nil {
				values = map[string]string{}
			}
			values[s.Env] = value
		}
	}
	return values
}

// SignInOn reports that Studio is to ask for sign-in: one of its settings is there. Whether they are complete
// is checked when Studio starts, so that setup can still run and mend them.
func (c Config) SignInOn() bool {
	for _, s := range config.SignInSettings {
		if s.Alone && c.SignIn[s.Env] != "" {
			return true
		}
	}
	return false
}

// SignInValue is the value of a sign-in setting, by the name of its environment variable.
func (c Config) SignInValue(env string) string { return c.SignIn[env] }

// resolveTTS chooses each setting of the TTS Service from given, the environment, the settings file and the
// default, in this order. given.Token is the token of the environment.
func resolveTTS(saved Settings, getenv func(string) string, given tts.Endpoint) (tts.Endpoint, []string, error) {
	out := tts.Endpoint{Token: given.Token}
	ttsURL := config.FirstNonEmpty(given.URL, getenv("AUDIOBOOK_TTS_URL"), saved.Values[SettingTTSURL], DefaultTTSURL)
	if err := ValidateTTSURL(ttsURL); err != nil {
		name := "AUDIOBOOK_TTS_URL" // the file's own value is already checked
		if given.URL != "" {
			name = "--url"
		}
		return out, nil, fmt.Errorf("invalid %s: it %w", name, err)
	}
	out.URL = strings.TrimRight(ttsURL, "/")

	out.API = config.FirstNonEmpty(given.API, getenv("AUDIOBOOK_TTS_API"), saved.Values[SettingTTSAPI], tts.APIAudiobook)
	if err := ValidateTTSAPI(out.API); err != nil {
		name := "AUDIOBOOK_TTS_API"
		if given.API != "" {
			name = "--api"
		}
		return out, nil, fmt.Errorf("invalid %s: it %w", name, err)
	}
	out.Model = config.FirstNonEmpty(given.Model, getenv("AUDIOBOOK_TTS_MODEL"), saved.Values[SettingTTSModel])
	if err := ValidateTTSModel(out.Model); err != nil {
		name := "AUDIOBOOK_TTS_MODEL"
		if given.Model != "" {
			name = "--model"
		}
		return out, nil, fmt.Errorf("invalid %s: it %w", name, err)
	}

	// A saved token is sent only to the address it was saved with.
	var notices []string
	if token := saved.Values[SettingTTSToken]; out.Token == "" && token != "" {
		if SameAddress(out.URL, config.FirstNonEmpty(saved.Values[SettingTTSURL], DefaultTTSURL)) {
			out.Token = token
		} else {
			other := "AUDIOBOOK_TTS_URL"
			if given.URL != "" {
				other = "--url"
			}
			notices = append(notices, "the saved TTS token is not used: it was saved for another address than "+other)
		}
	}
	return out, notices, nil
}

// CheckTTSSettings reports what is missing to use the TTS Service. It is asked only when the Studio starts,
// after the first-run questions had their chance.
func (c Config) CheckTTSSettings() error {
	if c.TTSAPI == tts.APIOpenAI && c.TTSModel == "" {
		return errors.New("the OpenAI-compatible TTS API needs a model: run `audiobook setup` or set AUDIOBOOK_TTS_MODEL")
	}
	return nil
}

// LoadTTS resolves the settings of the TTS Service alone, for `audiobook tts check`. The empty fields of
// given come from the environment and the settings file; the token never comes from given.
func LoadTTS(getenv func(string) string, given tts.Endpoint) (tts.Endpoint, []AddedVoice, []string, error) {
	var saved Settings
	if home := config.HomeDir(getenv); home != "" {
		var err error
		if saved, err = ReadSettings(SettingsPath(home)); err != nil {
			return tts.Endpoint{}, nil, nil, err
		}
	}
	given.Token = getenv("AUDIOBOOK_TTS_TOKEN")
	out, notices, err := resolveTTS(saved, getenv, given)
	return out, saved.Voices, notices, err
}

// EnsureDataDir creates the data directory with owner-only permissions.
func (c Config) EnsureDataDir() error { return config.EnsureDataDir(c.DataDir) }

// validatePublishURL requires https, or plain http only when the target is a loopback host. Error
// messages never echo the URL, which could carry credentials.
func validatePublishURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("invalid AUDIOBOOK_PUBLISH_URL: use an https URL")
	}
	if u.User != nil {
		return errors.New("AUDIOBOOK_PUBLISH_URL must not contain credentials; use AUDIOBOOK_PUBLISH_TOKEN")
	}
	if u.Scheme == "http" && !config.IsLoopback(net.JoinHostPort(u.Hostname(), "0")) {
		return errors.New("AUDIOBOOK_PUBLISH_URL must use https (plain http is allowed only for localhost)")
	}
	return nil
}
