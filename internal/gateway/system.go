// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dualityvpn/node/internal/httpjson"
)

const (
	restartTimeout = 30 * time.Second
	restartPoll    = 500 * time.Millisecond
)

// restartedServices are restarted in this order.
var restartedServices = []string{"xray", "nginx"}

// ServiceRestarter restarts Xray and nginx itself. It needs root.
type ServiceRestarter struct{}

// Restart restarts the services one after another and stops at the first failure.
func (ServiceRestarter) Restart(ctx context.Context) error {
	for _, service := range restartedServices {
		output, err := exec.CommandContext(ctx, "systemctl", "restart", service).CombinedOutput()
		if err != nil {
			return fmt.Errorf("restart %s: %w: %s", service, err, output)
		}
	}
	return nil
}

// TriggerRestarter asks systemd to restart the services: it writes to a file that a path unit
// watches, and the unit runs the restart as root. The gateway itself needs no privileges.
type TriggerRestarter struct {
	// Path is the watched file.
	Path string
}

// Restart writes the trigger and waits until Xray has been started again.
func (t TriggerRestarter) Restart(ctx context.Context) error {
	before, err := startedAt(ctx, restartedServices[0])
	if err != nil {
		return err
	}

	stamp := []byte(time.Now().UTC().Format(time.RFC3339Nano) + "\n")
	if err := os.WriteFile(t.Path, stamp, 0o600); err != nil {
		return fmt.Errorf("write the restart trigger: %w", err)
	}

	ticker := time.NewTicker(restartPoll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.New("the services were not restarted in time")
		case <-ticker.C:
			now, err := startedAt(ctx, restartedServices[0])
			if err == nil && now != before && allActive(ctx) {
				return nil
			}
		}
	}
}

// startedAt returns the moment systemd last started the unit, as an opaque value.
func startedAt(ctx context.Context, unit string) (string, error) {
	output, err := exec.CommandContext(ctx, "systemctl", "show", "--property=ActiveEnterTimestampMonotonic", "--value", unit).Output()
	if err != nil {
		return "", fmt.Errorf("read the state of %s: %w", unit, err)
	}
	return strings.TrimSpace(string(output)), nil
}

func allActive(ctx context.Context) bool {
	args := append([]string{"is-active", "--quiet"}, restartedServices...)
	return exec.CommandContext(ctx, "systemctl", args...).Run() == nil
}

// restart handles POST /api/v1/system/restart. The restart does not stop when the caller goes
// away: nginx, which carries the caller's connection, is one of the restarted services.
func (h *handler) restart(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), restartTimeout)
	defer cancel()

	if err := h.restarter.Restart(ctx); err != nil {
		h.logger.ErrorContext(ctx, "restart failed", "error", err)
		httpjson.Error(w, http.StatusBadRequest, "the services could not be restarted")
		return
	}
	httpjson.Write(w, http.StatusCreated, nil)
}
