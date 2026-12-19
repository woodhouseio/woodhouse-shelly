# woodhouse-shelly

A Woodhouse bridge for [Shelly](https://www.shelly.com/) devices. It discovers devices on the
local network via mDNS, speaking either the Gen 1 (`shelly_v1`) or Gen 2 (`shelly_v2`) HTTP/
WebSocket API depending on the device, and exposes them to Woodhouse (currently: the Dimmer 2,
Plus 1PM, Plus 2PM, and Plus Plug UK).

## Device shape (schema v2)

Device IDs are `shelly<mac>`. Component indexes start at 0 on the device; the endpoint ID is the
index plus one, as endpoint `0` is the root endpoint. Endpoint labels are the channel names set on
the device, else `Output N`.

- Root endpoint: `info`, `online`, `update` (with `start`), and `device_temperature` where the
  device reports a device-wide temperature (Dimmer 2).
- Dimmer 2: endpoint `1` has `light` (feature `brightness`, `light.set` with a transition).
- Plus 1PM, Plus 2PM, Plus Plug UK: one endpoint per switch with `on_off`, `power_meter` (the
  metering the device reports), `device_temperature` (when the switch reports one) and the
  input with the same index. Inputs follow their configured type: switch is `binary_input`,
  button is `button`, analog is `analog_input` (feature `range_map`). An input with no switch of
  the same index gets its own endpoint. Counter inputs are not published.

The endpoints and services of Plus devices are built from the device's config on first
connection; restart the bridge after changing an input type or adding components.

## Usage

```sh
woodhouse-shelly --store <path> --addr <woodhouse-server-addr>
```

`--addr` can be left out when `WOODHOUSE_CORE_ADDR` is set (see "Installing from Woodhouse").

Key flags:

- `--store` (required) - path to local storage for pairing/config state
- `--addr` - Woodhouse server address (default `$WOODHOUSE_CORE_ADDR`; one of the two is required)
- `--id` - bridge ID (default `$WOODHOUSE_CLIENT_ID`, else `shelly`)
- `--debug` / `-v` - enable debug logging

### Installing from Woodhouse

woodhouse-core can install this bridge as a container from its client store,
and asks for the settings in `woodhouse-client.json` (`config_schema`). The
container needs host networking, because devices are found by mDNS on the
host's networks. Inside the container the bridge reads its configuration from
the environment:

| Variable | Meaning |
|---|---|
| `WOODHOUSE_CORE_ADDR` | core address, e.g. `unix:///run/woodhouse/core.sock`; used when `--addr` is not given |
| `WOODHOUSE_CLIENT_ID` | bridge ID; used when `--id` is not given (else `shelly`) |
| `WOODHOUSE_PAIR_TOKEN_FILE` | file holding the install token, so the bridge pairs without a manual comparison |
| `WOODHOUSE_CLIENT_CONFIG` | JSON of the settings entered at install: `debug` (bool) |

A flag set on the command line wins over `WOODHOUSE_CLIENT_CONFIG`, which wins
over the built-in default.

The bridge stops cleanly on SIGINT and SIGTERM.

## Taskfile tasks

- `task build` - build the bridge binary into `build-<os>-<arch>/`
- `task test` - run the tests
- `task image` - build the container image on `IMAGE_HOST` (from `.env`) with podman, without pushing
- `task run` - build and run the bridge (extra args after `--` are passed through)
- `task init-deploy` - create/populate `.env` with the deploy variables (`DEPLOY_HOST`,
  `DEPLOY_USER`, `DEPLOY_DIR`, `DEPLOY_GOOS`, `DEPLOY_GOARCH`)
- `task deploy` - build for the configured deploy target, rsync it to the remote host, and
  restart its systemd service

`build-component` and `build-and-deploy-component` are internal helpers shared by the tasks
above; they aren't meant to be run directly.
