package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jakerobb/modbus-eth-controller/pkg/server/registry"
)

const stubRelayCount = 8

// startStubDevice runs a Modbus TCP device with stubRelayCount relays, all off.
// It echoes writes, as a real device does, without acting on them.
func startStubDevice(t *testing.T) string {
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
			go serveStubDevice(conn)
		}
	}()
	return listener.Addr().String()
}

func serveStubDevice(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	for {
		// Every request this program sends is 12 bytes: a 7-byte header, then the
		// function code, a coil address and a quantity or value.
		request := make([]byte, 12)
		if _, err := io.ReadFull(conn, request); err != nil {
			return
		}

		data := request[7:]
		if data[0] == 0x01 {
			address := int(data[1])<<8 | int(data[2])
			quantity := int(data[3])<<8 | int(data[4])
			if address+quantity > stubRelayCount {
				data = []byte{0x81, 0x02} // illegal data address
			} else {
				data = []byte{0x01, 0x01, 0x00}
			}
		}

		response := append([]byte{}, request[:7]...)
		response[4], response[5] = 0, byte(len(data)+1)
		if _, err := conn.Write(append(response, data...)); err != nil {
			return
		}
	}
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	return &Server{ProgramDir: t.TempDir(), Registry: registry.NewRegistry()}
}

func programJSON(address string) string {
	return fmt.Sprintf(`{"address": %q, "commands": [[{"command": "on", "relay": 1}]]}`, address)
}

func writeProgram(t *testing.T, server *Server, filename, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(server.ProgramDir, filename), []byte(content), 0o644); err != nil {
		t.Fatalf("write program: %v", err)
	}
}

func run(server *Server, query, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	server.handleRun(recorder, httptest.NewRequest(http.MethodPost, "/run"+query, strings.NewReader(body)))
	return recorder
}

func assertRan(t *testing.T, recorder *httptest.ResponseRecorder, slugs ...string) {
	t.Helper()
	// Result() has the headers as they were sent. Header() would also include any
	// set too late to be sent.
	result := recorder.Result()
	if result.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", result.StatusCode, recorder.Body)
	}
	if got := result.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q, want application/json", got)
	}

	var response struct {
		Results []struct{ Slug, Status, Error string }
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode %s: %v", recorder.Body, err)
	}
	if len(response.Results) != len(slugs) {
		t.Fatalf("got %d results, want %d: %s", len(response.Results), len(slugs), recorder.Body)
	}
	for i, slug := range slugs {
		if got := response.Results[i]; got.Slug != slug || got.Status != "success" {
			t.Errorf("result %d: got %+v, want %s to succeed", i, got, slug)
		}
	}
}

func assertError(t *testing.T, recorder *httptest.ResponseRecorder, status int, message string) {
	t.Helper()
	result := recorder.Result()
	if result.StatusCode != status {
		t.Errorf("status: got %d, want %d", result.StatusCode, status)
	}
	if got := result.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q, want application/json", got)
	}
	var response ErrorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode %s: %v", recorder.Body, err)
	}
	if response.Status != status || !strings.Contains(response.Message, message) {
		t.Errorf("got %+v, want status %d and a message containing %q", response, status, message)
	}
}

func TestRun_UnknownProgram(t *testing.T) {
	assertError(t, run(newTestServer(t), "?program=nope", ""), http.StatusNotFound, "'nope' not found")
}

// Nothing runs if any of the programs can't be found.
func TestRun_KnownAndUnknownPrograms(t *testing.T) {
	server := newTestServer(t)
	writeProgram(t, server, "known.json", programJSON(startStubDevice(t)))

	assertError(t, run(server, "?program=known&program=nope", ""), http.StatusNotFound, "'nope' not found")
}

func TestRun_ProgramAddedAfterStartup(t *testing.T) {
	server := newTestServer(t)
	writeProgram(t, server, "Late Arrival.json", programJSON(startStubDevice(t)))

	assertRan(t, run(server, "?program=late-arrival", ""), "late-arrival")
	// The second run finds it in the registry.
	assertRan(t, run(server, "?program=late-arrival", ""), "late-arrival")
}

func TestRun_BodyThenNamedProgram(t *testing.T) {
	server := newTestServer(t)
	program := programJSON(startStubDevice(t))
	writeProgram(t, server, "stored.json", program)

	assertRan(t, run(server, "?program=stored", program), "[ad-hoc]", "stored")
}

func TestRun_NothingToRun(t *testing.T) {
	assertError(t, run(newTestServer(t), "", ""), http.StatusBadRequest, "No programs to run")
}

func TestRun_InvalidRelayNeverReachesDevice(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	// Hang up on any connection, so that making one can't block the run.
	connected := make(chan bool, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
		connected <- err == nil
	}()

	program := fmt.Sprintf(`{"address": %q, "commands": [[{"command": "on", "relay": 1}], [{"command": "on", "relay": 0}]]}`, listener.Addr())
	assertError(t, run(newTestServer(t), "", program), http.StatusBadRequest, "relay 0 is out of range")

	_ = listener.Close()
	if <-connected {
		t.Error("the server connected to the device")
	}
}
