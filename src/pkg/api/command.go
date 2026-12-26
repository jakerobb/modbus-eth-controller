package api

import (
	"fmt"

	"github.com/jakerobb/modbus-eth-controller/pkg/modbus"
)

type RelayCommand string

const (
	RelayCommandOn     RelayCommand = "on"
	RelayCommandOff    RelayCommand = "off"
	RelayCommandToggle RelayCommand = "toggle"
)

// The relays a program can name. Modbus coil addresses are 16 bits, and relays
// are numbered from 1.
const (
	MinRelay = 1
	MaxRelay = 65536
)

type Command struct {
	Command RelayCommand `json:"command" example:"toggle"`
	Relay   int          `json:"relay" example:"1"`
}

// Validate rejects a command that can't be sent as written. Out-of-range relays
// matter most: they'd wrap around to some other coil address.
func (c *Command) Validate() error {
	switch c.Command {
	case RelayCommandOn, RelayCommandOff, RelayCommandToggle:
	default:
		return fmt.Errorf("unknown command %q; expected on, off or toggle", c.Command)
	}
	if c.Relay < MinRelay || c.Relay > MaxRelay {
		return fmt.Errorf("relay %d is out of range; expected %d to %d", c.Relay, MinRelay, MaxRelay)
	}
	return nil
}

func (c *Command) RelayIndex() int {
	return c.Relay - 1
}

func (c *Command) BuildMessage() (modbus.MessageData, error) {
	relayIndex := c.RelayIndex()
	switch c.Command {
	case RelayCommandOn:
		return modbus.NewWriteSingleCoil(relayIndex, modbus.WriteCommandOn), nil
	case RelayCommandOff:
		return modbus.NewWriteSingleCoil(relayIndex, modbus.WriteCommandOff), nil
	case RelayCommandToggle:
		return modbus.NewWriteSingleCoil(relayIndex, modbus.WriteCommandToggle), nil
	default:
		return nil, fmt.Errorf("unknown command: %s", c.Command)
	}
}
