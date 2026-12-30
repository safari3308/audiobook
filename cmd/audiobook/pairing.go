package main

import (
	"os"
	"strings"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
)

// hostingConnection gives a Studio its publisher, with the Hosting of its settings when there is one, and the
// means to pair it with another while it runs.
func hostingConnection(cfg studiocfg.Config, store *book.Store, narration *narrate.Manager, console *activity.Log) (*publish.Manager, *publish.Connection) {
	var client *publish.Client
	if cfg.PublishURL != "" && cfg.PublishToken != "" {
		if cfg.PublishPaired {
			client = publish.NewPairedClient(cfg.PublishURL, cfg.PublishToken)
		} else {
			client = publish.NewClient(cfg.PublishURL, cfg.PublishToken)
		}
	}
	manager := publish.NewManager(store, narration, client)
	opts := publish.ConnectionOptions{
		EnvToken: cfg.PublishEnvToken, SavedURL: cfg.SavedPublishURL, SavedToken: cfg.SavedPublishToken,
		Secret: console.AddSecret, Name: computerName(),
	}
	if cfg.PublishEnvURL {
		opts.EnvURL = cfg.PublishURL
	}
	if path := cfg.SettingsFile; path != "" {
		opts.Save = func(url, token string) error {
			return studiocfg.UpdateSettings(path, map[string]string{studiocfg.SettingPublishURL: url, studiocfg.SettingPublishToken: token})
		}
	}
	return manager, publish.NewConnection(manager, opts)
}

// computerName is what the author will know this computer by on Hosting's list.
func computerName() string {
	name, err := os.Hostname()
	if err != nil {
		return "Studio"
	}
	return strings.TrimSuffix(name, ".local")
}
