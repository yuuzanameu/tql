//go:build !windows

package sshtunnel

import (
	"errors"
	"io"
	"net"
	"os"
	"time"
)

// dialAgent reaches the running ssh-agent.
func dialAgent() (io.ReadWriter, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, errors.New("no ssh-agent")
	}
	return net.DialTimeout("unix", sock, 2*time.Second)
}
