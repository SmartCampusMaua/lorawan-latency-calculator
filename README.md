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
   of its JSON payload: `rxInfo[0].nsTime` and `time` (see "Two clock
   domains" below). The message's own arrival time is also recorded, and
   its `data` field's length is used to estimate the frame's LoRa
   time-on-air.
3. **A topic on a second broker** (`mqtt.maua.br` by default) that the final
   application/dashboard subscribes to for the decoded message. Only the
   arrival time is used here too.

Because there is exactly one device behind one gateway, messages observed on
each topic during a run are paired strictly in **arrival order** (first
message on topic 1 pairs with the first message on topic 2, and so on) —
there's no need to decode and cross-match payload content to know which
message belongs to which uplink.

### Two clock domains

`rxInfo[0].nsTime` and the application event's `time` field are both
timestamps written by the **network server's own clock**. The three MQTT
arrival timestamps this tool records are all written by **this machine's
clock**, in a single process, while it's subscribed to all three topics in
parallel — which is exactly what makes them trustworthy against each other:
there's only one clock involved, and the pipeline is inherently causal (a
message on topic 2 can't arrive here before the topic 1 message that
preceded it caused it).

The network server's clock is a different story: there's no guarantee it's
NTP-synced with the machine running this tool, so subtracting an NS-clock
timestamp from a local-clock timestamp can produce latencies that are
inflated, deflated, or even negative purely from clock skew — not anything
that actually happened on the network. So this tool never does that
subtraction. It only computes durations within a single clock domain:

| Segment | Clock domain | From → To |
|---|---|---|
| NS processing | NS clock only | `rxInfo[0].nsTime` → `time` (the network server's own reported processing time) |
| L_raw→processed | local clock only | raw event arrives on gateway topic → decoded event arrives on application topic |
| L_processed→endUser | local clock only | decoded event on application topic → decoded event arrives on end-user topic |
| Total | local clock only | estimated gateway reception (see below) → end-user arrival |

The one thing none of these clocks can give us directly is the actual
instant the gateway received the radio frame, anchored to *our* clock. So
instead of trusting the NS's `rxInfo[0].nsTime` for that, this tool
estimates it: `gatewayTopicArrival - timeOnAir`, where `timeOnAir` is
calculated from the LoRa PHY parameters (`spreadingFactor`, `bandwidthHz`,
and the actual payload size of that uplink) rather than measured. AU915 DR5
— this device's data rate — is SF7 at 125 kHz.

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
spreadingFactor: 7
bandwidthHz: 125000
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
- **One row per uplink observed**: the FCnt consistency check and measured
  interval since the previous uplink (see below), the PHY payload size and
  calculated air time, the estimated gateway-reception instant, all three
  local-clock arrival timestamps, the two NS-clock timestamps (for
  reference), and the four latency segments from the table above, all in
  nanoseconds. Any uplink still missing a later stage when the run ends
  (e.g. it never reached the end-user topic) is listed with `N/A` for the
  missing fields, excluded from the summary averages.
- **A summary table**: count, min, average, p95, p99, max, and standard
  deviation for each segment (including the inter-arrival interval),
  computed over fully-complete records, plus counts of ordering and FCnt
  anomalies (see below).

### FCnt check and inter-arrival interval

Each row's **FCnt Check** column compares that uplink's FCnt against the
previous one seen *on the application topic*: `first uplink`,
`sequential (+1)`, `duplicate (same fCnt=N as previous)`,
`gap (missed N uplink(s), prev=X cur=Y)`, or
`out of sequence (prev=X cur=Y)` (counter went backwards, e.g. a device
rejoin). This can only be checked within that one topic's own stream — the
raw gateway topic and the end-user topic are deliberately not parsed for
FCnt (see "What it measures" above), so there's nothing there to
cross-reference it against.

**Interval since prev.** is the actual local-clock gap between this
uplink's application-topic arrival and the previous one's. If your device
sends on a fixed schedule (e.g. every 5 minutes) but you're seeing shorter
gaps in this column, check the FCnt Check column on the same rows:

- `duplicate` FCnt → the same uplink was delivered to MQTT more than once
  (not a new transmission).
- `sequential (+1)` with a short gap → the device actually sent an uplink
  then (e.g. a MAC-command exchange, confirmed-uplink retry, or some other
  non-periodic event), not a measurement artifact.
- `gap` → one or more uplinks were sent by the device but never showed up
  here at all (lost over the air or never forwarded) — this doesn't
  explain a *short* interval, but matters for interpreting overall cadence.

### Timezone

Every timestamp in the report — local-clock or NS-clock — is converted to a
fixed `America/Sao_Paulo` (UTC-3) offset before being printed, so every
column is directly comparable at a glance regardless of what timezone the
source clock was in. This only affects display: the latency math is always
done on the underlying instants, never on the formatted strings.

### Ordering check

Each row's **Order** column sanity-checks that timestamps are monotonic
*within* each clock domain — never across them (see "Two clock domains"
above):

- NS clock: `rxInfo[0].nsTime → time` should never go backwards.
- Local clock: `gatewayTopicArrival → appTopicArrival → endUserArrival`
  should never go backwards.

It reads `OK` normally; if a stage timestamps earlier than the one before
it in the same domain, it reads `OUT OF ORDER: <stage> -> <stage>` naming
the violated step. Because this only ever compares timestamps written by
the same clock, in a causally-ordered pipeline, a violation here is a
genuine anomaly worth investigating (e.g. MQTT messages delivered out of
order, or the network server itself reporting processing finishing before
the uplink arrived) — not clock skew, which this design rules out by
construction.

## Notes on assumptions

- **Single device, single gateway**: all three topics are assumed to carry
  traffic exclusively for the configured `devEUI`/`gatewayEUI` pair during
  the run. If other devices or gateways are active on the same broker/topic
  wildcard, pairing by arrival order will produce incorrect results.
- **Plain, anonymous MQTT**: connections are made without TLS and without
  credentials, matching the current broker setup. If that changes, add
  `username`/`password` to the relevant broker's config section (TLS is not
  currently supported).
