package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/jimjibone/log"
	"github.com/jimjibone/wh/v2/bridges"
	"github.com/jimjibone/wh/v2/clients"
	"github.com/jimjibone/wh/v2/shared/stores"
	"github.com/urfave/cli/v2"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

// defaultClientID is the bridge ID used when neither --id nor
// WOODHOUSE_CLIENT_ID is set. Existing installs use it: do not change it.
const defaultClientID = "shelly"

// Settings are the user-configurable options, matching config_schema in
// woodhouse-client.json. An installed bridge gets them as JSON in
// WOODHOUSE_CLIENT_CONFIG; a command-line flag that is set wins over it.
type Settings struct {
	Debug bool `json:"debug"`
}

// settings resolves the settings: built-in defaults, then
// WOODHOUSE_CLIENT_CONFIG, then flags that were set explicitly.
func settings(c *cli.Context) (Settings, error) {
	var s Settings
	if _, err := clients.DecodeEnvConfig(&s); err != nil {
		return Settings{}, err
	}
	if c.IsSet("debug") {
		s.Debug = c.Bool("debug")
	}
	return s, nil
}

// clientConfig builds the client config from flags, then the installer's
// environment variables. Store is left for the caller.
func clientConfig(c *cli.Context) (clients.ClientConfig, error) {
	cfg := clients.ClientConfig{
		ServerAddr:        c.String("addr"),
		ClientID:          c.String("id"),
		ClientName:        "Shelly Bridge",
		ClientDescription: "Bridge for Shelly devices",
		ClientVersion:     version,
	}
	clients.FromEnv(&cfg)
	if cfg.ServerAddr == "" {
		return cfg, errors.New("--addr or WOODHOUSE_CORE_ADDR is required")
	}
	if cfg.ClientID == "" {
		cfg.ClientID = defaultClientID
	}
	return cfg, nil
}

// setLogLevel sets the log level from the debug setting.
func setLogLevel(debug bool) {
	if debug {
		log.SetOptions(log.WithMinLevel(log.DebugLevel))
	} else {
		log.SetOptions(log.WithMinLevel(log.InfoLevel))
	}
}

// flags returns the command-line flags. Defaults are applied in settings and
// clientConfig so that they cannot override the environment.
func flags() []cli.Flag {
	return []cli.Flag{
		&cli.PathFlag{
			Name:     "store",
			Usage:    "path to config storage location",
			Required: true,
		},
		&cli.StringFlag{
			Name:  "addr",
			Usage: "woodhouse-core server address (host:port or unix:///path); default $WOODHOUSE_CORE_ADDR",
		},
		&cli.StringFlag{
			Name:  "id",
			Usage: "ID used by this bridge; default $WOODHOUSE_CLIENT_ID, else \"shelly\"",
		},
		&cli.BoolFlag{
			Name:    "debug",
			Aliases: []string{"v"},
			Usage:   "enable debug logging",
		},
	}
}

func main() {
	app := &cli.App{
		Name:  "woodhouse-shelly",
		Usage: "Woodhouse client for Shelly devices.",
		Flags: flags(),
		Before: func(args *cli.Context) error {
			// Setup logging from the flag; the action sets it again once
			// the settings are resolved.
			setLogLevel(args.Bool("debug"))
			return nil
		},
		Action: func(args *cli.Context) error {
			// Check the settings before anything starts.
			set, err := settings(args)
			if err != nil {
				return err
			}
			cfg, err := clientConfig(args)
			if err != nil {
				return err
			}
			setLogLevel(set.Debug)

			// Create the store.
			cfg.Store = stores.NewFSStore(args.String("store"))

			// Create the client.
			client := bridges.NewBridge(bridges.BridgeConfig{ClientConfig: cfg})

			// SIGINT and SIGTERM cancel ctx, which stops the Shelly goroutine
			// and the client. As PID 1 in a container an unhandled SIGTERM
			// would be ignored.
			wg := &sync.WaitGroup{}
			defer wg.Wait()
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			// Start the Shelly goroutine; shellyStuff calls wg.Done.
			wg.Add(1)
			go func() {
				err := shellyStuff(wg, ctx, client)
				if err != nil {
					log.Errorf("failed to run: %s", err)
				}
			}()

			go func() {
				<-ctx.Done()
				client.Stop()
			}()

			log.Infof("woodhouse-shelly %s starting", version)

			// Run the client.
			return client.Run()
		},
	}

	err := app.Run(os.Args)
	if err != nil {
		log.Fatalln(err)
	}
}
