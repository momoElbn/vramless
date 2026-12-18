package main

import (
	"fmt"
	"io"
	"os"

	"github.com/momoElbn/vramless/internal/service"
)

// applyEnvFile sets the variables a Windows Scheduled Task can't carry itself
// (internal/service): the file `vramless up` wrote next to the task.
func applyEnvFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("--env-file: %w", err)
	}
	env, err := service.ParseEnv(data)
	if err != nil {
		return fmt.Errorf("--env-file %s: %w", path, err)
	}
	for k, v := range env {
		if err := os.Setenv(k, v); err != nil {
			return fmt.Errorf("--env-file %s: %w", path, err)
		}
	}
	return nil
}

// openLogFile opens the gateway's log for appending, for a service that has no
// terminal to write to. The caller closes it.
func openLogFile(path string) (io.WriteCloser, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("--log-file: %w", err)
	}
	return f, nil
}
