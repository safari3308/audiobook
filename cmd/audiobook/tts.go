package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/tts"
)

// ttsService is the client of the configured API. With the OpenAI-compatible one it also returns the store of
// the added voices.
func ttsService(cfg config.Config, monitor *tts.Monitor) (tts.Service, *config.VoiceStore) {
	if cfg.TTSAPI != tts.APIOpenAI {
		client := tts.New(cfg.TTSURL, cfg.TTSToken)
		client.Monitor = monitor
		return client, nil
	}
	// A Studio that still uses ./data for want of a settings file must go on doing so once a voice creates it.
	var first map[string]string
	if cfg.LegacyData {
		if dir, err := filepath.Abs(cfg.DataDir); err == nil {
			first = map[string]string{config.SettingDataDir: dir}
		}
	}
	voices := config.NewVoiceStore(cfg.SettingsFile, first)
	client := tts.NewOpenAI(cfg.TTSURL, cfg.TTSToken, cfg.TTSModel, func() ([]tts.Voice, error) {
		added, err := voices.List()
		out := make([]tts.Voice, len(added))
		for i, v := range added {
			out[i] = tts.Voice{ID: v.Code, DisplayName: v.Name, Gender: v.Gender, Languages: v.Languages, Source: tts.SourceAdded}
		}
		return out, err
	})
	client.Monitor = monitor
	return client, voices
}

const ttsUsage = "use: audiobook tts check [--url address] [--api audiobook|openai] [--model name] [--voice code] [--lang vi|en]"

// runTTS is `audiobook tts check`. It prints no token and writes no file.
func runTTS(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) == 0 || args[0] != "check" {
		return errors.New(ttsUsage)
	}
	var given tts.Endpoint
	var voice, lang string
	fs := flag.NewFlagSet("audiobook tts check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&given.URL, "url", "", "")
	fs.StringVar(&given.API, "api", "", "")
	fs.StringVar(&given.Model, "model", "", "")
	fs.StringVar(&voice, "voice", "", "")
	fs.StringVar(&lang, "lang", "", "")
	// The parser's message is not shown: it can quote a token pasted as an argument.
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		return errors.New(ttsUsage)
	}
	if lang != "" && lang != "vi" && lang != "en" {
		return errors.New("--lang must be vi or en")
	}
	endpoint, added, notices, err := config.LoadTTS(getenv, given)
	if err != nil {
		return err
	}
	for _, n := range notices {
		fmt.Fprintln(out, n)
	}
	o := tts.CheckOptions{Endpoint: endpoint, Voice: voice, Language: lang}
	for _, v := range added {
		o.Added = append(o.Added, tts.CheckVoice{ID: v.Code, Languages: v.Languages})
	}
	fmt.Fprintf(out, "Checking the %s TTS API\n", endpoint.API)
	ok := tts.Check(ctx, o, func(r tts.Result, name, detail string) {
		fmt.Fprintf(out, "%-7s %s: %s\n", r, name, detail)
	})
	if !ok {
		return errors.New("the check of the TTS service failed")
	}
	return nil
}
