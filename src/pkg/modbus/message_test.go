package modbus

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func setReplyTimeout(t *testing.T, timeout time.Duration) {
	t.Helper()
	original := replyTimeout
	replyTimeout = timeout
	t.Cleanup(func() { replyTimeout = original })
}

// startSilentDevice accepts connections and reads requests, but answers each one
// with only the given bytes, which aren't a whole response.
func startSilentDevice(t *testing.T, partialReply []byte) string {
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
			go func() {
				defer func() { _ = conn.Close() }()
				request := make([]byte, 12)
				for {
					if _, err := io.ReadFull(conn, request); err != nil {
						return
					}
					if _, err := conn.Write(partialReply); err != nil {
						return
					}
				}
			}()
		}
	}()
	return listener.Addr().String()
}

func TestGetStatus_DeviceDoesNotReply(t *testing.T) {
	setReplyTimeout(t, 50*time.Millisecond)

	for name, partialReply := range map[string][]byte{
		"nothing":        nil,
		"part of header": {0x00, 0x01, 0x00},
		"header only":    {0x00, 0x01, 0x00, 0x00, 0x00, 0x04, 0x01},
	} {
		t.Run(name, func(t *testing.T) {
			address := startSilentDevice(t, partialReply)
			result := make(chan error, 1)
			go func() {
				_, err := GetStatus(context.Background(), address)
				result <- err
			}()

			select {
			case err := <-result:
				if !errors.Is(err, os.ErrDeadlineExceeded) || !strings.Contains(err.Error(), "the device didn't reply within 50ms") {
					t.Errorf("got %v, want an error saying the device didn't reply", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("still waiting for a reply")
			}
		})
	}
}

// The timeout is for each request, so a connection can outlive it.
func TestSend_ConnectionOutlivesReplyTimeout(t *testing.T) {
	setReplyTimeout(t, 200*time.Millisecond)
	ctx := context.Background()
	conn, err := Connect(ctx, startStubDevice(t, 8))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close() }()

	for i := 0; i < 3; i++ {
		if _, _, err := Send(ctx, conn, NewReadCoils(0, 8)); err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
		time.Sleep(250 * time.Millisecond)
	}
}
