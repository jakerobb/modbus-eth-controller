package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// startStubDevice runs a Modbus device that echoes whatever it's sent, which is
// how a real one confirms a write. The counter is the number of connections it
// has had, which is the number of programs run against it.
func startStubDevice(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	var connections atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			connections.Add(1)
			go func() {
				_, _ = io.Copy(conn, conn)
				_ = conn.Close()
			}()
		}
	}()
	return listener.Addr().String(), &connections
}

// closedPort returns an address that refuses connections.
func closedPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

func programJSON(address string) string {
	return fmt.Sprintf(`{"address": %q, "commands": [[{"command": "on", "relay": 1}]]}`, address)
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "program.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func openFile(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func newPipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})
	return reader, writer
}

func assertRun(t *testing.T, filenames []string, stdin *os.File, wantStatus int, connections *atomic.Int32, wantRuns int32) {
	t.Helper()
	status := make(chan int, 1)
	go func() { status <- runCLI(filenames, stdin) }()
	select {
	case got := <-status:
		if got != wantStatus {
			t.Errorf("exit status: got %d, want %d", got, wantStatus)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runCLI is stuck")
	}
	if got := connections.Load(); got != wantRuns {
		t.Errorf("programs run against the device: got %d, want %d", got, wantRuns)
	}
}

func TestRunCLI_Files(t *testing.T) {
	const good, unreachable, malformed, missing = "good", "unreachable", "malformed", "missing"
	tests := []struct {
		name       string
		files      []string
		wantStatus int
		wantRuns   int32
	}{
		{"all succeed", []string{good, good}, 0, 2},
		{"first fails", []string{unreachable, good}, 1, 1},
		{"last fails", []string{good, unreachable}, 1, 1},
		{"missing file stops everything", []string{good, missing}, 1, 0},
		{"malformed file stops everything", []string{good, malformed}, 1, 0},
		{"nothing to run", nil, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address, connections := startStubDevice(t)
			var filenames []string
			for _, kind := range tt.files {
				switch kind {
				case good:
					filenames = append(filenames, writeFile(t, programJSON(address)))
				case unreachable:
					filenames = append(filenames, writeFile(t, programJSON(closedPort(t))))
				case malformed:
					filenames = append(filenames, writeFile(t, "not json"))
				case missing:
					filenames = append(filenames, filepath.Join(t.TempDir(), "missing.json"))
				}
			}
			assertRun(t, filenames, openFile(t, os.DevNull), tt.wantStatus, connections, tt.wantRuns)
		})
	}
}

// The program is written after runCLI starts, so the pipe's size is 0 when it
// looks. On Linux a pipe's size is always 0.
func TestRunCLI_Pipe(t *testing.T) {
	for name, tt := range map[string]struct {
		input      func(address string) string
		wantStatus int
		wantRuns   int32
	}{
		"program":  {programJSON, 0, 1},
		"not json": {func(string) string { return "not json" }, 1, 0},
		"empty":    {func(string) string { return "\n" }, 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			address, connections := startStubDevice(t)
			reader, writer := newPipe(t)
			go func() {
				time.Sleep(50 * time.Millisecond)
				_, _ = writer.WriteString(tt.input(address))
				_ = writer.Close()
			}()
			assertRun(t, nil, reader, tt.wantStatus, connections, tt.wantRuns)
		})
	}
}

func TestRunCLI_RedirectedFileAndNamedFile(t *testing.T) {
	address, connections := startStubDevice(t)
	path := writeFile(t, programJSON(address))
	assertRun(t, []string{path}, openFile(t, path), 0, connections, 2)
}

// A pipe that's never closed mustn't hang a run that names its files.
func TestRunCLI_FileWithOpenPipe(t *testing.T) {
	address, connections := startStubDevice(t)
	reader, _ := newPipe(t)
	assertRun(t, []string{writeFile(t, programJSON(address))}, reader, 0, connections, 1)
}
