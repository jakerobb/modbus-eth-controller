package modbus

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
)

// isOn is the state of each stub coil, by zero-based address. The pattern
// doesn't repeat every 8 coils, so reading the wrong byte gives the wrong answer.
func isOn(address int) bool {
	return address%3 == 0
}

// readCoilsReply builds a well-formed Read Coils reply: function code, byte
// count, then the coil states, lowest address in the lowest bit.
func readCoilsReply(address, quantity int) []byte {
	coils := make([]byte, (quantity+7)/8)
	for i := 0; i < quantity; i++ {
		if isOn(address + i) {
			coils[i/8] |= 1 << (i % 8)
		}
	}
	return append([]byte{0x01, byte(len(coils))}, coils...)
}

func assertCoils(t *testing.T, states *CoilStates, quantity int) {
	t.Helper()
	if len(states.Coils) != quantity {
		t.Errorf("got %d coils, want %d", len(states.Coils), quantity)
	}
	for i := 0; i < quantity; i++ {
		got, ok := states.Coils[strconv.Itoa(i+1)]
		if !ok || got != isOn(i) {
			t.Errorf("relay %d: got %t (present: %t), want %t", i+1, got, ok, isOn(i))
		}
	}
}

func validate(quantity uint16, data []byte) error {
	readCoils := NewReadCoils(0, quantity)
	request := createMessage(readCoils)
	return readCoils.ValidateResponse(request, &Response{
		MessageHeader: &MessageHeader{TransactionID: request.Header.TransactionID},
		Data:          data,
	})
}

func TestReadCoils_ValidReply(t *testing.T) {
	for _, quantity := range []int{1, 8, 9, 16, 30} {
		t.Run(strconv.Itoa(quantity), func(t *testing.T) {
			data := readCoilsReply(0, quantity)
			if err := validate(uint16(quantity), data); err != nil {
				t.Fatalf("ValidateResponse: %v", err)
			}
			parsed, err := NewReadCoils(0, uint16(quantity)).ParseResponse(&Response{Data: data})
			if err != nil {
				t.Fatalf("ParseResponse: %v", err)
			}
			assertCoils(t, parsed.(*CoilStates), quantity)
		})
	}
}

func TestReadCoils_InvalidReply(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{"wrong function code", []byte{0x05, 0x02, 0x00, 0x00}, "unexpected function code: 05; expected 01"},
		{"byte count for fewer coils", []byte{0x01, 0x01, 0x00}, "byte count is 1, expected 2 for 16 coils"},
		{"byte count for more coils", []byte{0x01, 0x03, 0x00, 0x00, 0x00}, "byte count is 3, expected 2 for 16 coils"},
		{"fewer bytes than the byte count", []byte{0x01, 0x02, 0x00}, "data length is 3, expected 4"},
		{"more bytes than the byte count", []byte{0x01, 0x02, 0x00, 0x00, 0x00}, "data length is 5, expected 4"},
		{"no byte count", []byte{0x01}, "data length is 1, expected at least 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validate(16, tt.data)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestReadCoils_WrongTransactionID(t *testing.T) {
	readCoils := NewReadCoils(0, 8)
	request := createMessage(readCoils)
	err := readCoils.ValidateResponse(request, &Response{
		MessageHeader: &MessageHeader{TransactionID: request.Header.TransactionID + 1},
		Data:          readCoilsReply(0, 8),
	})
	if err == nil || !strings.Contains(err.Error(), "transaction ID") {
		t.Errorf("got %v, want a transaction ID error", err)
	}
}

// startStubDevice runs a Modbus TCP device that answers Read Coils requests for
// the given number of coils, and an exception for any coil beyond them.
func startStubDevice(t *testing.T, coilCount int) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveStubDevice(conn, coilCount)
		}
	}()
	return listener.Addr().String()
}

func serveStubDevice(conn net.Conn, coilCount int) {
	defer func() { _ = conn.Close() }()
	for {
		// A Read Coils request: 7-byte header, function code, address, quantity.
		request := make([]byte, 12)
		if _, err := io.ReadFull(conn, request); err != nil {
			return
		}
		address := int(binary.BigEndian.Uint16(request[8:]))
		quantity := int(binary.BigEndian.Uint16(request[10:]))

		data := []byte{0x81, 0x02} // illegal data address
		if address+quantity <= coilCount {
			data = readCoilsReply(address, quantity)
		}
		header := append([]byte{}, request[:7]...)
		binary.BigEndian.PutUint16(header[4:], uint16(len(data)+1))
		if _, err := conn.Write(append(header, data...)); err != nil {
			return
		}
	}
}

func TestReadCoils_ExceptionReply(t *testing.T) {
	ctx := context.Background()
	conn, err := Connect(ctx, startStubDevice(t, 16))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close() }()

	_, _, err = Send(ctx, conn, NewReadCoils(0, 17))
	var modbusError *ModbusError
	if !errors.As(err, &modbusError) || !IsIllegalDataAddress(err) {
		t.Errorf("got %v, want an illegal data address ModbusError", err)
	}
}

func TestGetStatus(t *testing.T) {
	for _, coilCount := range []int{1, 8, 9, 16, 30} {
		t.Run(fmt.Sprintf("%d relays", coilCount), func(t *testing.T) {
			states, err := GetStatus(context.Background(), startStubDevice(t, coilCount))
			if err != nil {
				t.Fatalf("GetStatus: %v", err)
			}
			assertCoils(t, states, coilCount)
		})
	}
}
