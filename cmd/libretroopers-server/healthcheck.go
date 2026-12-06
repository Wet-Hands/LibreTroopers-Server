package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

// cmdHealthcheck asks the running server for /healthz and fails unless
// it answers 200. Container images without a shell or curl (such as
// distroless) use it for Docker's HEALTHCHECK.
func cmdHealthcheck(args []string) error {
	c := newCommon("healthcheck")
	url := c.fset.String("url", "", "health URL (default: derived from server.listen)")
	timeout := c.fset.Duration("timeout", 3*time.Second, "how long to wait for an answer")
	if err := c.parse(args); err != nil {
		return err
	}
	target := *url
	if target == "" {
		var err error
		if target, err = healthURL(c.cfg.Server.Listen); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("unhealthy: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %s answered %s", target, resp.Status)
	}
	return nil
}

// healthURL turns a listen address into the URL that reaches it from
// the same machine: ":8080" and "0.0.0.0:8080" become 127.0.0.1:8080.
func healthURL(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("server.listen %q: %w", listen, err)
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::", "[::]":
		host = "::1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}
