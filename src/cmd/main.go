// @title           Modbus ETH Controller API
// @version         1.0
// @description     API for controlling and querying Modbus Ethernet relay devices

// @contact.name   Jake Robb
// @contact.url    https://github.com/jakerobb
// @contact.email  jakerobb@gmail.com

// @license.name  MIT
// @license.url   https://opensource.org/licenses/MIT

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/jakerobb/modbus-eth-controller/pkg/api"
	"github.com/jakerobb/modbus-eth-controller/pkg/server"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
	slog.SetDefault(logger)

	for _, arg := range os.Args[1:] {
		if arg == "--help" {
			printUsage()
			return
		}
		if arg == "--server" {
			s := server.InitServer()
			s.Start()
			return
		}
	}

	slog.SetDefault(logger.With("component", "cli"))
	os.Exit(runCLI(os.Args[1:], os.Stdin))
}

// runCLI runs the programs from stdin and the named files, in that order, and
// returns the process's exit status. Nothing runs unless every program can be
// read and parsed. After that, one program failing doesn't stop the rest, but
// does make the exit status 1.
func runCLI(filenames []string, stdin *os.File) int {
	programs, err := readInputPrograms(filenames, stdin)
	if err != nil {
		slog.Error("Failed to load programs. Nothing was run.", "error", err)
		return 1
	}
	if len(programs) == 0 {
		printUsage()
		return 1
	}

	exitStatus := 0
	for _, program := range programs {
		ctx := context.Background()
		if program.Debug {
			ctx = context.WithValue(ctx, "debug", program.Debug)
		}
		if err := program.Run(ctx); err != nil {
			slog.Error("Execution of program failed", "path", program.Path, "error", err)
			exitStatus = 1
		}
	}
	return exitStatus
}

func readInputPrograms(filenames []string, stdin *os.File) ([]*api.Program, error) {
	programs := make([]*api.Program, 0)

	readStdin, err := shouldReadStdin(filenames, stdin)
	if err != nil {
		return nil, err
	}
	if readStdin {
		programBytes, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("failed to read program from stdin: %w", err)
		}
		if len(bytes.TrimSpace(programBytes)) > 0 {
			program, err := api.ParseProgram(programBytes)
			if err != nil {
				return nil, fmt.Errorf("failed to parse program from stdin: %w", err)
			}
			program.Path = "[stdin]"
			programs = append(programs, program)
		}
	}

	for _, filename := range filenames {
		programBytes, err := os.ReadFile(filename)
		if err != nil {
			return nil, fmt.Errorf("failed to read program file: %w", err)
		}
		program, err := api.ParseProgram(programBytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse program from file %s: %w", filename, err)
		}
		program.Path = filename
		programs = append(programs, program)
	}
	return programs, nil
}

// shouldReadStdin reports whether to look for a program on stdin. A redirected
// file always counts. A pipe counts only if no files are named: a process
// started by a script or a service often inherits a pipe that nobody writes to
// or closes, and reading it would hang. A pipe's size is no help, because on
// Linux it's always 0. A terminal (or /dev/null) never counts.
func shouldReadStdin(filenames []string, stdin *os.File) (bool, error) {
	info, err := stdin.Stat()
	if err != nil {
		return false, fmt.Errorf("failed to stat stdin: %w", err)
	}
	if info.Mode()&os.ModeCharDevice != 0 {
		return false, nil
	}
	return info.Mode().IsRegular() || len(filenames) == 0, nil
}

func printUsage() {
	fmt.Println("Usage:")
	fmt.Println("  modbus-eth-controller --server")
	fmt.Println("      Start the server mode.")
	fmt.Println("  modbus-eth-controller --help")
	fmt.Println("      Show this help message.")
	fmt.Println("  modbus-eth-controller < input.json")
	fmt.Println("      Provide JSON input via stdin. A pipe works too, if no files are named.")
	fmt.Println("  modbus-eth-controller file1.json [file2.json ...]")
	fmt.Println("      Provide JSON input via one or more file paths.")
	fmt.Println()
	fmt.Println("If any program can't be read or parsed, none of them run. The exit status is 0 only")
	fmt.Println("if every program succeeded.")
}
