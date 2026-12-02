// Package config loads and validates the settings needed to run a latency
// measurement session: device/gateway identifiers, broker connections, and
// the output report path.
package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Broker holds the connection details for a single MQTT broker.
type Broker struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

func (b Broker) Addr() string {
	return fmt.Sprintf("tcp://%s:%d", b.Host, b.Port)
}

// Config is the full set of parameters for a measurement run.
type Config struct {
	DevEUI        string `yaml:"devEUI"`
	GatewayEUI    string `yaml:"gatewayEUI"`
	ApplicationID string `yaml:"applicationID"`

	// GatewayTopicPrefix is the region/tenant prefix ChirpStack's gateway
	// bridge uses in its MQTT topics, e.g. "au915_0" in
	// "au915_0/gateway/<gatewayEUI>/event/up".
	GatewayTopicPrefix string `yaml:"gatewayTopicPrefix"`

	// SpreadingFactor and BandwidthHz describe the LoRa PHY settings the
	// device actually transmits with. They're used only to calculate the
	// frame's time-on-air, which anchors the (otherwise unmeasurable on
	// this machine's clock) gateway-reception estimate. AU915 DR5 is
	// SF7 at 125 kHz.
	SpreadingFactor int     `yaml:"spreadingFactor"`
	BandwidthHz     float64 `yaml:"bandwidthHz"`

	// DurationMinutes and PacketCount are both stop conditions for the run;
	// whichever is reached first wins. Either may be set to 0 to disable it
	// (leaving the other as the sole stop condition). At least one must be
	// > 0.
	DurationMinutes float64 `yaml:"durationMinutes"`
	PacketCount     int     `yaml:"packetCount"`

	OutputFile string `yaml:"outputFile"`

	// NetworkServer is the ChirpStack MQTT broker. It is subscribed to twice:
	// once for the raw gateway uplink event, once for the decoded
	// application (device) uplink event.
	NetworkServer Broker `yaml:"networkServer"`

	// EndUser is the broker the final application/dashboard subscribes to in
	// order to consume the decoded uplink.
	EndUser struct {
		Broker `yaml:",inline"`
		Topic  string `yaml:"topic"`
	} `yaml:"endUser"`
}

func Default() Config {
	var c Config
	c.DevEUI = "f8033201000385fa"
	c.GatewayEUI = "f803320354bd0000"
	c.ApplicationID = "a7d603f2-3de4-4516-82f5-3323a3a80467"
	c.GatewayTopicPrefix = "au915_0"
	c.SpreadingFactor = 7
	c.BandwidthHz = 125000
	c.DurationMinutes = 30
	c.OutputFile = "latency-report.md"
	c.NetworkServer.Host = "networkserver2.maua.br"
	c.NetworkServer.Port = 1883
	c.EndUser.Host = "mqtt.maua.br"
	c.EndUser.Port = 1883
	c.EndUser.Topic = "device/f8033201000385fa/telemetry"
	return c
}

// Load reads a YAML config file, if present, over the defaults. A missing
// file is not an error: the caller is expected to fill in the rest via CLI
// flags.
func Load(path string) (Config, error) {
	c := Default()
	if path == "" {
		return c, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("reading config %q: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("parsing config %q: %w", path, err)
	}
	return c, nil
}

// Duration returns DurationMinutes as a time.Duration.
func (c Config) Duration() time.Duration {
	return time.Duration(c.DurationMinutes * float64(time.Minute))
}

// GatewayTopic is the raw uplink event topic published by the gateway
// bridge, e.g. "au915_0/gateway/f803320354bd0000/event/up".
func (c Config) GatewayTopic() string {
	return fmt.Sprintf("%s/gateway/%s/event/up", c.GatewayTopicPrefix, c.GatewayEUI)
}

// ApplicationTopic is the decoded device uplink event topic, e.g.
// "application/<appID>/device/<devEUI>/event/up".
func (c Config) ApplicationTopic() string {
	return fmt.Sprintf("application/%s/device/%s/event/up", c.ApplicationID, c.DevEUI)
}

// Validate checks that everything required to run a session is present.
func (c Config) Validate() error {
	switch {
	case c.DevEUI == "":
		return fmt.Errorf("devEUI is required")
	case c.GatewayEUI == "":
		return fmt.Errorf("gatewayEUI is required")
	case c.ApplicationID == "":
		return fmt.Errorf("applicationID is required")
	case c.GatewayTopicPrefix == "":
		return fmt.Errorf("gatewayTopicPrefix is required")
	case c.SpreadingFactor < 7 || c.SpreadingFactor > 12:
		return fmt.Errorf("spreadingFactor must be between 7 and 12")
	case c.BandwidthHz <= 0:
		return fmt.Errorf("bandwidthHz must be > 0")
	case c.NetworkServer.Host == "":
		return fmt.Errorf("networkServer.host is required")
	case c.EndUser.Host == "":
		return fmt.Errorf("endUser.host is required")
	case c.EndUser.Topic == "":
		return fmt.Errorf("endUser.topic is required (the topic the final application subscribes to on %s)", c.EndUser.Host)
	case c.DurationMinutes < 0:
		return fmt.Errorf("durationMinutes must be >= 0")
	case c.PacketCount < 0:
		return fmt.Errorf("packetCount must be >= 0")
	case c.DurationMinutes <= 0 && c.PacketCount <= 0:
		return fmt.Errorf("at least one of durationMinutes or packetCount must be > 0")
	case c.OutputFile == "":
		return fmt.Errorf("outputFile is required")
	}
	return nil
}
