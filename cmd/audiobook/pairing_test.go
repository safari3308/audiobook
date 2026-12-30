package main

import (
	"context"
	"testing"

	"github.com/safari3308/audiobook/internal/activity"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/publish"
)

func TestHostingConnectionFromTheSettings(t *testing.T) {
	const url = "http://127.0.0.1:1"
	for name, c := range map[string]struct {
		cfg          studiocfg.Config
		state, host  string
		fixed, saved bool
	}{
		"nothing":     {state: publish.StateNotConnected},
		"environment": {cfg: studiocfg.Config{PublishURL: url, PublishToken: "t", PublishEnvToken: true, PublishEnvURL: true}, state: publish.StateEnvironment, host: "127.0.0.1:1", fixed: true},
		"paired":      {cfg: studiocfg.Config{PublishURL: url, PublishToken: "t", PublishPaired: true, SavedPublishURL: url, SavedPublishToken: "t"}, state: publish.StateUnreachable, host: "127.0.0.1:1"},
	} {
		c.cfg.SettingsFile = t.TempDir() + "/config.json"
		manager, connection := hostingConnection(c.cfg, nil, nil, activity.New(activity.Secrets{}))
		st := connection.State(context.Background())
		if st.State != c.state || st.Host != c.host || st.FixedAddress != c.fixed || manager.Target() != c.host || st.Name == "" {
			t.Errorf("%s: %+v", name, st)
		}
		if c.cfg.PublishPaired {
			if _, err := connection.Disconnect(context.Background()); err != nil {
				t.Fatal(err)
			}
			saved, err := studiocfg.ReadSettings(c.cfg.SettingsFile)
			if err != nil || len(saved.Values) != 0 {
				t.Errorf("%s: %v %v", name, err, saved.Values)
			}
		}
	}
}
