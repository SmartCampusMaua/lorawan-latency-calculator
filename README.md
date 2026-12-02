# lorawan-latency-calculator

Measures, end to end and in nanoseconds, how long a LoRaWAN uplink takes to
travel from gateway reception to final consumption by an end-user MQTT
subscriber, for a single device behind a single gateway.

## What it measures

It subscribes to three MQTT topics across two brokers and timestamps each
message as it arrives:

1. **`<gatewayTopicPrefix>/gateway/<gatewayEUI>/event/up`** on the ChirpStack
   network-server broker — the raw uplink event the gateway bridge forwards.
   Only the *arrival time* of the message is used; the payload is not
   decoded.
2. **`application/<applicationID>/device/<devEUI>/event/up`** on the same
   broker — the decoded device uplink event. Two timestamps are pulled out
   of its JSON payload: `rxInfo[0].nsTime` (when the network server recorded
   the gateway's reception) and `time` (when ChirpStack finished
   processing/decoding the uplink). The message's own arrival time is also
   recorded.
3. **A topic on a second broker** (`mqtt.maua.br` by default) that the final
   application/dashboard subscribes to for the decoded message. Only the
   arrival time is used here too.

Because there is exactly one device behind one gateway, messages observed on
each topic during a run are paired strictly in **arrival order** (first
message on topic 1 pairs with the first message on topic 2, and so on) —
there's no need to decode and cross-match payload content to know which
message belongs to which uplink.

For every paired uplink the tool computes, in nanoseconds:

| Segment | From → To |
|---|---|
| L1 | gateway reception (`rxInfo[0].nsTime`) → raw event arrives on gateway topic |
| L2 | gateway reception → ChirpStack finishes processing (`time`) |
| L3 | ChirpStack finishes processing → decoded event arrives on application topic |
| L4 | decoded event on application topic → decoded event arrives on end-user topic |
| total | gateway reception → end-user arrival (end to end) |

## Requirements

- Go 1.22+
- Network access to `networkserver2.maua.br:1883` and the end-user broker
  (`mqtt.maua.br:1883` by default), both as plain/anonymous MQTT (no TLS, no
  credentials, matching how these brokers are currently configured)

## Build

For local use on the machine you're building on:

```sh
go build -o lorawan-latency-calculator ./cmd/lorawan-latency-calculator
```

### Cross-compiling for Linux, macOS, and Windows (amd64 + arm64)

`scripts/build.sh` cross-compiles all six combinations into `dist/`:

```sh
./scripts/build.sh v0.1.0
```

Or build a single target by hand with `GOOS`/`GOARCH` (no cross-compiler
toolchain needed, Go handles it natively):

```sh
# Linux
GOOS=linux   GOARCH=amd64 go build -o dist/lorawan-latency-calculator_linux_amd64   ./cmd/lorawan-latency-calculator
GOOS=linux   GOARCH=arm64 go build -o dist/lorawan-latency-calculator_linux_arm64   ./cmd/lorawan-latency-calculator

# macOS
GOOS=darwin  GOARCH=amd64 go build -o dist/lorawan-latency-calculator_darwin_amd64  ./cmd/lorawan-latency-calculator
GOOS=darwin  GOARCH=arm64 go build -o dist/lorawan-latency-calculator_darwin_arm64  ./cmd/lorawan-latency-calculator

# Windows
GOOS=windows GOARCH=amd64 go build -o dist/lorawan-latency-calculator_windows_amd64.exe ./cmd/lorawan-latency-calculator
GOOS=windows GOARCH=arm64 go build -o dist/lorawan-latency-calculator_windows_arm64.exe ./cmd/lorawan-latency-calculator
```

Binaries are static (`CGO_ENABLED=0`), so each one just needs to be copied
to the target machine and run — no runtime dependencies.

## Configure

Every field already has a default baked in for this deployment (devEUI,
gatewayEUI, applicationID, `au915_0` prefix, both broker hosts, and the
`device/f8033201000385fa/telemetry` end-user topic), so the binary runs with
no config file at all. To change anything, copy the example config and
edit it:

```sh
cp config.example.yaml config.yaml
```

```yaml
devEUI: f8033201000385fa
gatewayEUI: f803320354bd0000
applicationID: a7d603f2-3de4-4516-82f5-3323a3a80467
gatewayTopicPrefix: au915_0
durationMinutes: 30
packetCount: 0
outputFile: latency-report.md

networkServer:
  host: networkserver2.maua.br
  port: 1883

endUser:
  host: mqtt.maua.br
  port: 1883
  topic: "device/f8033201000385fa/telemetry"
```

If a broker needs credentials, add `username`/`password` under
`networkServer` or `endUser`.

### Stopping the run: by time, by packet count, or both

`durationMinutes` and `packetCount` are both stop conditions — whichever is
reached first ends the run:

- **By time only** (default): leave `packetCount: 0`, set `durationMinutes`
  to however many minutes you want to run.
- **By packet count only**: set `durationMinutes: 0` in `config.yaml` and
  `packetCount` to the number of complete uplinks you want measured (a
  "packet" here means one uplink that made it all the way through — gateway
  reception, both networkserver2 topics, and the end-user topic).
- **Both**: set both > 0; the run stops on whichever happens first (useful
  as a safety net — e.g. "stop after 100 packets, but no later than 60
  minutes regardless").

At least one of the two must be > 0.

## Run

Grab the binary that matches the machine you're running on from `dist/`
(after running `scripts/build.sh`, see above) and run it directly — no
install step needed.

**Linux / macOS**, run for 30 minutes:

```sh
./dist/lorawan-latency-calculator_v0.1.0_linux_amd64 -duration 30
# or, on Apple Silicon:
./dist/lorawan-latency-calculator_v0.1.0_darwin_arm64 -duration 30
```

Or stop after exactly 100 complete uplinks instead of by time:

```sh
./dist/lorawan-latency-calculator_v0.1.0_linux_amd64 -duration 0 -packets 100
```

**Windows** (PowerShell or cmd.exe):

```powershell
.\dist\lorawan-latency-calculator_v0.1.0_windows_amd64.exe -duration 30
```

With a config file:

```sh
./dist/lorawan-latency-calculator_v0.1.0_linux_amd64 -config config.yaml
```

Or skip the config file entirely and pass everything as flags:

```sh
./dist/lorawan-latency-calculator_v0.1.0_linux_amd64 \
  -dev-eui f8033201000385fa \
  -gateway-eui f803320354bd0000 \
  -end-user-topic "device/f8033201000385fa/telemetry" \
  -duration 30 \
  -output latency-report.md
```

Flags always override whatever is in the config file. Available flags:

| Flag | Overrides | Default |
|---|---|---|
| `-config` | path to the YAML config | `config.yaml` |
| `-dev-eui` | `devEUI` | — |
| `-gateway-eui` | `gatewayEUI` | — |
| `-end-user-topic` | `endUser.topic` | — |
| `-duration` | `durationMinutes`; `0` disables this stop condition | not set (config value used) |
| `-packets` | `packetCount`; `0` disables this stop condition | not set (config value used) |
| `-output` | `outputFile` | — |

The tool runs until a stop condition is reached (duration elapsed, packet
count reached, or Ctrl+C), then writes the report and exits.

## Report

The report is a Markdown file (`.md`) so the tables render cleanly in
GitHub, VS Code's preview, or any Markdown viewer, while still being plain
text if you just want to grep it. It has three parts:

- **Run metadata**: devEUI, gatewayEUI, applicationID, brokers/topics used,
  start time, planned duration/packet limit.
- **One row per uplink observed**, with all five timestamps and the four
  latency segments plus the end-to-end total, all in nanoseconds. Any uplink
  still missing a later stage when the run ends (e.g. it never reached the
  end-user topic) is listed with `N/A` for the missing fields, excluded
  from the summary averages.
- **A summary table**: count, min, average, and max for each segment,
  computed over fully-complete records, plus a count of records flagged
  with an ordering anomaly (see below).

### Timezone

Every timestamp in the report — whether it came from this machine's clock
(the topic 1 and end-user arrival times) or was parsed out of a payload
(`rxInfo[0].nsTime`, `time`) — is converted to a fixed `America/Sao_Paulo`
(UTC-3) offset before being printed, so all five columns are always
directly comparable at a glance regardless of what timezone the source
clock was in. This only affects display: the latency math is always done
on the underlying instants, never on the formatted strings.

### Ordering check

Each row's **Order** column sanity-checks that the record's timestamps
move forward through the causal chain
`gatewayRx → appProcessed → appTopicArrival → endUserArrival`
(plus `gatewayRx → gatewayTopicArrival`). It reads `OK` normally; if any
stage timestamps earlier than the one before it, it reads
`OUT OF ORDER: <stage> -> <stage>` naming the violated step. This almost
always means clock skew between the machines involved (the network server,
the broker hosts, and the machine running this tool) rather than a real
causality break — worth checking NTP sync on those hosts if you see it
often.

## Notes on assumptions

- **Single device, single gateway**: all three topics are assumed to carry
  traffic exclusively for the configured `devEUI`/`gatewayEUI` pair during
  the run. If other devices or gateways are active on the same broker/topic
  wildcard, pairing by arrival order will produce incorrect results.
- **Plain, anonymous MQTT**: connections are made without TLS and without
  credentials, matching the current broker setup. If that changes, add
  `username`/`password` to the relevant broker's config section (TLS is not
  currently supported).
