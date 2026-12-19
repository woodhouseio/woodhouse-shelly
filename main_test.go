package main

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v2"
)

// runApp runs the real flag set in-process and calls fn from the action.
func runApp(t *testing.T, args []string, fn func(c *cli.Context) error) {
	t.Helper()
	app := &cli.App{Flags: flags(), Action: fn}
	if err := app.Run(append([]string{"woodhouse-shelly", "--store", "/tmp/unused"}, args...)); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsPrecedence(t *testing.T) {
	tests := []struct {
		name string
		env  string
		args []string
		want Settings
	}{
		{"default", "", nil, Settings{}},
		{"env", `{"debug":true}`, nil, Settings{Debug: true}},
		{"flag over env", `{"debug":true}`, []string{"--debug=false"}, Settings{}},
		{"flag", "", []string{"-v"}, Settings{Debug: true}},
		{"unset flag keeps env", `{"debug":true}`, []string{"--id", "x"}, Settings{Debug: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("WOODHOUSE_CLIENT_CONFIG", tt.env)
			runApp(t, tt.args, func(c *cli.Context) error {
				got, err := settings(c)
				if err != nil {
					t.Fatal(err)
				}
				if got != tt.want {
					t.Errorf("got %+v, want %+v", got, tt.want)
				}
				return nil
			})
		})
	}
}

func TestSettingsInvalid(t *testing.T) {
	t.Setenv("WOODHOUSE_CLIENT_CONFIG", `{"debug":"yes"}`)
	runApp(t, nil, func(c *cli.Context) error {
		if _, err := settings(c); err == nil {
			t.Error("want error")
		}
		return nil
	})
}

func TestClientConfig(t *testing.T) {
	clear := func(t *testing.T) {
		t.Setenv("WOODHOUSE_CORE_ADDR", "")
		t.Setenv("WOODHOUSE_CLIENT_ID", "")
		t.Setenv("WOODHOUSE_PAIR_TOKEN_FILE", "")
		t.Setenv("WOODHOUSE_PAIR_TOKEN", "")
	}

	t.Run("addr required", func(t *testing.T) {
		clear(t)
		runApp(t, nil, func(c *cli.Context) error {
			if _, err := clientConfig(c); err == nil {
				t.Error("want error without addr")
			}
			return nil
		})
	})
	t.Run("defaults", func(t *testing.T) {
		clear(t)
		runApp(t, []string{"--addr", "192.0.2.1:4000"}, func(c *cli.Context) error {
			cfg, err := clientConfig(c)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.ServerAddr != "192.0.2.1:4000" || cfg.ClientID != "shelly" || cfg.ClientVersion != version {
				t.Errorf("unexpected config %+v", cfg)
			}
			return nil
		})
	})
	t.Run("env", func(t *testing.T) {
		clear(t)
		t.Setenv("WOODHOUSE_CORE_ADDR", "unix:///run/woodhouse/core.sock")
		t.Setenv("WOODHOUSE_CLIENT_ID", "shelly-env")
		t.Setenv("WOODHOUSE_PAIR_TOKEN_FILE", "/run/woodhouse/token")
		runApp(t, nil, func(c *cli.Context) error {
			cfg, err := clientConfig(c)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.ServerAddr != "unix:///run/woodhouse/core.sock" || cfg.ClientID != "shelly-env" || cfg.PairTokenFile != "/run/woodhouse/token" {
				t.Errorf("unexpected config %+v", cfg)
			}
			return nil
		})
	})
	t.Run("flag over env", func(t *testing.T) {
		clear(t)
		t.Setenv("WOODHOUSE_CORE_ADDR", "unix:///run/woodhouse/core.sock")
		t.Setenv("WOODHOUSE_CLIENT_ID", "shelly-env")
		runApp(t, []string{"--addr", "192.0.2.1:4000", "--id", "flag-id"}, func(c *cli.Context) error {
			cfg, err := clientConfig(c)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.ServerAddr != "192.0.2.1:4000" || cfg.ClientID != "flag-id" {
				t.Errorf("unexpected config %+v", cfg)
			}
			return nil
		})
	})
}

// jsonTags lists the JSON property names of a struct type, skipping "-".
func jsonTags(t reflect.Type) []string {
	var names []string
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func TestClientManifest(t *testing.T) {
	raw, err := os.ReadFile("woodhouse-client.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		ID           string `json:"id"`
		ConfigSchema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"config_schema"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("woodhouse-client.json is not valid JSON: %v", err)
	}
	if m.ID != "woodhouse-shelly" {
		t.Errorf("id is %q, want woodhouse-shelly", m.ID)
	}
	var props []string
	for name := range m.ConfigSchema.Properties {
		props = append(props, name)
	}
	slices.Sort(props)
	if tags := jsonTags(reflect.TypeOf(Settings{})); !slices.Equal(props, tags) {
		t.Errorf("config_schema properties %v do not match Settings JSON tags %v", props, tags)
	}
}
