// Package mqttclient wraps paho.mqtt.golang with the bare minimum this
// tool needs: connect, subscribe with a byte-slice handler, disconnect.
package mqttclient

import (
	"fmt"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/SmartCampusMaua/lorawan-latency-calculator/internal/config"
)

type Client struct {
	mq mqtt.Client
}

// Connect dials the broker described by b, identifying itself with
// clientID. username/password are optional (per cfg, these brokers are
// anonymous).
func Connect(b config.Broker, clientID string) (*Client, error) {
	opts := mqtt.NewClientOptions().
		AddBroker(b.Addr()).
		SetClientID(clientID).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectTimeout(10 * time.Second)
	if b.Username != "" {
		opts.SetUsername(b.Username)
	}
	if b.Password != "" {
		opts.SetPassword(b.Password)
	}

	c := mqtt.NewClient(opts)
	token := c.Connect()
	if !token.WaitTimeout(15 * time.Second) {
		return nil, fmt.Errorf("timed out connecting to %s", b.Addr())
	}
	if err := token.Error(); err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", b.Addr(), err)
	}
	return &Client{mq: c}, nil
}

// Subscribe registers handler for messages on topic at QoS 0, which is
// sufficient for a measurement tool observing live traffic.
func (c *Client) Subscribe(topic string, handler func(payload []byte)) error {
	token := c.mq.Subscribe(topic, 0, func(_ mqtt.Client, m mqtt.Message) {
		handler(m.Payload())
	})
	if !token.WaitTimeout(10 * time.Second) {
		return fmt.Errorf("timed out subscribing to %q", topic)
	}
	return token.Error()
}

func (c *Client) Disconnect() {
	c.mq.Disconnect(250)
}
